package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/teams"
)

var (
	auditTeamCreate          = audit.Define("teams.create")
	auditTeamUpdate          = audit.Define("teams.update")
	auditTeamDelete          = audit.Define("teams.delete")
	auditTeamMemberUpsert    = audit.Define("teams.member.upsert")
	auditTeamMemberRemove    = audit.Define("teams.member.remove")
	auditTeamMemberBatch     = audit.Define("teams.member.batch")
	auditTeamUserRemoveAll   = audit.Define("teams.admin.user_remove_all")
	auditReportingLineSet    = audit.Define("teams.reporting_line.set")
	auditReportingTransfer   = audit.Define("teams.reporting_line.transfer")
	auditTeamCeilingUpdated  = audit.Define("teams.ceiling.update")
)

type batchMemberStore interface {
	BatchMutateMembers(ctx context.Context, teamID string, add []api.BatchMemberEntry, remove []string, actorID string, now int64) (int, int, error)
	RemoveAllMembershipsForAccount(ctx context.Context, accountID string, now int64) (int64, error)
}

type bulkUsersTeamsStore interface {
	BulkMutateUsersTeams(ctx context.Context, in api.BulkUsersTeamsInput) (api.BulkUsersTeamsResult, error)
}

type governanceStore interface {
	CountTeamOwners(ctx context.Context, teamID, excludeAccountID string) (int64, error)
	ResolveActorTeamAuthority(ctx context.Context, teamID, actorAccountID string) (directRole, highestAncestorRole string, teamDocOut api.Team, err error)
	ListMembersAcrossTeams(ctx context.Context, teamID string, includeSubteams bool) ([]api.Member, map[string]string, error)
	GetReportingLine(ctx context.Context, accountID string) (api.ReportingLine, error)
	BatchReportingLines(ctx context.Context, accountIDs []string) (map[string]api.ReportingLine, error)
	SetReportingLine(ctx context.Context, accountID, managerAccountID, primaryTeamID, actorID string, maxDepth int, now int64) (api.ReportingLine, error)
	TransferDirectReports(ctx context.Context, fromManagerID, toManagerID, actorID string, maxDepth int, now int64) (int64, error)
	ListSubordinateAccountIDs(ctx context.Context, managerAccountID string, directOnly bool) ([]string, error)
	ResolveDescendantTeamIDs(ctx context.Context, rootTeamIDs []string) ([]string, error)
	ListTeams(ctx context.Context, kind string, parentTeamID *string, page, pageSize int) ([]api.Team, int64, error)
}

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountsDirectory interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
}

// TeamMutationCheck structurally matches rbac.team-guard@1.
type TeamMutationCheck = struct {
	ActorAccountID string
	TeamID         string
	IsAdminRoute   bool
	IsReparent     bool
	NewParentID    string
}

type RBACTeamGuard interface {
	CheckTeamMutationAllowed(ctx context.Context, in TeamMutationCheck) (allowed bool, errCode string, err error)
}

