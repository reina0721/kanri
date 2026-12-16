package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/locales"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handler struct {
	Repo      api.Repository
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Clock     clock.Source
}

func New(repo api.Repository, guard Guard, responder transport.Responder, recorder audit.Recorder, clk clock.Source) *Handler {
	return &Handler{Repo: repo, Guard: guard, Responder: responder, Audit: recorder, Clock: clk}
}

func (h *Handler) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/permissions", Permission: "admin.rbac.permissions.read", Handle: h.Guard.RequirePermission("admin.rbac.permissions.read", h.listPermissions)},
		{Method: http.MethodPost, Path: "/api/v1/admin/rbac/permissions", Permission: "admin.rbac.permissions.write", Handle: h.Guard.RequirePermission("admin.rbac.permissions.write", h.createPermission)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/rbac/permissions/{permissionId}", Permission: "admin.rbac.permissions.write", Handle: h.Guard.RequirePermission("admin.rbac.permissions.write", h.deletePermission)},
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/templates", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.listTemplates)},
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/roles", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.listRoles)},
		{Method: http.MethodPost, Path: "/api/v1/admin/rbac/roles", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.createRole)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/rbac/roles/{roleId}", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.updateRole)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/rbac/roles/{roleId}", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.deleteRole)},
		{Method: http.MethodPut, Path: "/api/v1/admin/rbac/roles/{roleId}/permissions", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.setRolePermissions)},
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/roles/{roleId}/assignments", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.listRoleAssignments)},
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/roles/{roleId}/impact", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.getRoleImpact)},
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/team-bindings", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.listTeamBindings)},
		{Method: http.MethodPost, Path: "/api/v1/admin/rbac/team-bindings", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.createTeamBinding)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/rbac/team-bindings/{bindingId}", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.updateTeamBinding)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/rbac/team-bindings/{bindingId}", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.deleteTeamBinding)},
		{Method: http.MethodGet, Path: "/api/v1/admin/teams/{teamId}/roles", Permission: "admin.teams.read", Handle: h.Guard.RequirePermission("admin.teams.read", h.listTeamEffectiveRoles)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{uid}/roles", Permission: "admin.rbac.users.read", Handle: h.Guard.RequirePermission("admin.rbac.users.read", h.getUserRoles)},
		{Method: http.MethodPut, Path: "/api/v1/admin/users/{uid}/roles", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.setUserRoles)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{uid}/rbac-effective", Permission: "admin.rbac.users.read", Handle: h.Guard.RequirePermission("admin.rbac.users.read", h.explainUserRBAC)},
		{Method: http.MethodPost, Path: "/api/v1/admin/rbac/users/bulk-roles", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.bulkUserRoles)},
		{Method: http.MethodGet, Path: "/api/v1/me/permissions", Handle: h.Guard.RequireSession(h.getMyPermissions)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "rbac"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, details ...transport.FieldError) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil, details...)
}

func (h *Handler) writeErrParams(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any, details ...transport.FieldError) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params, details...)
}

func (h *Handler) checkDynamicElevatedBearer(w http.ResponseWriter, r *http.Request, p access.Principal) bool {
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok || !ext.RequireElevatedBearer(r.Context()) {
		return true
	}
	if p.AuthMethod != access.AuthBearer {
		h.writeErr(w, r, http.StatusUnauthorized, "rbac.elevated_bearer_required")
		return false
	}
	return true
}

func readSearchQuery(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		return q
	}
	return strings.TrimSpace(r.URL.Query().Get("query"))
}

func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	recs := builtinRoleTemplates()
	out := make([]RoleTemplateData, 0, len(recs))
	for _, rec := range recs {
		out = append(out, RoleTemplateData{
			Key:         rec.Key,
			Name:        rec.Name,
			Category:    rec.Category,
			Permissions: rec.Permissions,
		})
	}
	h.Responder.OK(w, r, out)
}

