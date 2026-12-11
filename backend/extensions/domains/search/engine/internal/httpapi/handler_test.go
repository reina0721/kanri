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
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/api"
)

type stubRoutes struct {
	routes map[string]transport.Route
}

func (r *stubRoutes) AddRoute(rt transport.Route) error {
	if r.routes == nil {
		r.routes = map[string]transport.Route{}
	}
	r.routes[rt.ID] = rt
	return nil
}

type stubGuard struct {
	principal access.Principal
}

func (g stubGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.principal)
	}
}

type stubPermCheck struct {
	allowed map[string]bool
}

func (p stubPermCheck) AllowedPermission(_ context.Context, _ access.Principal, perm string) (bool, error) {
	return p.allowed[perm], nil
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]any{"data": data}); err != nil {
		panic(err)
	}
}

func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]any{"data": data}); err != nil {
		panic(err)
	}
}

func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	if err := json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code}}); err != nil {
		panic(err)
	}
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

type stubService struct {
	statusRes api.EngineStatus
	statusErr error
	probeIn   api.ProbeInput
	probeRes  api.ProbeResult
	probeErr  error
}

func (s *stubService) Search(context.Context, string, []string, string, string, bool, int, int) (api.FulltextSearchResult, error) {
	return api.FulltextSearchResult{}, nil
}
func (s *stubService) SearchFiltered(context.Context, string, []string, string, api.SearchFilters, string, bool, int, int) (api.FulltextSearchResult, error) {
	return api.FulltextSearchResult{}, nil
}
func (s *stubService) Status(context.Context) (api.EngineStatus, error) {
	return s.statusRes, s.statusErr
}
func (s *stubService) Probe(_ context.Context, in api.ProbeInput) (api.ProbeResult, error) {
	s.probeIn = in
	return s.probeRes, s.probeErr
}
func (s *stubService) TriggerReindex(context.Context, string) (string, int64, error) {
	return "job-1", 0, nil
}
func (s *stubService) IndexNode(context.Context, string, string) error         { return nil }
func (s *stubService) DeleteNode(context.Context, string, string) error        { return nil }
func (s *stubService) DeleteSpace(context.Context, string) error               { return nil }
func (s *stubService) ReindexSync(context.Context, string) (int64, error)      { return 0, nil }
func (s *stubService) EnqueueIndexNode(context.Context, string, string) error  { return nil }
func (s *stubService) EnqueueDeleteNode(context.Context, string, string) error { return nil }

func TestRegisterDeclaresStaticPermissionsAndRoutes(t *testing.T) {
	routes := &stubRoutes{}
	h := Handlers{
		Service:   &stubService{},
		Guard:     stubGuard{},
		Responder: stubResponder{},
		PermCheck: stubPermCheck{},
	}
	if err := h.Register(routes); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	want := map[string]string{
		"GET /api/v1/admin/search/status":   "admin.search.read",
		"POST /api/v1/admin/search/probe":   "admin.search.write",
		"POST /api/v1/admin/search/reindex": "admin.search.write",
	}
	if len(routes.routes) != len(want) {
		t.Fatalf("expected %d routes, got %d", len(want), len(routes.routes))
	}
	for id, perm := range want {
		rt, ok := routes.routes[id]
		if !ok {
			t.Fatalf("missing route %q", id)
		}
		if rt.Permission != perm {
			t.Fatalf("route %q Permission = %q, want %q", id, rt.Permission, perm)
		}
	}
}

