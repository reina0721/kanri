package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error { f[r.ID] = r.Handle; return nil }

type fakeGuard struct{}

func (fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{AccountID: "a1", UID: 1}) }
}

func (fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{AccountID: "a1", UID: 1}) }
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (stubResponder) Decode(http.ResponseWriter, *http.Request, any) bool { return true }

type fakeProbes struct{ items []ProbeResult }

func (f fakeProbes) Inspect(context.Context) []ProbeResult { return f.items }

func TestClusterHealthProbeBreakdown(t *testing.T) {
	routes := fakeRoutes{}
	h := Handlers{
		Guard:     fakeGuard{},
		Responder: stubResponder{},
		Probes: fakeProbes{items: []ProbeResult{
			{ID: "storage.write", Owner: "domains.probes.require-writer", OK: true, LatencyMs: 4},
			{ID: "search.ping", Owner: "domains.search", OK: false, LatencyMs: 12, Error: "timeout"},
		}},
	}
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	routes["GET /api/v1/admin/cluster/health"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/cluster/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ready":false`) || !strings.Contains(rec.Body.String(), `"storage.write"`) {
		t.Fatalf("unexpected cluster health response: %d %s", rec.Code, rec.Body.String())
	}
}

type mapPermCheck map[string]bool

func (m mapPermCheck) AllowedPermission(_ context.Context, _ access.Principal, perm string) (bool, error) {
	return m[perm], nil
}

type fakeSpaceSummary struct{}

func (fakeSpaceSummary) DashboardStorageSummary(context.Context) (SpaceStorageSummary, error) {
	return SpaceStorageSummary{TotalSpaces: 7, UniquePhysicalBytes: 1024}, nil
}

func TestDashboardSummaryPermissionsAndFailClosed(t *testing.T) {
	// 1. Fail-closed when PermCheck is nil (503, never fail-open).
	routes := fakeRoutes{}
	hNil := Handlers{Guard: fakeGuard{}, Responder: stubResponder{}, Spaces: fakeSpaceSummary{}}
	if err := hNil.Register(routes); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	routes["GET /api/v1/admin/dashboard/summary"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/summary", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when PermCheck is nil, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. admin.spaces.read must expose spacesCount but NEVER leak global storage telemetry (P1-1).
	routes = fakeRoutes{}
	hSpacesOnly := Handlers{
		Guard:     fakeGuard{},
		Responder: stubResponder{},
		PermCheck: mapPermCheck{"admin.spaces.read": true},
		Spaces:    fakeSpaceSummary{},
	}
	if err := hSpacesOnly.Register(routes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/dashboard/summary"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/summary", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"spacesCount":7`) || strings.Contains(rec.Body.String(), `"storage":`) {
		t.Fatalf("admin.spaces.read must not leak storage block: %s", rec.Body.String())
	}

	// 3. Restricted sub-admin holding admin.audit.read receives 200 with health and nil counters (P1-2).
	routes = fakeRoutes{}
	hAuditSubAdmin := Handlers{
		Guard:     fakeGuard{},
		Responder: stubResponder{},
		PermCheck: mapPermCheck{"admin.audit.read": true},
		Spaces:    fakeSpaceSummary{},
	}
	if err := hAuditSubAdmin.Register(routes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/dashboard/summary"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/summary", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"live":true`) || strings.Contains(rec.Body.String(), `"spacesCount":`) {
		t.Fatalf("audit sub-admin should get 200 with health only: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Non-admin holding zero console permissions receives 403.
	routes = fakeRoutes{}
	hNoAdmin := Handlers{
		Guard:     fakeGuard{},
		Responder: stubResponder{},
		PermCheck: mapPermCheck{},
	}
	if err := hNoAdmin.Register(routes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/dashboard/summary"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/summary", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d %s", rec.Code, rec.Body.String())
	}
}
