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
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error { f[r.ID] = r.Handle; return nil }

type fakeGuard struct{ p access.Principal }

func (g fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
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

type fakeInspector struct{}

func (fakeInspector) ListSchedules(context.Context) ([]jobs.ScheduleRecord, error) {
	return []jobs.ScheduleRecord{{
		ScheduleID: "blobs.gc-schedule",
		Queue:      jobs.QueueHeavy,
		Kind:       "blobs.gc-sweep",
		IntervalMs: 21600000,
		NextRunAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}}, nil
}
func (fakeInspector) ListJobs(context.Context, jobs.ListJobsFilter) ([]jobs.Record, int64, error) {
	return []jobs.Record{{
		ID:        "job-1",
		Queue:     jobs.QueueHeavy,
		Kind:      "blobs.gc-sweep",
		State:     jobs.StateSucceeded,
		Result:    json.RawMessage(`{"deleted":3,"reclaimedBytes":4096}`),
		RunAt:     time.Now().UTC(),
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}}, 1, nil
}
func (fakeInspector) TriggerSchedule(_ context.Context, scheduleID string) (string, error) {
	if scheduleID == "missing" {
		return "", jobs.ErrScheduleNotFound
	}
	return "job-triggered-1", nil
}

func TestJobsAdminEndpoints(t *testing.T) {
	routes := fakeRoutes{}
	h := Handlers{
		Inspector: fakeInspector{},
		Guard:     fakeGuard{p: access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000001", UID: 1}},
		Responder: stubResponder{},
	}
	if err := h.Register(routes); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 3 {
		t.Fatalf("expected 3 jobsadmin routes, got %d", len(routes))
	}

	rec := httptest.NewRecorder()
	routes["GET /api/v1/admin/jobs/schedules"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs/schedules", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "blobs.gc-schedule") {
		t.Fatalf("schedules failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/jobs"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs?queue=heavy", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reclaimedBytes":4096`) {
		t.Fatalf("list jobs failed: %d %s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/jobs/schedules/missing/trigger", nil)
	req.SetPathValue("scheduleId", "missing")
	rec = httptest.NewRecorder()
	routes["POST /api/v1/admin/jobs/schedules/{scheduleId}/trigger"].ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "jobsadmin.schedule_not_found") {
		t.Fatalf("missing schedule failed: %d %s", rec.Code, rec.Body.String())
	}
}
