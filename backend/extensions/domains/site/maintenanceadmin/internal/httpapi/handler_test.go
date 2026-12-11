package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type fakeRoutes map[string]transport.Route

func (f fakeRoutes) AddRoute(r transport.Route) error { f[r.ID] = r; return nil }

type recordingGuard struct {
	principal   access.Principal
	bearerCalls int
	permCalls   int
}

func (g *recordingGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.permCalls++
		next(w, r, g.principal)
	}
}

func (g *recordingGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.bearerCalls++
		next(w, r, g.principal)
	}
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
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
func (stubResponder) Decode(_ http.ResponseWriter, r *http.Request, dst any) bool {
	return json.NewDecoder(r.Body).Decode(dst) == nil
}

type fakeService struct {
	runErr error
}

func (fakeService) ListTargets(context.Context) (maintenance.TargetsCatalog, error) {
	return maintenance.TargetsCatalog{
		Inspections: []maintenance.TargetDescriptor{{ID: "accounts", Version: 1}},
		Repairs:     []maintenance.TargetDescriptor{{ID: "accounts.uid", Version: 1}},
		Retentions:  []maintenance.TargetDescriptor{{ID: "accounts", Version: 1}},
		Checkpoints: []maintenance.CheckpointSummary{},
	}, nil
}
func (f fakeService) Run(_ context.Context, opts maintenance.RunOptions) (maintenance.ReportRecord, error) {
	if f.runErr != nil {
		return maintenance.ReportRecord{}, f.runErr
	}
	return maintenance.ReportRecord{
		ReportID:  "rep-1",
		Mode:      opts.Mode,
		Source:    opts.Source,
		CreatedAt: time.Now().UTC(),
	}, nil
}
func (fakeService) ListReports(context.Context, maintenance.ReportListFilter) ([]maintenance.ReportRecord, int64, error) {
	return []maintenance.ReportRecord{{ReportID: "rep-1", Mode: "inspect", Source: "cli", CreatedAt: time.Now().UTC()}}, 1, nil
}
func (fakeService) GetReport(_ context.Context, id string) (maintenance.ReportRecord, error) {
	if id == "missing" {
		return maintenance.ReportRecord{}, maintenance.ErrReportNotFound
	}
	return maintenance.ReportRecord{ReportID: id, Mode: "inspect", Source: "console", CreatedAt: time.Now().UTC()}, nil
}
func (fakeService) PruneReports(context.Context, int, int) error { return nil }

func TestMaintenanceAdminAuthBoundariesAndErrorMapping(t *testing.T) {
	guard := &recordingGuard{principal: access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000001", UID: 1}}
	routes := fakeRoutes{}
	h := Handlers{Service: fakeService{}, Guard: guard, Responder: stubResponder{}}
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 11 {
		t.Fatalf("expected 11 maintenance routes, got %d", len(routes))
	}

	// Read-only inspect uses standard RBAC guard (not Bearer-only)
	rec := httptest.NewRecorder()
	routes["POST /api/v1/admin/maintenance/inspect"].Handle.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/maintenance/inspect", nil))
	if rec.Code != http.StatusOK || guard.permCalls != 1 || guard.bearerCalls != 0 {
		t.Fatalf("inspect auth boundary mismatch: code=%d perm=%d bearer=%d", rec.Code, guard.permCalls, guard.bearerCalls)
	}

	// Mutating apply MUST enforce RequireBearerOnly (Sudo Mode)
	rec = httptest.NewRecorder()
	routes["POST /api/v1/admin/maintenance/apply"].Handle.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/maintenance/apply", strings.NewReader(`{"repair":"accounts.uid"}`)))
	if rec.Code != http.StatusOK || guard.bearerCalls != 1 {
		t.Fatalf("apply must enforce bearer-only guard: code=%d bearer=%d", rec.Code, guard.bearerCalls)
	}

	// Busy lease returns 409 maintenanceadmin.lease_busy
	busyRoutes := fakeRoutes{}
	if err := (Handlers{Service: fakeService{runErr: maintenance.ErrBusy}, Guard: guard, Responder: stubResponder{}}).Register(busyRoutes); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	busyRoutes["POST /api/v1/admin/maintenance/apply"].Handle.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/maintenance/apply", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "maintenanceadmin.lease_busy") {
		t.Fatalf("expected 409 lease_busy, got %d %s", rec.Code, rec.Body.String())
	}
}