// PermissionScope structurally matches the optional scope resolver on rbac.path@1.
type PermissionScope = struct {
	Global            bool
	AllowedTeamIDs    []string
	AllowedAccountIDs []string
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type ScopeResolver interface {
	ResolvePermissionScope(ctx context.Context, principal access.Principal, permission string) (PermissionScope, error)
}

// TeamCleanupRegistry collects passive teams.cleanup@1 hooks during assembly.
type TeamCleanupRegistry struct {
	hooks []content.TeamCleanupHook
}

func NewTeamCleanupRegistry() *TeamCleanupRegistry {
	return &TeamCleanupRegistry{}
}

func (r *TeamCleanupRegistry) HookID(h content.TeamCleanupHook) string            { return h.ID }
func (r *TeamCleanupRegistry) TeamCleanupHookID(h content.TeamCleanupHook) string { return h.ID }

func (r *TeamCleanupRegistry) AddTeamCleanupHook(h content.TeamCleanupHook) error {
	if strings.TrimSpace(h.ID) == "" {
		return errors.New("team cleanup hook id is required")
	}
	r.hooks = append(r.hooks, h)
	return nil
}

func (r *TeamCleanupRegistry) Hooks() []content.TeamCleanupHook {
	if r == nil {
		return nil
	}
	return r.hooks
}

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Store        api.Store
	Guard        Guard
	Responder    transport.Responder
	Audit        audit.Recorder
	Admission    admission.Policy
	Clock        clock.Source
	RuntimeCfg   runtimecfg.Reader
	Profiles     ProfileCards
	Accounts     AccountsDirectory
	RBACGuard    RBACTeamGuard
	PermCheck    PlatformPermCheck
	CleanupHooks *TeamCleanupRegistry
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/teams", Handle: h.Guard.RequireSession(h.listTeams)},
		{Method: http.MethodGet, Path: "/api/v1/me/teams", Handle: h.Guard.RequireSession(h.listMyTeams)},
		{Method: http.MethodGet, Path: "/api/v1/me/reporting-line", Handle: h.Guard.RequireSession(h.getMyReportingLine)},
		{Method: http.MethodGet, Path: "/api/v1/teams/{teamId}", Handle: h.Guard.RequireSession(h.getTeam)},
		{Method: http.MethodGet, Path: "/api/v1/teams/{teamId}/members", Handle: h.Guard.RequireSession(h.listMembers)},
		{Method: http.MethodPost, Path: "/api/v1/teams/{teamId}/members", Handle: h.Guard.RequireActiveSession(h.teamManagerUpsertMember)},
		{Method: http.MethodDelete, Path: "/api/v1/teams/{teamId}/members/{accountId}", Handle: h.Guard.RequireActiveSession(h.teamManagerRemoveMember)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminCreateTeam)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/teams/{teamId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminUpdateTeam)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/teams/{teamId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminDeleteTeam)},
		{Method: http.MethodGet, Path: "/api/v1/admin/teams/{teamId}/delete-impact", Permission: "admin.teams.read", Handle: h.Guard.RequirePermission("admin.teams.read", h.adminGetTeamDeleteImpact)},
		{Method: http.MethodPut, Path: "/api/v1/admin/teams/{teamId}/members/{accountId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminUpsertMember)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/teams/{teamId}/members/{accountId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminRemoveMember)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams/{teamId}/members/batch", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminBatchMembers)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams/users/bulk", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminBulkUsersTeams)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{accountId}/teams", Permission: "admin.teams.read", Handle: h.Guard.RequirePermission("admin.teams.read", h.adminListUserTeams)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/users/{accountId}/teams", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminRemoveUserFromAllTeams)},
		{Method: http.MethodGet, Path: "/api/v1/admin/org/reporting-lines/{accountId}", Permission: "admin.teams.read", Handle: h.Guard.RequirePermission("admin.teams.read", h.adminGetReportingLine)},
		{Method: http.MethodPut, Path: "/api/v1/admin/org/reporting-lines/{accountId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminSetReportingLine)},
		{Method: http.MethodPost, Path: "/api/v1/admin/org/reporting-lines/{accountId}/transfer-reports", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminTransferDirectReports)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "teams"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type teamDTO struct {
	TeamID                string   `json:"teamId"`
	Slug                  string   `json:"slug"`
	Name                  string   `json:"name"`
	Description           string   `json:"description,omitempty"`
	Kind                  string   `json:"kind"`
	ParentTeamID          string   `json:"parentTeamId,omitempty"`
	AncestorTeamIDs       []string `json:"ancestorTeamIds"`
	LeadAccountID         string   `json:"leadAccountId,omitempty"`
	DeniedRBACPermissions []string `json:"deniedRbacPermissions"`
	MemberCount           int64    `json:"memberCount"`
	CreatedAt             string   `json:"createdAt"`
	UpdatedAt             string   `json:"updatedAt"`
}

type memberDTO struct {
	TeamID           string `json:"teamId"`
	FromTeamName     string `json:"fromTeamName,omitempty"`
	AccountID        string `json:"accountId"`
	UID              int64  `json:"uid,omitempty"`
	Username         string `json:"username,omitempty"`
	Nickname         string `json:"nickname,omitempty"`
	Email            string `json:"email,omitempty"`
	Avatar           string `json:"avatar,omitempty"`
	JobTitle         string `json:"jobTitle,omitempty"`
	ManagerAccountID string `json:"managerAccountId,omitempty"`
	Role             string `json:"role"`
	AddedBy          string `json:"addedBy,omitempty"`
	AddedAt          string `json:"addedAt"`
}

type myTeamDTO struct {
	Team teamDTO `json:"team"`
	Role string  `json:"role"`
}

type reportingPersonDTO struct {
	AccountID string `json:"accountId"`
	UID       int64  `json:"uid,omitempty"`
	Username  string `json:"username,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	Email     string `json:"email,omitempty"`
	JobTitle  string `json:"jobTitle,omitempty"`
}

type reportingLineDTO struct {
	AccountID          string               `json:"accountId"`
	ManagerAccountID   string               `json:"managerAccountId,omitempty"`
	Manager            *reportingPersonDTO  `json:"manager,omitempty"`
	AncestorManagerIDs []string             `json:"ancestorManagerIds"`
	AncestorChain      []reportingPersonDTO `json:"ancestorChain"`
	PrimaryTeamID      string               `json:"primaryTeamId,omitempty"`
	PrimaryTeamName    string               `json:"primaryTeamName,omitempty"`
	DirectReports      []reportingPersonDTO `json:"directReports"`
	DirectReportsCount int                  `json:"directReportsCount"`
	UpdatedAt          string               `json:"updatedAt,omitempty"`
}

type teamDeleteImpactDTO struct {
	TeamID             string           `json:"teamId"`
	TeamName           string           `json:"teamName"`
	ChildTeamCount     int64            `json:"childTeamCount"`
	MemberCount        int64            `json:"memberCount"`
	RBACBindingsCount  int64            `json:"rbacBindingsCount"`
	ACLRuleCount       int64            `json:"aclRuleCount"`
	OwnedSpacesCount   int64            `json:"ownedSpacesCount"`
	CoOwnedSpacesCount int64            `json:"coOwnedSpacesCount"`
	DomainCounts       map[string]int64 `json:"domainCounts,omitempty"`
	CanDelete          bool             `json:"canDelete"`
	Blocks             []string         `json:"blocks"`
}

type createTeamRequest struct {
	Slug                  string   `json:"slug"`
	Name                  string   `json:"name"`
	Description           string   `json:"description,omitempty"`
	Kind                  string   `json:"kind,omitempty"`
	ParentTeamID          string   `json:"parentTeamId,omitempty"`
	LeadAccountID         string   `json:"leadAccountId,omitempty"`
	DeniedRBACPermissions []string `json:"deniedRbacPermissions,omitempty"`
}

type updateTeamRequest struct {
	Slug                  *string                    `json:"slug,omitempty"`
	Name                  *string                    `json:"name,omitempty"`
	Description           *string                    `json:"description,omitempty"`
	Kind                  *string                    `json:"kind,omitempty"`
	ParentTeamID          transport.Optional[string] `json:"parentTeamId,omitempty"`
	LeadAccountID         transport.Optional[string] `json:"leadAccountId,omitempty"`
	DeniedRBACPermissions *[]string                  `json:"deniedRbacPermissions,omitempty"`
}

type batchMembersRequest struct {
	Add    []upsertMemberRequest `json:"add,omitempty"`
	Remove []string              `json:"remove,omitempty"`
}

type upsertMemberRequest struct {
	AccountID string `json:"accountId,omitempty"`
	Role      string `json:"role,omitempty"`
}

type setReportingLineRequest struct {
	ManagerAccountID string `json:"managerAccountId,omitempty"`
	PrimaryTeamID    string `json:"primaryTeamId,omitempty"`
}

type transferReportsRequest struct {
	ToManagerAccountID string `json:"toManagerAccountId,omitempty"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func toTeamDTO(t api.Team) teamDTO {
	anc := t.AncestorTeamIDs
	if anc == nil {
		anc = []string{}
	}
	denied := t.DeniedRBACPermissions
	if denied == nil {
		denied = []string{}
	}
	return teamDTO{
		TeamID:                t.TeamID,
		Slug:                  t.Slug,
		Name:                  t.Name,
		Description:           t.Description,
		Kind:                  t.Kind,
		ParentTeamID:          t.ParentTeamID,
		AncestorTeamIDs:       anc,
		LeadAccountID:         t.LeadAccountID,
		DeniedRBACPermissions: denied,
		MemberCount:           t.MemberCount,
		CreatedAt:             fmtTime(t.CreatedAt),
		UpdatedAt:             fmtTime(t.UpdatedAt),
	}
}

func toMemberDTO(m api.Member) memberDTO {
	return memberDTO{
		TeamID:    m.TeamID,
		AccountID: m.AccountID,
		Role:      m.Role,
		AddedBy:   m.AddedBy,
		AddedAt:   fmtTime(m.AddedAt),
	}
}

func (h Handlers) policy(ctx context.Context) cfgpkg.Policy {
	return cfgpkg.Load(ctx, h.RuntimeCfg)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapStoreErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "teams.not_found")
	case errors.Is(err, api.ErrParentNotFound):
		h.writeErr(w, r, http.StatusNotFound, "teams.parent_not_found")
	case errors.Is(err, api.ErrMemberNotFound):
		h.writeErr(w, r, http.StatusNotFound, "teams.member_not_found")
	case errors.Is(err, api.ErrSlugTaken):
		h.writeErr(w, r, http.StatusConflict, "teams.slug_taken")
	case errors.Is(err, api.ErrHierarchyCycle):
		h.writeErr(w, r, http.StatusConflict, "teams.hierarchy_cycle")
	case errors.Is(err, api.ErrHierarchyDepth):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.hierarchy_depth_exceeded")
	case errors.Is(err, api.ErrReportingCycle):
		h.writeErr(w, r, http.StatusConflict, "teams.reporting_cycle")
	case errors.Is(err, api.ErrReportingDepth):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.reporting_depth_exceeded")
	case errors.Is(err, api.ErrHasChildTeams):
		h.writeErr(w, r, http.StatusConflict, "teams.has_children")
	case errors.Is(err, api.ErrLastOwnerProtected):
		h.writeErr(w, r, http.StatusConflict, "teams.last_owner_protected")
	case errors.Is(err, api.ErrPermissionDenied):
		h.writeErr(w, r, http.StatusForbidden, "teams.forbidden")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
	}
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, actor string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(actor))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "teams.rate_limited", nil)
		return nil, false
	}
	return release, true
}

