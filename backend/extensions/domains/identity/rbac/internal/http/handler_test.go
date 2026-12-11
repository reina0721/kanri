package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error { f[r.ID] = r.Handle; return nil }

type fakeGuard struct{ principal access.Principal }

func (g fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}
func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeRepo struct {
	deletePermErr error
	deleteRoleErr error
	updateRoleErr error
	userErr       error
}

func (f fakeRepo) CreatePermission(_ context.Context, r api.PermissionRecord) (api.PermissionRecord, error) {
	return r, nil
}
func (f fakeRepo) DeletePermission(context.Context, string) error { return f.deletePermErr }
func (f fakeRepo) ListPermissions(context.Context, api.SearchQuery) ([]api.PermissionRecord, int64, error) {
	return []api.PermissionRecord{}, 0, nil
}
func (f fakeRepo) CreateRole(_ context.Context, r api.RoleRecord) (api.RoleRecord, error) {
	return r, nil
}
func (f fakeRepo) UpdateRole(_ context.Context, in api.UpdateRoleInput) (api.RoleRecord, error) {
	if f.updateRoleErr != nil {
		return api.RoleRecord{}, f.updateRoleErr
	}
	name := "updated"
	if in.Name != nil {
		name = *in.Name
	}
	return api.RoleRecord{RoleID: in.RoleID, Name: name}, nil
}
func (f fakeRepo) DeleteRole(context.Context, string) error { return f.deleteRoleErr }
func (f fakeRepo) ListRoles(context.Context, api.SearchQuery) ([]api.RoleRecord, int64, error) {
	return []api.RoleRecord{}, 0, nil
}
func (f fakeRepo) SetRolePermissions(_ context.Context, roleID, _ string, codes []string, _ int64) (api.RoleRecord, error) {
	return api.RoleRecord{RoleID: roleID, Name: "editor", Permissions: codes}, nil
}
func (f fakeRepo) GetUserRoles(_ context.Context, uid int64) (api.UserRolesRecord, error) {
	if f.userErr != nil {
		return api.UserRolesRecord{}, f.userErr
	}
	return api.UserRolesRecord{AccountID: "0194a1b2-0000-7000-8000-000000000007", UID: uid, Email: "a@example.test", RoleNames: []string{"admin"}}, nil
}
func (f fakeRepo) SetUserRoles(context.Context, int64, []string, int64) error { return f.userErr }
func (f fakeRepo) GetAccountEffectivePermissions(_ context.Context, accountID string) (api.EffectivePermissionsRecord, error) {
	return api.EffectivePermissionsRecord{
		AccountID:    accountID,
		RoleNames:    []string{"super_admin"},
		Permissions:  []string{"*"},
		IsSuperAdmin: true,
	}, nil
}

