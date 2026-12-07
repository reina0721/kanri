package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error { f[r.ID] = r.Handle; return nil }

type fakeGuard struct{ principal access.Principal }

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
func (f fakeRepo) DeleteRole(context.Context, string) error { return nil }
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

func TestRBACModernHTTPContractsAndI18n(t *testing.T) {
	routes := fakeRoutes{}
	h := New(fakeRepo{deletePermErr: api.ErrRBACAssigned}, fakeGuard{principal: access.Principal{AccountID: "admin-1", UID: 1}}, stubResponder{}, nil, nil)
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 9 {
		t.Fatalf("expected 9 modern RBAC routes, got %d", len(routes))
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
}