// checkTeamScope verifies scoped RBAC boundaries for delegated (non-global) team admins.
// When caller holds a global permission (or ScopeResolver is unwired), returns true with zero overhead.
func (h Handlers) checkTeamScope(w http.ResponseWriter, r *http.Request, p access.Principal, permission, targetTeamID string) bool {
	resolver, ok := h.PermCheck.(ScopeResolver)
	if !ok || resolver == nil {
		return true
	}
	scope, err := resolver.ResolvePermissionScope(r.Context(), p, permission)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return false
	}
	if scope.Global {
		return true
	}
	if targetTeamID == "" {
		// Creating a root team requires global admin.teams.write.
		h.writeErr(w, r, http.StatusForbidden, "teams.scope_forbidden")
		return false
	}
	if slices.Contains(scope.AllowedTeamIDs, targetTeamID) {
		return true
	}
	h.writeErr(w, r, http.StatusForbidden, "teams.scope_forbidden")
	return false
}

func (h Handlers) checkRBACTeamGuard(w http.ResponseWriter, r *http.Request, in TeamMutationCheck) bool {
	if h.RBACGuard == nil {
		return true
	}
	allowed, code, err := h.RBACGuard.CheckTeamMutationAllowed(r.Context(), in)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return false
	}
	if !allowed {
		if code == "" {
			code = "teams.role_bound_protected"
		}
		h.writeErr(w, r, http.StatusForbidden, code)
		return false
	}
	return true
}

func (h Handlers) checkCeilingPermission(w http.ResponseWriter, r *http.Request, p access.Principal) bool {
	if h.PermCheck == nil {
		return true
	}
	ok, err := h.PermCheck.AllowedPermission(r.Context(), p, "admin.rbac.roles.write")
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return false
	}
	if !ok {
		h.writeErr(w, r, http.StatusForbidden, "teams.ceiling_forbidden")
		return false
	}
	return true
}