func TestRBACModernHTTPContractsAndI18n(t *testing.T) {
	routes := fakeRoutes{}
	h := New(fakeRepo{deletePermErr: api.ErrRBACAssigned, deleteRoleErr: api.ErrBuiltinProtected}, fakeGuard{principal: access.Principal{AccountID: "admin-1", UID: 1}}, stubResponder{}, nil, nil)
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 12 {
		t.Fatalf("expected 12 modern RBAC routes, got %d", len(routes))
	}

	// 1. Empty permission list returns 200 OK with empty array (no legacy error!)
	rec := httptest.NewRecorder()
	routes["GET /api/v1/admin/rbac/permissions"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/rbac/permissions?page=1&pageSize=20", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"data":[]`) {
		t.Fatalf("unexpected empty list: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Create logical permission code -> 201 Created
	rec = httptest.NewRecorder()
	routes["POST /api/v1/admin/rbac/permissions"].ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/rbac/permissions", strings.NewReader(`{"code":"admin.secrets.read","category":"secrets"}`)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"admin.secrets.read"`) {
		t.Fatalf("unexpected create permission: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Delete assigned permission by path param (no body!) -> 409 localized in zh-Hans
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/rbac/permissions/0194a1b2-0000-7000-8000-000000000001", nil)
	req.SetPathValue("permissionId", "0194a1b2-0000-7000-8000-000000000001")
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans"}))
	rec = httptest.NewRecorder()
	routes["DELETE /api/v1/admin/rbac/permissions/{permissionId}"].ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || rec.Header().Get("Content-Language") != "zh-Hans" || !strings.Contains(rec.Body.String(), `"rbac.permission_assigned"`) {
		t.Fatalf("unexpected delete assigned: %d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}

	// 4. Get user roles -> 200 OK
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/7/roles", nil)
	req.SetPathValue("uid", "7")
	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/users/{uid}/roles"].ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"uid":7`) {
		t.Fatalf("unexpected user roles: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Hyphenated permission code allowed -> 201 Created
	rec = httptest.NewRecorder()
	routes["POST /api/v1/admin/rbac/permissions"].ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/rbac/permissions", strings.NewReader(`{"code":"admin.spaces.override-acl","category":"library"}`)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"admin.spaces.override-acl"`) {
		t.Fatalf("hyphenated permission code should succeed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Deleting built-in role -> 409 rbac.builtin_protected
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/rbac/roles/super-admin-id", nil)
	req.SetPathValue("roleId", "super-admin-id")
	rec = httptest.NewRecorder()
	routes["DELETE /api/v1/admin/rbac/roles/{roleId}"].ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"rbac.builtin_protected"`) {
		t.Fatalf("built-in role deletion must fail with 409: %d %s", rec.Code, rec.Body.String())
	}

	// 7. PATCH role metadata & GET /api/v1/me/permissions -> 200 OK
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/rbac/roles/r-1", strings.NewReader(`{"name":"dept_admin","color":"#2563eb"}`))
	req.SetPathValue("roleId", "r-1")
	rec = httptest.NewRecorder()
	routes["PATCH /api/v1/admin/rbac/roles/{roleId}"].ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dept_admin"`) {
		t.Fatalf("update role failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	routes["GET /api/v1/me/permissions"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/permissions", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isSuperAdmin":true`) {
		t.Fatalf("me/permissions failed: %d %s", rec.Code, rec.Body.String())
	}
}

type catalogRepo struct {
	fakeRepo
	queried     api.SearchQuery
	permissions []api.PermissionRecord
	roles       []api.RoleRecord
}

func (c *catalogRepo) ListPermissions(_ context.Context, q api.SearchQuery) ([]api.PermissionRecord, int64, error) {
	c.queried = q
	return c.permissions, int64(len(c.permissions)), nil
}
func (c *catalogRepo) ListRoles(_ context.Context, q api.SearchQuery) ([]api.RoleRecord, int64, error) {
	c.queried = q
	return c.roles, int64(len(c.roles)), nil
}

func TestCatalogDescriptionsUseRequestLocaleAndPreserveCustomText(t *testing.T) {
	const code = "admin.dlp.read"
	const custom = "Operator description"
	id := builtin.PermissionID(code)
	repo := &catalogRepo{
		permissions: []api.PermissionRecord{
			{PermissionID: id, Code: code, Description: "View data loss prevention status and policies"},
			{PermissionID: "custom", Code: code, Description: custom},
		},
		roles: []api.RoleRecord{
			{RoleID: builtin.SuperAdminID, Name: builtin.SuperAdminName, Description: "Legacy platform role"},
			{RoleID: "custom", Name: "on_call", Description: custom},
		},
	}
	h := New(repo, fakeGuard{}, stubResponder{}, nil, nil)
	routes := fakeRoutes{}
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, query, id, text string }{
		{"/api/v1/admin/rbac/permissions", "数据泄露", id, "查看数据泄露防护状态与策略"},
		{"/api/v1/admin/rbac/roles", "平台管理员", builtin.SuperAdminID, "拥有全部控制台管理权限的内置平台管理员角色。"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		q := req.URL.Query()
		q.Set("query", tc.query)
		req.URL.RawQuery = q.Encode()
		req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans"}))
		out := httptest.NewRecorder()
		routes["GET "+tc.path].ServeHTTP(out, req)
		var reply struct {
			Data []struct{ Description string }
		}
		if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &reply) != nil || len(reply.Data) != 2 || reply.Data[0].Description != tc.text || reply.Data[1].Description != custom {
			t.Fatalf("%s returned %s", tc.path, out.Body.String())
		}
		if !slices.Contains(repo.queried.MatchingIDs, tc.id) || slices.Contains(repo.queried.MatchingIDs, "custom") || repo.queried.Query != tc.query {
			t.Fatalf("localized query: %+v", repo.queried)
		}
	}
}
