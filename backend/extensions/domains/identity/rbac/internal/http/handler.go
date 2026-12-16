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
		{Method: http.MethodGet, Path: "/api/v1/admin/rbac/roles", Permission: "admin.rbac.roles.read", Handle: h.Guard.RequirePermission("admin.rbac.roles.read", h.listRoles)},
		{Method: http.MethodPost, Path: "/api/v1/admin/rbac/roles", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.createRole)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/rbac/roles/{roleId}", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.updateRole)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/rbac/roles/{roleId}", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.deleteRole)},
		{Method: http.MethodPut, Path: "/api/v1/admin/rbac/roles/{roleId}/permissions", Permission: "admin.rbac.roles.write", Handle: h.Guard.RequirePermission("admin.rbac.roles.write", h.setRolePermissions)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{uid}/roles", Permission: "admin.rbac.users.read", Handle: h.Guard.RequirePermission("admin.rbac.users.read", h.getUserRoles)},
		{Method: http.MethodPut, Path: "/api/v1/admin/users/{uid}/roles", Permission: "admin.rbac.users.write", Handle: h.Guard.RequirePermission("admin.rbac.users.write", h.setUserRoles)},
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

func readSearchQuery(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		return q
	}
	return strings.TrimSpace(r.URL.Query().Get("query"))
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
		RoleID:      id,
		Name:        in.Name,
		Category:    strings.TrimSpace(in.Category),
		Color:       in.Color,
		Description: strings.TrimSpace(in.Description),
		Permissions: []string{},
		CreatorID:   p.AccountID,
		EditorID:    p.AccountID,
		CreatedAt:   now,
		EditedAt:    now,
	})
	event := audit.Event{Action: audit.Define("rbac.role.create"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", id), Outcome: audit.Succeeded}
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
			h.writeErr(w, r, http.StatusConflict, "rbac.role_exists")
			return
		}
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
		return
	}
	audit.Emit(r.Context(), h.Audit, event)
	h.Responder.Created(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
}

func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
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
	rec, err := h.Repo.UpdateRole(r.Context(), api.UpdateRoleInput{
		RoleID:      roleID,
		ActorID:     p.AccountID,
		Name:        in.Name,
		Category:    in.Category,
		Color:       in.Color,
		Description: in.Description,
		Now:         clock.Now(h.Clock).UnixMilli(),
	})
	event := audit.Event{Action: audit.Define("rbac.role.update"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", roleID), Outcome: audit.Succeeded}
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		h.Responder.OK(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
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
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	roleID := strings.TrimSpace(r.PathValue("roleId"))
	if roleID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
		return
	}
	err := h.Repo.DeleteRole(r.Context(), roleID)
	event := audit.Event{Action: audit.Define("rbac.role.delete"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("role", roleID), Outcome: audit.Succeeded}
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		h.Responder.NoContent(w, r)
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.role_not_found")
	case errors.Is(err, api.ErrBuiltinProtected):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.builtin_protected")
	default:
		event.Outcome = audit.WriteFailure(err)
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) setRolePermissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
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
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		h.Responder.OK(w, r, toRoleData(transport.AcceptedLocales(r.Context()), rec))
	case errors.Is(err, api.ErrAbsent):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusNotFound, "rbac.role_not_found")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	case errors.Is(err, api.ErrBuiltinProtected):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.builtin_protected")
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
		h.Responder.OK(w, r, UserRolesData{
			AccountID: rec.AccountID,
			UID:       rec.UID,
			Email:     rec.Email,
			RoleNames: rec.RoleNames,
			Roles:     roles,
		})
	case errors.Is(err, api.ErrAbsent):
		h.writeErr(w, r, http.StatusNotFound, "rbac.user_not_found")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "rbac.service_unavailable")
	}
}

func (h *Handler) setUserRoles(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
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
			Now:               clock.Now(h.Clock).UnixMilli(),
		})
	} else {
		err = h.Repo.SetUserRoles(r.Context(), uid, roles, clock.Now(h.Clock).UnixMilli())
	}
	event := audit.Event{Action: audit.Define("rbac.user.roles.set"), Actor: audit.UUID(p.AccountID), Object: audit.Ref("user", strconv.FormatInt(uid, 10)), Outcome: audit.Succeeded}
	switch {
	case err == nil:
		audit.Emit(r.Context(), h.Audit, event)
		h.Responder.OK(w, r, map[string]any{"uid": uid, "roles": roles})
	case errors.Is(err, api.ErrRoleEscalation):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusForbidden, "rbac.role_escalation_forbidden")
	case errors.Is(err, api.ErrCannotDemoteSelf):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.cannot_demote_self")
	case errors.Is(err, api.ErrLastSuperAdmin):
		event.Outcome = audit.Denied
		audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusConflict, "rbac.last_super_admin")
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
		// Best-effort durable audit emission after bulk role assignment completes.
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
		// Best-effort audit emission for rejected oversized batch.
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErrParams(w, r, http.StatusUnprocessableEntity, "rbac.batch_limit_exceeded", map[string]any{"max": api.MaxBulkRoleUsers})
	case errors.Is(err, api.ErrInvalidBulkInput):
		event.Outcome = audit.Denied
		// Best-effort audit emission for invalid bulk role input.
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.invalid_input")
	case errors.Is(err, api.ErrRBACReference):
		event.Outcome = audit.Denied
		// Best-effort audit emission for missing role references.
		_ = audit.Emit(r.Context(), h.Audit, event)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "rbac.reference_not_found")
	default:
		event.Outcome = audit.WriteFailure(err)
		// Best-effort audit emission for bulk role storage failure.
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