func (h Handlers) hydratePeople(ctx context.Context, accountIDs []string) (map[string]ProfileCard, map[string]AccountSummary) {
	var cards map[string]ProfileCard
	var accts map[string]AccountSummary
	if len(accountIDs) == 0 {
		return cards, accts
	}
	if h.Profiles != nil {
		if c, err := h.Profiles.BatchByAccountIDs(ctx, accountIDs); err == nil {
			cards = c
		}
	}
	if h.Accounts != nil {
		if a, err := h.Accounts.BatchByAccountIDs(ctx, accountIDs); err == nil {
			accts = a
		}
	}
	return cards, accts
}

func toReportingPerson(accountID string, cards map[string]ProfileCard, accts map[string]AccountSummary) reportingPersonDTO {
	dto := reportingPersonDTO{AccountID: accountID}
	if c, ok := cards[accountID]; ok {
		dto.UID = c.UID
		dto.Username = c.Username
		dto.Nickname = c.Nickname
		dto.JobTitle = c.JobTitle
	}
	if a, ok := accts[accountID]; ok {
		if dto.UID == 0 {
			dto.UID = a.UID
		}
		dto.Email = a.Email
	}
	return dto
}

func (h Handlers) listTeams(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"name"}, "name", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "teams.invalid_input", nil, fieldErrs...)
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind != "" && !teams.ValidKind(kind) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	var parentFilter *string
	if r.URL.Query().Has("parentTeamId") {
		v := strings.TrimSpace(r.URL.Query().Get("parentTeamId"))
		parentFilter = &v
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	scopedOnly := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scoped")), "true") || r.URL.Query().Get("scoped") == "1"

	var (
		items []api.Team
		total int64
		err   error
	)
	if searcher, ok := h.Store.(api.SearchStore); ok && q != "" {
		items, total, err = searcher.SearchTeams(r.Context(), api.TeamSearchFilter{
			Kind:         kind,
			ParentTeamID: parentFilter,
			Query:        q,
			Page:         pq.Page,
			PageSize:     pq.PageSize,
		})
	} else {
		items, total, err = h.Store.ListTeams(r.Context(), kind, parentFilter, pq.Page, pq.PageSize)
	}
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}

	if scopedOnly {
		if resolver, ok := h.PermCheck.(ScopeResolver); ok && resolver != nil {
			if scope, sErr := resolver.ResolvePermissionScope(r.Context(), p, "admin.teams.read"); sErr == nil && !scope.Global {
				allowed := make(map[string]struct{}, len(scope.AllowedTeamIDs))
				for _, id := range scope.AllowedTeamIDs {
					allowed[id] = struct{}{}
				}
				filtered := make([]api.Team, 0, len(items))
				for _, it := range items {
					if _, ok := allowed[it.TeamID]; ok {
						filtered = append(filtered, it)
					}
				}
				items = filtered
				total = int64(len(filtered))
			}
		}
	}

	out := make([]teamDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toTeamDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pq.Page,
			PageSize: pq.PageSize,
			Total:    total,
			HasMore:  int64(pq.Page*pq.PageSize) < total,
		},
	})
}

func (h Handlers) listMyTeams(w http.ResponseWriter, r *http.Request, p access.Principal) {
	list, members, err := h.Store.ListAccountTeams(r.Context(), p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	roleByTeam := make(map[string]string, len(members))
	for _, m := range members {
		roleByTeam[m.TeamID] = m.Role
	}
	out := make([]myTeamDTO, 0, len(list))
	for _, t := range list {
		out = append(out, myTeamDTO{Team: toTeamDTO(t), Role: roleByTeam[t.TeamID]})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) getTeam(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if teamID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	t, err := h.Store.GetTeam(r.Context(), teamID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toTeamDTO(t))
}

func (h Handlers) listMembers(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if teamID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"addedAt"}, "addedAt", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "teams.invalid_input", nil, fieldErrs...)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	includeSubteams := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("includeSubteams")), "true") || r.URL.Query().Get("includeSubteams") == "1"

	// When includeSubteams is requested or search query needs hydrated profile matching,
	// load team members cleanly, hydrate profile/account/reporting metadata, filter, and paginate.
	gs, hasGov := h.Store.(governanceStore)
	if hasGov && (includeSubteams || (q != "" && (h.Profiles != nil || h.Accounts != nil))) {
		allMembers, teamNames, err := gs.ListMembersAcrossTeams(r.Context(), teamID, includeSubteams)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		ids := make([]string, 0, len(allMembers))
		for _, m := range allMembers {
			if !slices.Contains(ids, m.AccountID) {
				ids = append(ids, m.AccountID)
			}
		}
		cards, accts := h.hydratePeople(r.Context(), ids)
		rls, _ := gs.BatchReportingLines(r.Context(), ids)
		qFold := strings.ToLower(q)
		matched := make([]memberDTO, 0, len(allMembers))
		for _, m := range allMembers {
			dto := toMemberDTO(m)
			dto.FromTeamName = teamNames[m.TeamID]
			if c, ok := cards[m.AccountID]; ok {
				dto.UID = c.UID
				dto.Username = c.Username
				dto.Nickname = c.Nickname
				dto.Avatar = c.Avatar
				dto.JobTitle = c.JobTitle
			}
			if a, ok := accts[m.AccountID]; ok {
				if dto.UID == 0 {
					dto.UID = a.UID
				}
				dto.Email = a.Email
			}
			if rl, ok := rls[m.AccountID]; ok {
				dto.ManagerAccountID = rl.ManagerAccountID
			}
			if qFold != "" {
				uidStr := ""
				if dto.UID > 0 {
					uidStr = strconv.FormatInt(dto.UID, 10)
				}
				if !strings.Contains(strings.ToLower(dto.AccountID), qFold) &&
					!strings.Contains(strings.ToLower(dto.Role), qFold) &&
					!strings.Contains(strings.ToLower(dto.Username), qFold) &&
					!strings.Contains(strings.ToLower(dto.Nickname), qFold) &&
					!strings.Contains(strings.ToLower(dto.Email), qFold) &&
					!strings.Contains(strings.ToLower(dto.JobTitle), qFold) &&
					!strings.Contains(strings.ToLower(dto.FromTeamName), qFold) &&
					(uidStr == "" || !strings.Contains(uidStr, qFold)) {
					continue
				}
			}
			matched = append(matched, dto)
		}
		total := int64(len(matched))
		start := (pq.Page - 1) * pq.PageSize
		if start > len(matched) {
			start = len(matched)
		}
		end := start + pq.PageSize
		if end > len(matched) {
			end = len(matched)
		}
		pageItems := matched[start:end]
		h.Responder.OK(w, r, pageItems, &transport.Meta{
			Page: &transport.PageMeta{
				Page:     pq.Page,
				PageSize: pq.PageSize,
				Total:    total,
				HasMore:  int64(end) < total,
			},
		})
		return
	}

	var (
		members []api.Member
		total   int64
		err     error
	)
	if searcher, ok := h.Store.(api.SearchStore); ok && q != "" {
		members, total, err = searcher.SearchMembers(r.Context(), teamID, q, pq.Page, pq.PageSize)
	} else {
		members, total, err = h.Store.ListMembers(r.Context(), teamID, pq.Page, pq.PageSize)
	}
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.AccountID)
	}
	cards, accts := h.hydratePeople(r.Context(), ids)
	var rls map[string]api.ReportingLine
	if hasGov && len(ids) > 0 {
		rls, _ = gs.BatchReportingLines(r.Context(), ids)
	}
	out := make([]memberDTO, 0, len(members))
	for _, m := range members {
		dto := toMemberDTO(m)
		if c, ok := cards[m.AccountID]; ok {
			dto.UID = c.UID
			dto.Username = c.Username
			dto.Nickname = c.Nickname
			dto.Avatar = c.Avatar
			dto.JobTitle = c.JobTitle
		}
		if a, ok := accts[m.AccountID]; ok {
			if dto.UID == 0 {
				dto.UID = a.UID
			}
			dto.Email = a.Email
		}
		if rl, ok := rls[m.AccountID]; ok {
			dto.ManagerAccountID = rl.ManagerAccountID
		}
		out = append(out, dto)
	}
	h.Responder.OK(w, r, out, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pq.Page,
			PageSize: pq.PageSize,
			Total:    total,
			HasMore:  int64(pq.Page*pq.PageSize) < total,
		},
	})
}

