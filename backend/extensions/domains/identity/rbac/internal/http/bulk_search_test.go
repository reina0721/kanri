package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/locales"
	"go.yaml.in/yaml/v3"
)

type searchAndBulkRepo struct {
	fakeRepo
	lastRoleQuery api.SearchQuery
	lastPermQuery api.SearchQuery
	bulkRes       api.BulkUserRolesResult
	bulkErr       error
	lastBulkIn    api.BulkUserRolesInput
}

func (r *searchAndBulkRepo) ListRoles(_ context.Context, q api.SearchQuery) ([]api.RoleRecord, int64, error) {
	r.lastRoleQuery = q
	return []api.RoleRecord{{RoleID: "r1", Name: "editor", Description: "Editor role"}}, 1, nil
}
func (r *searchAndBulkRepo) ListPermissions(_ context.Context, q api.SearchQuery) ([]api.PermissionRecord, int64, error) {
	r.lastPermQuery = q
	return []api.PermissionRecord{{PermissionID: "p1", Code: "admin.users.read"}}, 1, nil
}
func (r *searchAndBulkRepo) BulkSetUserRoles(_ context.Context, in api.BulkUserRolesInput) (api.BulkUserRolesResult, error) {
	r.lastBulkIn = in
	return r.bulkRes, r.bulkErr
}

type captureAudit struct{ actions []string }

func (a *captureAudit) Record(_ context.Context, ev audit.Event) error {
	a.actions = append(a.actions, ev.Action.String())
	return nil
}

func TestRBACBulkRolesHTTPAndRemoteQSearchAndParity(t *testing.T) {
	if _, err := locales.Catalog().Validate(); err != nil {
		t.Fatalf("rbac locales invalid: %v", err)
	}

	repo := &searchAndBulkRepo{
		bulkRes: api.BulkUserRolesResult{
			SucceededUIDs: []int64{10},
			Failed:        []api.BulkUserRoleFailure{{UID: 1, Code: "rbac.cannot_demote_self", Message: "protected"}},
		},
	}
	aud := &captureAudit{}
	routes := fakeRoutes{}
	h := New(repo, fakeGuard{principal: access.Principal{AccountID: "acc-admin", UID: 1}}, stubResponder{}, aud, nil)
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}

	// Verify ?q= works on BOTH GET /api/v1/admin/rbac/roles and GET /api/v1/admin/rbac/permissions.
	w := httptest.NewRecorder()
	routes["GET /api/v1/admin/rbac/roles"].ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/rbac/roles?q=editor&page=2&pageSize=5", nil))
	if w.Code != http.StatusOK || repo.lastRoleQuery.Query != "editor" || repo.lastRoleQuery.Page != 2 || repo.lastRoleQuery.PageSize != 5 {
		t.Fatalf("roles ?q= search mismatch: status=%d query=%+v", w.Code, repo.lastRoleQuery)
	}

	w = httptest.NewRecorder()
	routes["GET /api/v1/admin/rbac/permissions"].ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/rbac/permissions?q=users.read&page=1&pageSize=10", nil))
	if w.Code != http.StatusOK || repo.lastPermQuery.Query != "users.read" || repo.lastPermQuery.Page != 1 || repo.lastPermQuery.PageSize != 10 {
		t.Fatalf("permissions ?q= search mismatch: status=%d query=%+v", w.Code, repo.lastPermQuery)
	}

	// Verify POST /api/v1/admin/rbac/users/bulk-roles forwards default mode="add", emits audit rbac.users.bulk_roles, and returns envelope.
	w = httptest.NewRecorder()
	routes["POST /api/v1/admin/rbac/users/bulk-roles"].ServeHTTP(w, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/rbac/users/bulk-roles",
		bytes.NewBufferString(`{"uids":[10,1],"roleIds":["r1"]}`),
	))
	if w.Code != http.StatusOK {
		t.Fatalf("bulk-roles failed: %d %s", w.Code, w.Body.String())
	}
	if repo.lastBulkIn.Mode != "add" || !slices.Equal(repo.lastBulkIn.UIDs, []int64{10, 1}) {
		t.Fatalf("unexpected bulk input: %+v", repo.lastBulkIn)
	}
	if !slices.Contains(aud.actions, "rbac.users.bulk_roles") {
		t.Fatalf("expected audit action rbac.users.bulk_roles, got %v", aud.actions)
	}
	var env transport.Envelope[BulkUserRolesData]
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(env.Data.SucceededUIDs, []int64{10}) || len(env.Data.Failed) != 1 || env.Data.Failed[0].Code != "rbac.cannot_demote_self" {
		t.Fatalf("unexpected bulk response: %+v", env.Data)
	}

	// Negative control: batch limit error -> 422 rbac.batch_limit_exceeded.
	repo.bulkErr = api.ErrBatchLimit
	w = httptest.NewRecorder()
	routes["POST /api/v1/admin/rbac/users/bulk-roles"].ServeHTTP(w, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/rbac/users/bulk-roles",
		bytes.NewBufferString(`{"uids":[10],"roleIds":["r1"],"mode":"add"}`),
	))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "rbac.batch_limit_exceeded") {
		t.Fatalf("expected 422 rbac.batch_limit_exceeded, got %d %s", w.Code, w.Body.String())
	}

	// Manifest <-> OpenAPI <-> Handler 1:1 route parity check.
	manifestRaw, err := os.ReadFile("../../extension.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					declared[id] = true
				}
			}
		}
	}
	openapiRaw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapiRaw, &doc); err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for p, methods := range doc.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" "+p] = true
		}
	}
	for id := range declared {
		if !documented[id] {
			t.Errorf("declared route %q missing from rbac/openapi.yaml", id)
		}
		if _, ok := routes[id]; !ok {
			t.Errorf("declared route %q missing from rbac handler", id)
		}
	}
	for id := range documented {
		if !declared[id] {
			t.Errorf("rbac/openapi.yaml route %q missing from rbac/extension.json", id)
		}
	}
}
