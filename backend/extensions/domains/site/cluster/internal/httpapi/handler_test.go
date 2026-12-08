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