func (h Handlers) teamManagerUpsertMember(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	var req upsertMemberRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	targetAccount := strings.TrimSpace(req.AccountID)
	if targetAccount == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	pol := h.policy(r.Context())
	nextRole := strings.ToLower(strings.TrimSpace(req.Role))
	if nextRole == "" {
		nextRole = pol.DefaultMemberRole
	}
	if !teams.ValidRole(nextRole) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}

	govPolicy := teams.GovernancePolicy{
		AllowSelfService:                 pol.AllowTeamManagerSelfService,
		InheritManagementToSubteams:      pol.InheritManagementToSubteams,
		AncestorManagerCanManageSubteams: pol.AncestorManagerCanManageSubteams,
		ProtectLastTeamOwner:             pol.ProtectLastTeamOwner,
	}

	var actorDirectRole, actorAncestorRole, targetCurRole string
	var remainingOwners int64
	if gs, ok := h.Store.(governanceStore); ok {
		var err error
		actorDirectRole, actorAncestorRole, _, err = gs.ResolveActorTeamAuthority(r.Context(), teamID, p.AccountID)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		if rRole, exists, err := h.Store.GetMemberRole(r.Context(), teamID, targetAccount); err != nil {
			h.mapStoreErr(w, r, err)
			return
		} else if exists {
			targetCurRole = rRole
		}
		if targetCurRole == api.RoleOwner {
			remainingOwners, _ = gs.CountTeamOwners(r.Context(), teamID, targetAccount)
		}
	} else {
		role, exists, err := h.Store.GetMemberRole(r.Context(), teamID, p.AccountID)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		if exists {
			actorDirectRole = role
		}
		if rRole, exists, err := h.Store.GetMemberRole(r.Context(), teamID, targetAccount); err == nil && exists {
			targetCurRole = rRole
		}
	}

	if allowed, reason := teams.CheckMemberMutation(teams.MutationCheckInput{
		ActorAccountID:      p.AccountID,
		TargetAccountID:     targetAccount,
		ActorDirectRole:     actorDirectRole,
		ActorAncestorRole:   actorAncestorRole,
		TargetCurrentRole:   targetCurRole,
		TargetNextRole:      nextRole,
		IsRemoval:           false,
		RemainingOwnerCount: remainingOwners,
		Policy:              govPolicy,
	}); !allowed {
		status := http.StatusForbidden
		if reason == "teams.last_owner_protected" {
			status = http.StatusConflict
		} else if reason == "teams.invalid_input" {
			status = http.StatusUnprocessableEntity
		}
		h.writeErr(w, r, status, reason)
		return
	}

	// Block non-RBAC self-management on role-bound teams to prevent privilege escalation.
	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   false,
	}) {
		return
	}

	m, err := h.Store.UpsertMember(r.Context(), teamID, targetAccount, nextRole, p.AccountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamMemberUpsert,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toMemberDTO(m))
}

