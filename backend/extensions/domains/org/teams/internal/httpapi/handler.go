package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/teams"
)

var (
	auditTeamCreate        = audit.Define("teams.create")
	auditTeamUpdate        = audit.Define("teams.update")
	auditTeamDelete        = audit.Define("teams.delete")
	auditTeamMemberUpsert  = audit.Define("teams.member.upsert")
	auditTeamMemberRemove  = audit.Define("teams.member.remove")
	auditTeamMemberBatch   = audit.Define("teams.member.batch")
	auditTeamUserRemoveAll = audit.Define("teams.admin.user_remove_all")
)

type batchMemberStore interface {
	BatchMutateMembers(ctx context.Context, teamID string, add []api.BatchMemberEntry, remove []string, actorID string, now int64) (int, int, error)
	RemoveAllMembershipsForAccount(ctx context.Context, accountID string, now int64) (int64, error)
}

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Store     api.Store
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/teams", Handle: h.Guard.RequireSession(h.listTeams)},
		{Method: http.MethodGet, Path: "/api/v1/me/teams", Handle: h.Guard.RequireSession(h.listMyTeams)},
		{Method: http.MethodGet, Path: "/api/v1/teams/{teamId}", Handle: h.Guard.RequireSession(h.getTeam)},
		{Method: http.MethodGet, Path: "/api/v1/teams/{teamId}/members", Handle: h.Guard.RequireSession(h.listMembers)},
		{Method: http.MethodPost, Path: "/api/v1/teams/{teamId}/members", Handle: h.Guard.RequireActiveSession(h.teamManagerUpsertMember)},
		{Method: http.MethodDelete, Path: "/api/v1/teams/{teamId}/members/{accountId}", Handle: h.Guard.RequireActiveSession(h.teamManagerRemoveMember)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminCreateTeam)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/teams/{teamId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminUpdateTeam)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/teams/{teamId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminDeleteTeam)},
		{Method: http.MethodPut, Path: "/api/v1/admin/teams/{teamId}/members/{accountId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminUpsertMember)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/teams/{teamId}/members/{accountId}", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminRemoveMember)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams/{teamId}/members/batch", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminBatchMembers)},
		{Method: http.MethodPost, Path: "/api/v1/admin/teams/users/bulk", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminBulkUsersTeams)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{accountId}/teams", Permission: "admin.teams.read", Handle: h.Guard.RequirePermission("admin.teams.read", h.adminListUserTeams)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/users/{accountId}/teams", Permission: "admin.teams.write", Handle: h.Guard.RequirePermission("admin.teams.write", h.adminRemoveUserFromAllTeams)},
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
	TeamID          string   `json:"teamId"`
	Slug            string   `json:"slug"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitempty"`
	Kind            string   `json:"kind"`
	ParentTeamID    string   `json:"parentTeamId,omitempty"`
	AncestorTeamIDs []string `json:"ancestorTeamIds"`
	MemberCount     int64    `json:"memberCount"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
}

type memberDTO struct {
	TeamID    string `json:"teamId"`
	AccountID string `json:"accountId"`
	Role      string `json:"role"`
	AddedBy   string `json:"addedBy,omitempty"`
	AddedAt   string `json:"addedAt"`
}

type myTeamDTO struct {
	Team teamDTO `json:"team"`
	Role string  `json:"role"`
}

type createTeamRequest struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Kind         string `json:"kind,omitempty"`
	ParentTeamID string `json:"parentTeamId,omitempty"`
}

type updateTeamRequest struct {
	Slug         *string                    `json:"slug,omitempty"`
	Name         *string                    `json:"name,omitempty"`
	Description  *string                    `json:"description,omitempty"`
	Kind         *string                    `json:"kind,omitempty"`
	ParentTeamID transport.Optional[string] `json:"parentTeamId,omitempty"`
}

type batchMembersRequest struct {
	Add    []upsertMemberRequest `json:"add,omitempty"`
	Remove []string              `json:"remove,omitempty"`
}

type upsertMemberRequest struct {
	AccountID string `json:"accountId,omitempty"`
	Role      string `json:"role,omitempty"`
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
	return teamDTO{
		TeamID:          t.TeamID,
		Slug:            t.Slug,
		Name:            t.Name,
		Description:     t.Description,
		Kind:            t.Kind,
		ParentTeamID:    t.ParentTeamID,
		AncestorTeamIDs: anc,
		MemberCount:     t.MemberCount,
		CreatedAt:       fmtTime(t.CreatedAt),
		UpdatedAt:       fmtTime(t.UpdatedAt),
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
	case errors.Is(err, api.ErrHasChildTeams):
		h.writeErr(w, r, http.StatusConflict, "teams.has_children")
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

func (h Handlers) listTeams(w http.ResponseWriter, r *http.Request, _ access.Principal) {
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
	out := make([]memberDTO, 0, len(members))
	for _, m := range members {
		out = append(out, toMemberDTO(m))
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
	role, exists, err := h.Store.GetMemberRole(r.Context(), teamID, p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	if !exists || !teams.CanManageMembers(role) {
		h.writeErr(w, r, http.StatusForbidden, "teams.forbidden")
		return
	}
	var req upsertMemberRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	targetAccount := strings.TrimSpace(req.AccountID)
	if targetAccount == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "teams.invalid_input")
		return
	}
	m, err := h.Store.UpsertMember(r.Context(), teamID, targetAccount, req.Role, p.AccountID, clock.Now(h.Clock).UnixMilli())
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
	role, exists, err := h.Store.GetMemberRole(r.Context(), teamID, p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	if !exists || !teams.CanManageMembers(role) {
		h.writeErr(w, r, http.StatusForbidden, "teams.forbidden")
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
	created, err := h.Store.CreateTeam(r.Context(), api.CreateTeamInput{
		Slug:         req.Slug,
		Name:         req.Name,
		Description:  req.Description,
		Kind:         req.Kind,
		ParentTeamID: req.ParentTeamID,
		ActorID:      p.AccountID,
		Now:          clock.Now(h.Clock).UnixMilli(),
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
	in := api.UpdateTeamInput{
		TeamID:      teamID,
		Slug:        req.Slug,
		Name:        req.Name,
		Description: req.Description,
		Kind:        req.Kind,
		Now:         clock.Now(h.Clock).UnixMilli(),
	}
	if req.ParentTeamID.Set {
		if req.ParentTeamID.Null || strings.TrimSpace(req.ParentTeamID.Value) == "" {
			in.ClearParent = true
		} else {
			v := strings.TrimSpace(req.ParentTeamID.Value)
			in.ParentTeamID = &v
		}
	}
	updated, err := h.Store.UpdateTeam(r.Context(), in)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTeamUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("team", updated.TeamID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toTeamDTO(updated))
}

func (h Handlers) adminDeleteTeam(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if err := h.Store.DeleteTeam(r.Context(), teamID, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapStoreErr(w, r, err)
		return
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
	var req upsertMemberRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	m, err := h.Store.UpsertMember(r.Context(), teamID, accountID, req.Role, p.AccountID, clock.Now(h.Clock).UnixMilli())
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
	var req batchMembersRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if len(req.Add)+len(req.Remove) == 0 || len(req.Add)+len(req.Remove) > 200 {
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

type bulkUsersTeamsStore interface {
	BulkMutateUsersTeams(ctx context.Context, in api.BulkUsersTeamsInput) (api.BulkUsersTeamsResult, error)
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
	removed, err := bs.RemoveAllMembershipsForAccount(r.Context(), accountID, clock.Now(h.Clock).UnixMilli())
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