func builtinRoleTemplates() []api.RoleTemplateRecord {
	return []api.RoleTemplateRecord{
		{
			Key:      "org_admin",
			Name:     "org_admin",
			Category: "governance",
			Permissions: []string{
				"admin.users.read", "admin.users.create", "admin.users.write", "admin.users.delete",
				"admin.accounts.moderate", "admin.invitations.read", "admin.invitations.write",
				"admin.teams.read", "admin.teams.write",
				"admin.sync.clients.read", "admin.sync.clients.write",
			},
		},
		{
			Key:      "dept_delegated_admin",
			Name:     "dept_delegated_admin",
			Category: "governance",
			Permissions: []string{
				"admin.users.read", "admin.users.create", "admin.users.write",
				"admin.teams.read", "admin.teams.write",
			},
		},
		{
			Key:      "space_acl_admin",
			Name:     "space_acl_admin",
			Category: "governance",
			Permissions: []string{
				"admin.users.read", "admin.spaces.read", "admin.spaces.write",
				"admin.spaces.override-acl", "admin.acl.presets.write",
			},
		},
		{
			Key:      "security_auditor",
			Name:     "security_auditor",
			Category: "compliance",
			Permissions: []string{
				"admin.users.read", "admin.teams.read", "admin.spaces.read", "admin.sync.clients.read",
				"admin.rbac.roles.read", "admin.rbac.permissions.read", "admin.rbac.users.read",
				"admin.audit.read", "admin.retention.read", "admin.dlp.read", "admin.cluster.read",
			},
		},
		{
			Key:      "ops_admin",
			Name:     "ops_admin",
			Category: "operations",
			Permissions: []string{
				"admin.storage.read", "admin.storage.write",
				"admin.runtimeconfig.read", "admin.runtimeconfig.write",
				"admin.featureflags.read", "admin.featureflags.write",
				"admin.system_update.read", "admin.system_update.manage",
				"admin.jobs.read", "admin.jobs.write",
				"admin.cluster.read", "admin.maintenance.read", "admin.maintenance.write",
				"admin.secrets.read",
			},
		},
		{
			Key:         "space_creator",
			Name:        "space_creator",
			Category:    "workspace",
			Permissions: []string{"spaces.create"},
		},
	}
}

func (h *Handler) listPermissions(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_pagination", errs...)
		return
	}
	q := api.SearchQuery{
		Page:     pg.Page,
		PageSize: pg.PageSize,
		Query:    readSearchQuery(r),
		Category: strings.TrimSpace(r.URL.Query().Get("category")),
	}
	accepted := transport.AcceptedLocales(r.Context())
	q.MatchingIDs = matchingPermissionIDs(accepted, q.Query)
	rows, total, err := h.Repo.ListPermissions(r.Context(), q)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	out := make([]PermissionData, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPermissionData(accepted, row))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{
		Page: pg.Page, PageSize: pg.PageSize, Total: total, HasMore: int64(pg.Page*pg.PageSize) < total,
	}})
}

func (h *Handler) createPermission(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	var in CreatePermissionRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if !permissionCodeRe.MatchString(in.Code) || (in.Color != "" && !hexColorRe.MatchString(in.Color)) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	id, err := entropy.UUIDv7(nil)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	now := clock.Now(h.Clock).UnixMilli()
	rec, err := h.Repo.CreatePermission(r.Context(), api.PermissionRecord{
		PermissionID: id,
		Code:         in.Code,
		Category:     strings.TrimSpace(in.Category),
		Color:        in.Color,
		Description:  strings.TrimSpace(in.Description),
		CreatorID:    p.AccountID,
		EditorID:     p.AccountID,
		CreatedAt:    now,
		EditedAt:     now,
	})
	event := audit.Event{Action: audit.Define("rbac.permission.create"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("permission", id), Outcome: audit.Succeeded}
	if err != nil {
		if errors.Is(err, api.ErrBuiltinProtected) {
			event.Outcome = audit.Denied
			audit.Emit(r.Context(), h.Audit, event)
			h.writeErr(w, r, http.StatusForbidden, "rbac.builtin_protected")
			return
		}
		if errors.Is(err, api.ErrDuplicate) {
			event.Outcome = audit.Denied
			audit.Emit(r.Context(), h.Audit, event)
			h.writeErr(w, r, http.StatusConflict, "rbac.permission_exists")
			return
		}
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.Created(w, r, toPermissionData(transport.AcceptedLocales(r.Context()), rec))
}

func (h *Handler) deletePermission(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	permID := strings.TrimSpace(r.PathValue("permissionId"))
	if permID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	err := h.Repo.DeletePermission(r.Context(), permID)
	event := audit.Event{Action: audit.Define("rbac.permission.delete"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("permission", permID), Outcome: audit.Succeeded}
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		h.Responder.NoContent(w, r)
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.permission_not_found")
	case errors.Is(err, api.ErrRBACAssigned):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.permission_assigned")
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) listRoles(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_pagination", errs...)
		return
	}
	q := api.SearchQuery{
		Page:     pg.Page,
		PageSize: pg.PageSize,
		Query:    readSearchQuery(r),
		Category: strings.TrimSpace(r.URL.Query().Get("category")),
	}
	accepted := transport.AcceptedLocales(r.Context())
	if descriptionMatches(accepted, q.Query, builtin.SuperAdminDescription) {
		q.MatchingIDs = append(q.MatchingIDs, builtin.SuperAdminID)
	}
	if descriptionMatches(accepted, q.Query, builtin.DefaultUserRoleDescription) {
		q.MatchingIDs = append(q.MatchingIDs, builtin.DefaultUserRoleID)
	}
	rows, total, err := h.Repo.ListRoles(r.Context(), q)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	out := make([]RoleData, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRoleData(accepted, row))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{
		Page: pg.Page, PageSize: pg.PageSize, Total: total, HasMore: int64(pg.Page*pg.PageSize) < total,
	}})
}