func (h Handlers) teamManagerRemoveMember(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	targetAccount := strings.TrimSpace(r.PathValue("accountId"))
	pol := h.policy(r.Context())
	govPolicy := teams.GovernancePolicy{
		AllowSelfService:                 pol.AllowTeamManagerSelfService,
		InheritManagementToSubteams:      pol.InheritManagementToSubteams,
		AncestorManagerCanManageSubteams: pol.AncestorManagerCanManageSubteams,
		ProtectLastTeamOwner:             pol.ProtectLastTeamOwner,
	}

	var actorDirectRole, actorAncestorRole, targetCurRole string
	var remainingOwners int64
	if gs, ok := h.Store.(governanceStore); ok {
		var err error
		actorDirectRole, actorAncestorRole, _, err = gs.ResolveActorTeamAuthority(r.Context(), teamID, p.AccountID)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		rRole, exists, err := h.Store.GetMemberRole(r.Context(), teamID, targetAccount)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		if !exists {
			h.writeErr(w, r, http.StatusNotFound, "teams.member_not_found")
			return
		}
		targetCurRole = rRole
		if targetCurRole == api.RoleOwner {
			remainingOwners, _ = gs.CountTeamOwners(r.Context(), teamID, targetAccount)
		}
	} else {
		role, exists, err := h.Store.GetMemberRole(r.Context(), teamID, p.AccountID)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		if exists {
			actorDirectRole = role
		}
		if rRole, exists, err := h.Store.GetMemberRole(r.Context(), teamID, targetAccount); err == nil && exists {
			targetCurRole = rRole
		}
	}

	if allowed, reason := teams.CheckMemberMutation(teams.MutationCheckInput{
		ActorAccountID:      p.AccountID,
		TargetAccountID:     targetAccount,
		ActorDirectRole:     actorDirectRole,
		ActorAncestorRole:   actorAncestorRole,
		TargetCurrentRole:   targetCurRole,
		IsRemoval:           true,
		RemainingOwnerCount: remainingOwners,
		Policy:              govPolicy,
	}); !allowed {
		status := http.StatusForbidden
		if reason == "teams.last_owner_protected" {
			status = http.StatusConflict
		}
		h.writeErr(w, r, status, reason)
		return
	}

	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   false,
	}) {
		return
	}

	if err := h.Store.RemoveMember(r.Context(), teamID, targetAccount, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamMemberRemove,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminCreateTeam(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createTeamRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.checkTeamScope(w, r, p, "admin.teams.write", strings.TrimSpace(req.ParentTeamID)) {
		return
	}
	if len(req.DeniedRBACPermissions) > 0 && !h.checkCeilingPermission(w, r, p) {
		return
	}
	pol := h.policy(r.Context())
	created, err := h.Store.CreateTeam(r.Context(), api.CreateTeamInput{
		Slug:                  req.Slug,
		Name:                  req.Name,
		Description:           req.Description,
		Kind:                  req.Kind,
		ParentTeamID:          req.ParentTeamID,
		LeadAccountID:         req.LeadAccountID,
		DeniedRBACPermissions: req.DeniedRBACPermissions,
		MaxDepth:              pol.MaxHierarchyDepth,
		ActorID:               p.AccountID,
		Now:                   clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", created.TeamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toTeamDTO(created))
}

func (h Handlers) adminUpdateTeam(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	var req updateTeamRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.checkTeamScope(w, r, p, "admin.teams.write", teamID) {
		return
	}
	if req.DeniedRBACPermissions != nil && !h.checkCeilingPermission(w, r, p) {
		return
	}
	pol := h.policy(r.Context())
	in := api.UpdateTeamInput{
		TeamID:      teamID,
		Slug:        req.Slug,
		Name:        req.Name,
		Description: req.Description,
		Kind:        req.Kind,
		MaxDepth:    pol.MaxHierarchyDepth,
		Now:         clock.Now(h.Clock).UnixMilli(),
	}
	reparenting := false
	newParentID := ""
	if req.ParentTeamID.Set {
		reparenting = true
		if req.ParentTeamID.Null || strings.TrimSpace(req.ParentTeamID.Value) == "" {
			in.ClearParent = true
			if !h.checkTeamScope(w, r, p, "admin.teams.write", "") {
				return
			}
		} else {
			v := strings.TrimSpace(req.ParentTeamID.Value)
			newParentID = v
			in.ParentTeamID = &v
			if !h.checkTeamScope(w, r, p, "admin.teams.write", v) {
				return
			}
		}
	}
	if req.LeadAccountID.Set {
		if req.LeadAccountID.Null || strings.TrimSpace(req.LeadAccountID.Value) == "" {
			in.ClearLead = true
		} else {
			v := strings.TrimSpace(req.LeadAccountID.Value)
			in.LeadAccountID = &v
		}
	}
	if req.DeniedRBACPermissions != nil {
		in.HasDeniedRBACPermissions = true
		in.DeniedRBACPermissions = *req.DeniedRBACPermissions
	}
	if reparenting {
		if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
			ActorAccountID: p.AccountID,
			TeamID:         teamID,
			IsAdminRoute:   true,
			IsReparent:     true,
			NewParentID:    newParentID,
		}) {
			return
		}
	}
	updated, err := h.Store.UpdateTeam(r.Context(), in)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	act := auditTeamUpdate
	if in.HasDeniedRBACPermissions {
		act = auditTeamCeilingUpdated
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  act,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", updated.TeamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toTeamDTO(updated))
}

func (h Handlers) adminGetTeamDeleteImpact(w http.ResponseWriter, r *http.Request, p access.Principal) {
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if teamID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	if !h.checkTeamScope(w, r, p, "admin.teams.read", teamID) {
		return
	}
	t, err := h.Store.GetTeam(r.Context(), teamID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	childParent := teamID
	_, childCount, err := h.Store.ListTeams(r.Context(), "", &childParent, 1, 1)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	impact := teamDeleteImpactDTO{
		TeamID:       t.TeamID,
		TeamName:     t.Name,
		ChildTeamCount: childCount,
		MemberCount:  t.MemberCount,
		DomainCounts: map[string]int64{},
		CanDelete:    childCount == 0,
		Blocks:       []string{},
	}
	if childCount > 0 {
		impact.Blocks = append(impact.Blocks, "teams.has_children")
	}
	for _, hook := range h.CleanupHooks.Hooks() {
		if hook.InspectImpact == nil {
			continue
		}
		res, iErr := hook.InspectImpact(r.Context(), teamID)
		if iErr != nil {
			continue
		}
		for k, v := range res.Counts {
			impact.DomainCounts[res.Domain+"."+k] = v
			switch {
			case res.Domain == "rbac" && k == "teamRoleBindings":
				impact.RBACBindingsCount += v
			case res.Domain == "acl" && k == "rules":
				impact.ACLRuleCount += v
			case res.Domain == "spaces" && k == "ownedSpaces":
				impact.OwnedSpacesCount += v
			case res.Domain == "spaces" && k == "coOwnedSpaces":
				impact.CoOwnedSpacesCount += v
			}
		}
		for _, b := range res.Blocks {
			if b != "" {
				impact.Blocks = append(impact.Blocks, b)
				impact.CanDelete = false
			}
		}
	}
	h.Responder.OK(w, r, impact)
}

func (h Handlers) adminDeleteTeam(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if !h.checkTeamScope(w, r, p, "admin.teams.write", teamID) {
		return
	}
	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   true,
	}) {
		return
	}
	existingTeam, err := h.Store.GetTeam(r.Context(), teamID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	for _, hook := range h.CleanupHooks.Hooks() {
		if hook.InspectImpact == nil {
			continue
		}
		res, iErr := hook.InspectImpact(r.Context(), teamID)
		if iErr != nil {
			continue
		}
		if len(res.Blocks) > 0 {
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusConflict, "teams.delete_blocked", map[string]any{
				"blocks": res.Blocks,
			})
			return
		}
	}
	now := clock.Now(h.Clock).UnixMilli()
	if err := h.Store.DeleteTeam(r.Context(), teamID, now); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	// Cascade cleanup across passive domain contributors (spaces ownership escalation, orphan RBAC bindings, ACL rules).
	for _, hook := range h.CleanupHooks.Hooks() {
		if hook.PurgeTeamWithParent != nil {
			_ = hook.PurgeTeamWithParent(r.Context(), teamID, existingTeam.ParentTeamID, now)
		} else if hook.PurgeTeam != nil {
			_ = hook.PurgeTeam(r.Context(), teamID, now)
		}
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminUpsertMember(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if !h.checkTeamScope(w, r, p, "admin.teams.write", teamID) {
		return
	}
	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   true,
	}) {
		return
	}
	var req upsertMemberRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = h.policy(r.Context()).DefaultMemberRole
	}
	m, err := h.Store.UpsertMember(r.Context(), teamID, accountID, role, p.AccountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamMemberUpsert,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toMemberDTO(m))
}