func TestStatusAndProbeHTTPHandlers(t *testing.T) {
	svc := &stubService{
		statusRes: api.EngineStatus{
			Enabled:       true,
			Driver:        "meilisearch",
			Ready:         false,
			IndexExists:   false,
			DocCount:      0,
			ServerVersion: "1.12.0",
			LatencyMs:     19,
			HealthMessage: "meilisearch authentication failed (status 401)",
			Status:        "idle",
		},
		probeRes: api.ProbeResult{
			Driver:        "meilisearch",
			Healthy:       true,
			IndexExists:   false,
			DocCount:      0,
			ServerVersion: "1.12.0",
			LatencyMs:     12,
			Diagnostic:    "connected (index not yet created)",
		},
	}
	routes := &stubRoutes{}
	h := Handlers{
		Service:   svc,
		Guard:     stubGuard{principal: access.Principal{AccountID: "acct-admin", AuthMethod: access.AuthBearer}},
		Responder: stubResponder{},
		PermCheck: stubPermCheck{allowed: map[string]bool{"admin.search.read": true, "admin.search.write": true}},
	}
	if err := h.Register(routes); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// 1. GET /api/v1/admin/search/status includes rich diagnostics.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/search/status", nil)
	routes.routes["GET /api/v1/admin/search/status"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want 200", rec.Code)
	}
	var stBody struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stBody); err != nil {
		t.Fatalf("unmarshal status response: %v", err)
	}
	if stBody.Data["serverVersion"] != "1.12.0" || stBody.Data["indexExists"] != false || stBody.Data["latencyMs"] != float64(19) || stBody.Data["healthMessage"] != "meilisearch authentication failed (status 401)" {
		t.Fatalf("unexpected status payload: %+v", stBody.Data)
	}

	// 2. POST /api/v1/admin/search/probe accepts comma-separated allowedInternalCidrs string.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/probe", strings.NewReader(`{"driver":"meilisearch","endpoint":"http://127.0.0.1:7700","allowedInternalCidrs":"127.0.0.1/32, 10.0.0.0/8"}`))
	routes.routes["POST /api/v1/admin/search/probe"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe status code = %d, want 200", rec.Code)
	}
	if svc.probeIn.Driver != "meilisearch" || len(svc.probeIn.AllowedInternalCIDRs) != 2 || svc.probeIn.AllowedInternalCIDRs[1] != "10.0.0.0/8" {
		t.Fatalf("unexpected decoded probe input: %+v", svc.probeIn)
	}

	// 3. POST /api/v1/admin/search/probe also accepts array allowedInternalCidrs and returns structured result.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/probe", strings.NewReader(`{"driver":"opensearch","allowedInternalCidrs":["172.16.0.0/12"]}`))
	routes.routes["POST /api/v1/admin/search/probe"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe array status code = %d, want 200", rec.Code)
	}
	if len(svc.probeIn.AllowedInternalCIDRs) != 1 || svc.probeIn.AllowedInternalCIDRs[0] != "172.16.0.0/12" {
		t.Fatalf("unexpected array CIDRs decoded: %+v", svc.probeIn.AllowedInternalCIDRs)
	}
	var prBody struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prBody); err != nil {
		t.Fatalf("unmarshal probe response: %v", err)
	}
	if prBody.Data["healthy"] != true || prBody.Data["serverVersion"] != "1.12.0" || prBody.Data["latencyMs"] != float64(12) {
		t.Fatalf("unexpected probe response payload: %+v", prBody.Data)
	}

	// 4. Negative control: missing admin.search.write receives 403.
	deniedRoutes := &stubRoutes{}
	deniedH := Handlers{
		Service:   svc,
		Guard:     stubGuard{principal: access.Principal{AccountID: "acct-user", AuthMethod: access.AuthCookie}},
		Responder: stubResponder{},
		PermCheck: stubPermCheck{allowed: map[string]bool{"admin.search.read": true}},
	}
	if err := deniedH.Register(deniedRoutes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/probe", strings.NewReader(`{}`))
	deniedRoutes.routes["POST /api/v1/admin/search/probe"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without admin.search.write, got %d", rec.Code)
	}

	// 5. Negative control: PAT principal receives 403 even if permCheck allows.
	patRoutes := &stubRoutes{}
	patH := Handlers{
		Service:   svc,
		Guard:     stubGuard{principal: access.Principal{AccountID: "acct-admin", AuthMethod: access.AuthPAT}},
		Responder: stubResponder{},
		PermCheck: stubPermCheck{allowed: map[string]bool{"admin.search.write": true}},
	}
	if err := patH.Register(patRoutes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/probe", strings.NewReader(`{}`))
	patRoutes.routes["POST /api/v1/admin/search/probe"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for PAT principal on probe, got %d", rec.Code)
	}

	// 6. Negative control: Service.Probe returning ErrUnavailable maps to 503.
	svc.probeErr = api.ErrUnavailable
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/probe", nil)
	routes.routes["POST /api/v1/admin/search/probe"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when prober unavailable, got %d", rec.Code)
	}
}