func (h *Handler) createRole(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	var in CreateRoleRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || (in.Color != "" && !hexColorRe.MatchString(in.Color)) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	id, err := entropy.UUIDv7(nil)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	now := clock.Now(h.Clock).UnixMilli()
	rec, err := h.Repo.CreateRole(r.Context(), api.RoleRecord{
		RoleID:        id,
		Name:          in.Name,
		Category:      strings.TrimSpace(in.Category),
		Color:         in.Color,
		Description:   strings.TrimSpace(in.Description),
		Permissions:   []string{},
		ParentRoleIDs: in.ParentRoleIDs,
		CreatorID:     p.AccountID,
		EditorID:      p.AccountID,
		CreatedAt:     now,
		EditedAt:      now,
	})
	event := audit.Event{Action: audit.Define("rbac.role.create"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", id), Outcome: audit.Succeeded}
	if err != nil {
		h.mapRoleMutationErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.Created(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
}

func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var in UpdateRoleRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	if in.Color != nil && *in.Color != "" && !hexColorRe.MatchString(*in.Color) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	upd := api.UpdateRoleInput{
		RoleID:            roleID,
		ActorID:           p.AccountID,
		ActorIsSuperAdmin: actorIsSuperAdmin,
		Name:              in.Name,
		Category:          in.Category,
		Color:             in.Color,
		Description:       in.Description,
		Now:               clock.Now(h.Clock).UnixMilli(),
	}
	if in.ParentRoleIDs != nil {
		upd.HasParentRoleIDs = true
		upd.ParentRoleIDs = *in.ParentRoleIDs
	}
	rec, err := h.Repo.UpdateRole(r.Context(), upd)
	event := audit.Event{Action: audit.Define("rbac.role.update"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", roleID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapRoleMutationErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.OK(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
}

func (h *Handler) mapRoleMutationErr(w http.ResponseWriter, r *http.Request, event audit.Event, err error) {
	switch {
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.role_not_found")
	case errors.Is(err, api.ErrDuplicate):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.role_exists")
	case errors.Is(err, api.ErrBuiltinProtected):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.builtin_protected")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	case errors.Is(err, api.ErrRoleCycle):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.role_cycle")
	case errors.Is(err, api.ErrRoleDepth):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.role_depth_exceeded")
	case errors.Is(err, api.ErrRoleInherited):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.role_inherited")
	case errors.Is(err, api.ErrDelegationSuperset):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.delegation_superset_forbidden")
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	err := h.Repo.DeleteRole(r.Context(), roleID)
	event := audit.Event{Action: audit.Define("rbac.role.delete"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", roleID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapRoleMutationErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.NoContent(w, r)
}

func (h *Handler) setRolePermissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var in SetRolePermissionsRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	perms, ok := dedupeTrimmed(in.Permissions)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	rec, err := h.Repo.SetRolePermissions(r.Context(), roleID, p.AccountID, perms, clock.Now(h.Clock).UnixMilli())
	event := audit.Event{Action: audit.Define("rbac.role.permissions.set"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", roleID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapRoleMutationErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.OK(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
}

func toTeamBindingData(rec api.TeamRoleBindingRecord) TeamRoleBindingData {
	mRoles := rec.MemberRoles
	if mRoles == nil {
		mRoles = []string{}
	}
	return TeamRoleBindingData{
		BindingID:       rec.BindingID,
		TeamID:          rec.TeamID,
		TeamName:        rec.TeamName,
		RoleID:          rec.RoleID,
		RoleName:        rec.RoleName,
		IncludeSubteams: rec.IncludeSubteams,
		MemberRoles:     mRoles,
		ScopeKind:       rec.ScopeKind,
		ScopeTeamID:     rec.ScopeTeamID,
		ExpiresAt:       formatOptionalMillis(rec.ExpiresAt),
		Note:            rec.Note,
		CreatedBy:       rec.CreatedBy,
		CreatedAt:       formatMillis(rec.CreatedAt),
		UpdatedAt:       formatMillis(rec.UpdatedAt),
		Inherited:       rec.Inherited,
	}
}

func (h *Handler) getRoleImpact(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	insp, ok := h.Repo.(api.RoleImpactInspector)
	if !ok {
		h.Responder.OK(w, r, map[string]any{
			"roleId":        roleID,
			"roleName":      "",
			"assignedUsers": int64(0),
			"teamBindings":  int64(0),
			"childRoles":    []string{},
			"domainImpacts": []any{},
		})
		return
	}
	imp, err := insp.InspectRoleImpact(r.Context(), roleID)
	if err != nil {
		if errors.Is(err, api.ErrAbsent) {
			h.writeErr(w, r, http.StatusNotFound, "rbac.role_not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	childRoles := imp.ChildRoles
	if childRoles == nil {
		childRoles = []string{}
	}
	domainImpacts := make([]map[string]any, 0, len(imp.DomainImpacts))
	for _, d := range imp.DomainImpacts {
		counts := d.Counts
		if counts == nil {
			counts = map[string]int64{}
		}
		blocks := d.Blocks
		if blocks == nil {
			blocks = []string{}
		}
		domainImpacts = append(domainImpacts, map[string]any{
			"domain": d.Domain,
			"counts": counts,
			"blocks": blocks,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"roleId":        imp.RoleID,
		"roleName":      imp.RoleName,
		"assignedUsers": imp.AssignedUsers,
		"teamBindings":  imp.TeamBindings,
		"childRoles":    childRoles,
		"domainImpacts": domainImpacts,
	})
}

func (h *Handler) listRoleAssignments(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_pagination", errs...)
		return
	}
	rec, err := ext.ListRoleAssignments(r.Context(), roleID, pg.Page, pg.PageSize)
	if err != nil {
		if errors.Is(err, api.ErrAbsent) {
			h.writeErr(w, r, http.StatusNotFound, "rbac.role_not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	users := make([]RoleUserAssigneeData, 0, len(rec.Users))
	for _, u := range rec.Users {
		users = append(users, RoleUserAssigneeData{
			AccountID:   u.AccountID,
			UID:         u.UID,
			Email:       u.Email,
			ScopeKind:   u.ScopeKind,
			ScopeTeamID: u.ScopeTeamID,
			ExpiresAt:   formatOptionalMillis(u.ExpiresAt),
			Note:        u.Note,
			UpdatedAt:   formatMillis(u.UpdatedAt),
		})
	}
	bindings := make([]TeamRoleBindingData, 0, len(rec.TeamBindings))
	for _, b := range rec.TeamBindings {
		bindings = append(bindings, toTeamBindingData(b))
	}
	h.Responder.OK(w, r, RoleAssignmentsData{
		RoleID:       rec.RoleID,
		RoleName:     rec.RoleName,
		Users:        users,
		UsersTotal:   rec.UsersTotal,
		TeamBindings: bindings,
		TeamsTotal:   rec.TeamsTotal,
	})
}

func (h *Handler) listTeamBindings(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_pagination", errs...)
		return
	}
	includeExpired := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("includeExpired")), "true") || r.URL.Query().Get("includeExpired") == "1"
	rows, total, err := ext.ListTeamRoleBindings(r.Context(), api.TeamRoleBindingsQuery{
		TeamID:         strings.TrimSpace(r.URL.Query().Get("teamId")),
		RoleID:         strings.TrimSpace(r.URL.Query().Get("roleId")),
		IncludeExpired: includeExpired,
		Page:           pg.Page,
		PageSize:       pg.PageSize,
	})
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	out := make([]TeamRoleBindingData, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTeamBindingData(row))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{
		Page: pg.Page, PageSize: pg.PageSize, Total: total, HasMore: int64(pg.Page*pg.PageSize) < total,
	}})
}

func (h *Handler) listTeamEffectiveRoles(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if teamID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	rec, err := ext.ListEffectiveTeamRoles(r.Context(), teamID)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	direct := make([]TeamRoleBindingData, 0, len(rec.DirectBindings))
	for _, b := range rec.DirectBindings {
		direct = append(direct, toTeamBindingData(b))
	}
	inherited := make([]TeamRoleBindingData, 0, len(rec.InheritedBindings))
	for _, b := range rec.InheritedBindings {
		inherited = append(inherited, toTeamBindingData(b))
	}
	h.Responder.OK(w, r, TeamEffectiveRolesData{
		TeamID:             rec.TeamID,
		TeamName:           rec.TeamName,
		DirectBindings:     direct,
		InheritedBindings:  inherited,
		RoleBoundProtected: rec.RoleBoundProtected,
	})
}

func (h *Handler) createTeamBinding(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	var in CreateTeamRoleBindingRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	roleRef := strings.TrimSpace(in.RoleID)
	if roleRef == "" {
		roleRef = strings.TrimSpace(in.RoleName)
	}
	if strings.TrimSpace(in.TeamID) == "" || roleRef == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	expMs, ok := parseOptionalRFC3339(in.ExpiresAt)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	includeSub := true
	if in.IncludeSubteams != nil {
		includeSub = *in.IncludeSubteams
	}
	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	rec, err := ext.CreateTeamRoleBinding(r.Context(), api.CreateTeamRoleBindingInput{
		ActorAccountID:    p.AccountID,
		ActorIsSuperAdmin: actorIsSuperAdmin,
		TeamID:            in.TeamID,
		RoleIDOrName:      roleRef,
		IncludeSubteams:   includeSub,
		MemberRoles:       in.MemberRoles,
		ScopeKind:         in.ScopeKind,
		ScopeTeamID:       in.ScopeTeamID,
		ExpiresAt:         expMs,
		Note:              in.Note,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	event := audit.Event{Action: audit.Define("rbac.team_binding.create"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("team", in.TeamID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapBindingErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.Created(w, r, toTeamBindingData(rec))
}

func (h *Handler) updateTeamBinding(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	bindingID := strings.TrimSpace(r.PathValue("bindingId"))
	if bindingID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var in UpdateTeamRoleBindingRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	expMs, ok := parseOptionalRFC3339(in.ExpiresAt)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	upd := api.UpdateTeamRoleBindingInput{
		ActorAccountID:    p.AccountID,
		ActorIsSuperAdmin: actorIsSuperAdmin,
		BindingID:         bindingID,
		IncludeSubteams:   in.IncludeSubteams,
		ScopeKind:         in.ScopeKind,
		ScopeTeamID:       in.ScopeTeamID,
		ExpiresAt:         expMs,
		ClearExpiry:       in.ClearExpiry,
		Note:              in.Note,
		Now:               clock.Now(h.Clock).UnixMilli(),
	}
	if in.MemberRoles != nil {
		upd.HasMemberRoles = true
		upd.MemberRoles = *in.MemberRoles
	}
	rec, err := ext.UpdateTeamRoleBinding(r.Context(), upd)
	event := audit.Event{Action: audit.Define("rbac.team_binding.update"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("team_binding", bindingID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapBindingErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.OK(w, r, toTeamBindingData(rec))
}

func (h *Handler) deleteTeamBinding(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	bindingID := strings.TrimSpace(r.PathValue("bindingId"))
	if bindingID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	err := ext.DeleteTeamRoleBinding(r.Context(), bindingID, p.AccountID, actorIsSuperAdmin)
	event := audit.Event{Action: audit.Define("rbac.team_binding.delete"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("team_binding", bindingID), Outcome: audit.Succeeded}
	if err != nil {
		h.mapBindingErr(w, r, event, err)
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.NoContent(w, r)
}

func (h *Handler) mapBindingErr(w http.ResponseWriter, r *http.Request, event audit.Event, err error) {
	switch {
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.binding_not_found")
	case errors.Is(err, api.ErrTeamNotFound):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.team_not_found")
	case errors.Is(err, api.ErrDuplicate):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.binding_exists")
	case errors.Is(err, api.ErrSuperAdminTeamBindingDeny):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.super_admin_team_binding_forbidden")
	case errors.Is(err, api.ErrRoleEscalation):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.role_escalation_forbidden")
	case errors.Is(err, api.ErrDelegationSuperset):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.delegation_superset_forbidden")
	case errors.Is(err, api.ErrTeamBindingLimit):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.team_binding_limit_exceeded")
	case errors.Is(err, api.ErrSoDConflict):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.sod_conflict")
	case errors.Is(err, api.ErrInvalidScope), errors.Is(err, api.ErrInvalidBulkInput):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) getUserRoles(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_uid")
		return
	}
	rec, err := h.Repo.GetUserRoles(r.Context(), uid)
	switch {
	case err == nil:
		roles := make([]RoleData, 0, len(rec.Roles))
		for _, role := range rec.Roles {
			roles = append(roles, toRoleData(transport.AcceptedLocales(r.Context()), role))
		}
		assignments := make([]UserRoleAssignmentData, 0, len(rec.Assignments))
		for _, a := range rec.Assignments {
			assignments = append(assignments, UserRoleAssignmentData{
				RoleID:      a.RoleID,
				RoleName:    a.RoleName,
				ScopeKind:   a.ScopeKind,
				ScopeTeamID: a.ScopeTeamID,
				ExpiresAt:   formatOptionalMillis(a.ExpiresAt),
				Note:        a.Note,
				GrantedBy:   a.GrantedBy,
				UpdatedAt:   formatMillis(a.UpdatedAt),
			})
		}
		inherited := rec.InheritedRoles
		if inherited == nil {
			inherited = []string{}
		}
		effective := rec.EffectiveRoles
		if effective == nil {
			effective = rec.RoleNames
		}
		h.Responder.OK(w, r, UserRolesData{
			AccountID:      rec.AccountID,
			UID:            rec.UID,
			Email:          rec.Email,
			RoleNames:      rec.RoleNames,
			InheritedRoles: inherited,
			EffectiveRoles: effective,
			Assignments:    assignments,
			Roles:          roles,
		})
	case errors.Is(err, api.ErrAbsent):
		h.writeErr(w, r, http.StatusNotFound, "rbac.user_not_found")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) explainUserRBAC(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ext, ok := h.Repo.(api.ExtendedRepository)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_uid")
		return
	}
	targetPerm := strings.TrimSpace(r.URL.Query().Get("permission"))
	res, err := ext.ExplainAccountRBAC(r.Context(), uid, targetPerm, clock.Now(h.Clock).UnixMilli())
	switch {
	case err == nil:
		h.Responder.OK(w, r, toRBACExplainData(res))
	case errors.Is(err, api.ErrAbsent):
		h.writeErr(w, r, http.StatusNotFound, "rbac.user_not_found")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) setUserRoles(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_uid")
		return
	}
	var in SetUserRolesRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	roles, ok := dedupeTrimmed(in.Roles)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	var richAssignments []api.UserRoleAssignmentInput
	for _, reqA := range in.Assignments {
		rn := strings.TrimSpace(reqA.RoleName)
		if rn == "" {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
			return
		}
		expMs, expOK := parseOptionalRFC3339(reqA.ExpiresAt)
		if !expOK {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
			return
		}
		richAssignments = append(richAssignments, api.UserRoleAssignmentInput{
			RoleName:    rn,
			ScopeKind:   reqA.ScopeKind,
			ScopeTeamID: reqA.ScopeTeamID,
			ExpiresAt:   expMs,
			Note:        reqA.Note,
		})
	}

	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	if guarded, ok := h.Repo.(api.GuardedUserRoleAssigner); ok {
		err = guarded.SetUserRolesGuarded(r.Context(), api.SetUserRolesGuardedInput{
			ActorAccountID:    p.AccountID,
			ActorUID:          p.UID,
			ActorIsSuperAdmin: actorIsSuperAdmin,
			TargetUID:         uid,
			Roles:             roles,
			Assignments:       richAssignments,
			Now:               clock.Now(h.Clock).UnixMilli(),
		})
	} else {
		err = h.Repo.SetUserRoles(r.Context(), uid, roles, clock.Now(h.Clock).UnixMilli())
	}
	event := audit.Event{Action: audit.Define("rbac.user.roles.set"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("user", strconv.FormatInt(uid, 10)), Outcome: audit.Succeeded}
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		outRoles := roles
		if len(outRoles) == 0 {
			for _, a := range richAssignments {
				outRoles = append(outRoles, a.RoleName)
			}
		}
		h.Responder.OK(w, r, map[string]any{"uid": uid, "roles": outRoles})
	case errors.Is(err, api.ErrRoleEscalation):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.role_escalation_forbidden")
	case errors.Is(err, api.ErrDelegationSuperset):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.delegation_superset_forbidden")
	case errors.Is(err, api.ErrCannotDemoteSelf):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.cannot_demote_self")
	case errors.Is(err, api.ErrLastSuperAdmin):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.last_super_admin")
	case errors.Is(err, api.ErrSoDConflict):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.sod_conflict")
	case errors.Is(err, api.ErrInvalidScope):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
	case errors.Is(err, api.ErrTeamNotFound):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.team_not_found")
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.user_not_found")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) bulkUserRoles(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkDynamicElevatedBearer(w, r, p) {
		return
	}
	assigner, ok := h.Repo.(api.BulkUserRoleAssigner)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	var in BulkUserRolesRequest
	if !h.Responder.Decode(w, r, &in) {
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "add"
	}
	var actorIsSuperAdmin bool
	if eff, effErr := h.Repo.GetAccountEffectivePermissions(r.Context(), p.AccountID); effErr == nil && eff.IsSuperAdmin {
		actorIsSuperAdmin = true
	}
	res, err := assigner.BulkSetUserRoles(r.Context(), api.BulkUserRolesInput{
		ActorAccountID:    p.AccountID,
		ActorUID:          p.UID,
		ActorIsSuperAdmin: actorIsSuperAdmin,
		UIDs:              in.UIDs,
		RoleIDs:           in.RoleIDs,
		Mode:              mode,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	event := audit.Event{
		Action:  audit.Define("rbac.users.bulk_roles"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("rbac_users", "bulk_roles:"+mode),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		if len(res.SucceededUIDs) == 0 && len(res.Failed) > 0 {
			event.Outcome = audit.Denied
		}
		_ = audit.Emit(r.Context(), h.Audit, event)
		succeeded := res.SucceededUIDs
		if succeeded == nil {
			succeeded = []int64{}
		}
		failed := make([]BulkUserRoleFailureData, 0, len(res.Failed))
		for _, f := range res.Failed {
			failed = append(failed, BulkUserRoleFailureData{
				UID:     f.UID,
				Code:    f.Code,
				Message: f.Message,
			})
		}
		h.Responder.OK(w, r, BulkUserRolesData{
			SucceededUIDs: succeeded,
			Failed:        failed,
		})
	case errors.Is(err, api.ErrBatchLimit):
		event.Outcome = audit.Denied
		_ = audit.Emit(r.Context(), h.Audit, event)
		maxUsers := api.MaxBulkRoleUsers
		if ext, ok := h.Repo.(api.ExtendedRepository); ok {
			maxUsers = ext.MaxBulkUsers(r.Context())
		}
		h.writeErrParams(w, r, http.StatusUnprocessableEntity, "rbac.batch_limit_exceeded", map[string]any{"max": maxUsers})
	case errors.Is(err, api.ErrInvalidBulkInput):
		event.Outcome = audit.Denied
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	default:
		event.Outcome = audit.WriteFailure(err)
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) BuildMyPermissions(ctx context.Context, accountID string) (any, error) {
	rec, err := h.Repo.GetAccountEffectivePermissions(ctx, accountID)
	if err != nil {
		return nil, err
	}
	roleNames := rec.RoleNames
	if roleNames == nil {
		roleNames = []string{}
	}
	perms := rec.Permissions
	if perms == nil {
		perms = []string{}
	}
	return MyPermissionsData{
		AccountID:    rec.AccountID,
		RoleNames:    roleNames,
		Permissions:  perms,
		IsSuperAdmin: rec.IsSuperAdmin,
	}, nil
}

func (h *Handler) getMyPermissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	data, err := h.BuildMyPermissions(r.Context(), p.AccountID)
	switch {
	case err == nil:
		h.Responder.OK(w, r, data)
	case errors.Is(err, api.ErrAbsent):
		h.writeErr(w, r, http.StatusNotFound, "rbac.user_not_found")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}