func (h Handlers) adminRemoveMember(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if !h.checkTeamScope(w, r, p, "admin.teams.write", teamID) {
		return
	}
	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   true,
	}) {
		return
	}
	if err := h.Store.RemoveMember(r.Context(), teamID, accountID, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamMemberRemove,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminBatchMembers(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if !h.checkTeamScope(w, r, p, "admin.teams.write", teamID) {
		return
	}
	if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
		ActorAccountID: p.AccountID,
		TeamID:         teamID,
		IsAdminRoute:   true,
	}) {
		return
	}
	var req batchMembersRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	maxBatch := h.policy(r.Context()).MaxBatchMembers
	if len(req.Add)+len(req.Remove) == 0 || len(req.Add)+len(req.Remove) > maxBatch {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	bs, ok := h.Store.(batchMemberStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	adds := make([]api.BatchMemberEntry, 0, len(req.Add))
	for _, a := range req.Add {
		adds = append(adds, api.BatchMemberEntry{AccountID: a.AccountID, Role: a.Role})
	}
	added, removed, err := bs.BatchMutateMembers(r.Context(), teamID, adds, req.Remove, p.AccountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamMemberBatch,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", teamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"teamId":  teamID,
		"added":   added,
		"removed": removed,
	})
}

func (h Handlers) adminBulkUsersTeams(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req struct {
		AccountIDs []string `json:"accountIds"`
		TeamIDs    []string `json:"teamIds"`
		Mode       string   `json:"mode"`
		Role       string   `json:"role,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	for _, tid := range req.TeamIDs {
		if !h.checkTeamScope(w, r, p, "admin.teams.write", strings.TrimSpace(tid)) {
			return
		}
		if !h.checkRBACTeamGuard(w, r, TeamMutationCheck{
			ActorAccountID: p.AccountID,
			TeamID:         strings.TrimSpace(tid),
			IsAdminRoute:   true,
		}) {
			return
		}
	}
	bs, ok := h.Store.(bulkUsersTeamsStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	res, err := bs.BulkMutateUsersTeams(r.Context(), api.BulkUsersTeamsInput{
		AccountIDs: req.AccountIDs,
		TeamIDs:    req.TeamIDs,
		Mode:       req.Mode,
		Role:       req.Role,
		ActorID:    p.AccountID,
		Now:        clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  audit.Define("teams.admin.bulk_users"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("teams", "bulk_users:"+strings.ToLower(strings.TrimSpace(req.Mode))),
		Outcome: audit.Succeeded,
	})
	failed := make([]map[string]any, 0, len(res.Failed))
	for _, f := range res.Failed {
		failed = append(failed, map[string]any{
			"accountId": f.AccountID,
			"code":      f.Code,
			"message":   f.Message,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"succeededAccountIds": res.SucceededAccountIDs,
		"failed":              failed,
	})
}

func (h Handlers) adminListUserTeams(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	list, memberships, err := h.Store.ListAccountTeams(r.Context(), accountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	roleByTeam := make(map[string]string, len(memberships))
	for _, m := range memberships {
		roleByTeam[m.TeamID] = m.Role
	}
	out := make([]myTeamDTO, 0, len(list))
	for _, t := range list {
		out = append(out, myTeamDTO{Team: toTeamDTO(t), Role: roleByTeam[t.TeamID]})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) adminRemoveUserFromAllTeams(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	bs, ok := h.Store.(batchMemberStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	var (
		removed int64
		err     error
	)
	now := clock.Now(h.Clock).UnixMilli()
	if polStore, ok2 := h.Store.(interface {
		RemoveAllMembershipsForAccountWithPolicy(ctx context.Context, accountID string, clearLeadAndReports bool, now int64) (int64, error)
	}); ok2 {
		removed, err = polStore.RemoveAllMembershipsForAccountWithPolicy(r.Context(), accountID, h.policy(r.Context()).ClearLeadAndPromoteReportsOnRemoveAll, now)
	} else {
		removed, err = bs.RemoveAllMembershipsForAccount(r.Context(), accountID, now)
	}
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamUserRemoveAll,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"accountId":    accountID,
		"removedCount": removed,
	})
}

func (h Handlers) buildReportingLineDTO(ctx context.Context, gs governanceStore, accountID string) (reportingLineDTO, error) {
	rl, err := gs.GetReportingLine(ctx, accountID)
	if err != nil {
		return reportingLineDTO{}, err
	}
	directReportIDs, err := gs.ListSubordinateAccountIDs(ctx, accountID, true)
	if err != nil {
		return reportingLineDTO{}, err
	}
	peopleIDs := make([]string, 0, 1+len(rl.AncestorManagerIDs)+len(directReportIDs))
	if rl.ManagerAccountID != "" {
		peopleIDs = append(peopleIDs, rl.ManagerAccountID)
	}
	for _, id := range rl.AncestorManagerIDs {
		if id != "" && !slices.Contains(peopleIDs, id) {
			peopleIDs = append(peopleIDs, id)
		}
	}
	for _, id := range directReportIDs {
		if id != "" && !slices.Contains(peopleIDs, id) {
			peopleIDs = append(peopleIDs, id)
		}
	}
	cards, accts := h.hydratePeople(ctx, peopleIDs)
	dto := reportingLineDTO{
		AccountID:          rl.AccountID,
		ManagerAccountID:   rl.ManagerAccountID,
		AncestorManagerIDs: rl.AncestorManagerIDs,
		AncestorChain:      make([]reportingPersonDTO, 0, len(rl.AncestorManagerIDs)),
		PrimaryTeamID:      rl.PrimaryTeamID,
		DirectReports:      make([]reportingPersonDTO, 0, len(directReportIDs)),
		DirectReportsCount: len(directReportIDs),
		UpdatedAt:          fmtTime(rl.UpdatedAt),
	}
	if rl.ManagerAccountID != "" {
		m := toReportingPerson(rl.ManagerAccountID, cards, accts)
		dto.Manager = &m
	}
	for _, id := range rl.AncestorManagerIDs {
		dto.AncestorChain = append(dto.AncestorChain, toReportingPerson(id, cards, accts))
	}
	for _, id := range directReportIDs {
		dto.DirectReports = append(dto.DirectReports, toReportingPerson(id, cards, accts))
	}
	if rl.PrimaryTeamID != "" {
		if sums, sErr := h.Store.BatchTeamSummaries(ctx, []string{rl.PrimaryTeamID}); sErr == nil {
			if sum, ok := sums[rl.PrimaryTeamID]; ok {
				dto.PrimaryTeamName = sum.Name
			}
		}
	}
	return dto, nil
}

func (h Handlers) getMyReportingLine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	gs, ok := h.Store.(governanceStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	dto, err := h.buildReportingLineDTO(r.Context(), gs, p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) adminGetReportingLine(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	gs, ok := h.Store.(governanceStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	dto, err := h.buildReportingLineDTO(r.Context(), gs, accountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) adminSetReportingLine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	var req setReportingLineRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.PrimaryTeamID) != "" && !h.checkTeamScope(w, r, p, "admin.teams.write", strings.TrimSpace(req.PrimaryTeamID)) {
		return
	}
	gs, ok := h.Store.(governanceStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	pol := h.policy(r.Context())
	if _, err := gs.SetReportingLine(r.Context(), accountID, req.ManagerAccountID, req.PrimaryTeamID, p.AccountID, pol.MaxReportingDepth, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditReportingLineSet,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	dto, err := h.buildReportingLineDTO(r.Context(), gs, accountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) adminTransferDirectReports(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	var req transferReportsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	gs, ok := h.Store.(governanceStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "teams.unavailable")
		return
	}
	pol := h.policy(r.Context())
	moved, err := gs.TransferDirectReports(r.Context(), accountID, req.ToManagerAccountID, p.AccountID, pol.MaxReportingDepth, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditReportingTransfer,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"fromManagerAccountId": accountID,
		"toManagerAccountId":   strings.TrimSpace(req.ToManagerAccountID),
		"transferredCount":     moved,
	})
}
