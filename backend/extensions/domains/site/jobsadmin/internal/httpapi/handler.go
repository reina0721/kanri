// Package httpapi implements admin inspection and manual trigger routes for background jobs.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/jobsadmin/internal/locales"
)

const (
	PermJobsRead  = "admin.jobs.read"
	PermJobsWrite = "admin.jobs.write"
)

var auditScheduleTrigger = audit.Define("jobs.schedule.trigger")

type Guard interface {
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Inspector jobs.Inspector
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{
			ID:             "GET /api/v1/admin/jobs/schedules",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/jobs/schedules",
			OperationOwner: "jobsadmin",
			OperationName:  "GET /api/v1/admin/jobs/schedules",
			Permission:     PermJobsRead,
			Handle:         h.Guard.RequirePermission(PermJobsRead, h.listSchedules),
		},
		{
			ID:             "GET /api/v1/admin/jobs",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/jobs",
			OperationOwner: "jobsadmin",
			OperationName:  "GET /api/v1/admin/jobs",
			Permission:     PermJobsRead,
			Handle:         h.Guard.RequirePermission(PermJobsRead, h.listJobs),
		},
		{
			ID:             "POST /api/v1/admin/jobs/schedules/{scheduleId}/trigger",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/jobs/schedules/{scheduleId}/trigger",
			OperationOwner: "jobsadmin",
			OperationName:  "POST /api/v1/admin/jobs/schedules/{scheduleId}/trigger",
			Permission:     PermJobsWrite,
			Handle:         h.Guard.RequirePermission(PermJobsWrite, h.triggerSchedule),
		},
	} {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type scheduleDTO struct {
	ScheduleID string  `json:"scheduleId"`
	Queue      string  `json:"queue"`
	Kind       string  `json:"kind"`
	IntervalMs int64   `json:"intervalMs"`
	CronExpr   string  `json:"cronExpr,omitempty"`
	LastRunAt  *string `json:"lastRunAt,omitempty"`
	NextRunAt  string  `json:"nextRunAt"`
	LastJobID  string  `json:"lastJobId,omitempty"`
	UpdatedAt  string  `json:"updatedAt"`
}

type jobDTO struct {
	ID          string          `json:"id"`
	Queue       string          `json:"queue"`
	Kind        string          `json:"kind"`
	DedupeKey   string          `json:"dedupeKey,omitempty"`
	State       string          `json:"state"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"maxAttempts"`
	ProgressPct int             `json:"progressPct"`
	Stage       string          `json:"stage,omitempty"`
	LastError   string          `json:"lastError,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"`
	RunAt       string          `json:"runAt"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
	FinishedAt  *string         `json:"finishedAt,omitempty"`
}

func formatOptTime(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func (h Handlers) listSchedules(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := h.Inspector.ListSchedules(r.Context())
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "jobsadmin.unavailable", nil)
		return
	}
	out := make([]scheduleDTO, 0, len(items))
	for _, s := range items {
		out = append(out, scheduleDTO{
			ScheduleID: s.ScheduleID,
			Queue:      s.Queue,
			Kind:       s.Kind,
			IntervalMs: s.IntervalMs,
			CronExpr:   s.CronExpr,
			LastRunAt:  formatOptTime(s.LastRunAt),
			NextRunAt:  s.NextRunAt.UTC().Format(time.RFC3339),
			LastJobID:  s.LastJobID,
			UpdatedAt:  s.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) listJobs(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	pg, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "jobsadmin.invalid_input", nil, fieldErrs...)
		return
	}
	q := r.URL.Query()
	stateStr := strings.TrimSpace(q.Get("state"))
	if stateStr != "" {
		switch jobs.State(stateStr) {
		case jobs.StatePending, jobs.StateRunning, jobs.StateSucceeded, jobs.StateFailed, jobs.StateManual, jobs.StateCanceled:
		default:
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "jobsadmin.invalid_input", nil)
			return
		}
	}
	rows, total, err := h.Inspector.ListJobs(r.Context(), jobs.ListJobsFilter{
		Queue:    strings.TrimSpace(q.Get("queue")),
		Kind:     strings.TrimSpace(q.Get("kind")),
		State:    jobs.State(stateStr),
		Page:     pg.Page,
		PageSize: pg.PageSize,
	})
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "jobsadmin.unavailable", nil)
		return
	}
	out := make([]jobDTO, 0, len(rows))
	for _, j := range rows {
		out = append(out, jobDTO{
			ID:          j.ID,
			Queue:       j.Queue,
			Kind:        j.Kind,
			DedupeKey:   j.DedupeKey,
			State:       string(j.State),
			Attempts:    j.Attempts,
			MaxAttempts: j.MaxAttempts,
			ProgressPct: j.ProgressPct,
			Stage:       j.Stage,
			LastError:   j.LastError,
			Result:      j.Result,
			RunAt:       j.RunAt.UTC().Format(time.RFC3339),
			CreatedAt:   j.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:   j.UpdatedAt.UTC().Format(time.RFC3339),
			FinishedAt:  formatOptTime(j.FinishedAt),
		})
	}
	h.Responder.OK(w, r, out, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) triggerSchedule(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "jobsadmin.rate_limited", nil)
		return
	}
	defer release()

	scheduleID := strings.TrimSpace(r.PathValue("scheduleId"))
	if scheduleID == "" {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "jobsadmin.invalid_input", nil)
		return
	}
	jobID, err := h.Inspector.TriggerSchedule(r.Context(), scheduleID)
	event := audit.Event{
		Action:  auditScheduleTrigger,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("job", scheduleID),
		Outcome: audit.Succeeded,
	}
	if err != nil {
		if errors.Is(err, jobs.ErrScheduleNotFound) {
			event.Outcome = audit.Denied
			_ = audit.Emit(r.Context(), h.Audit, event)
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "jobsadmin.schedule_not_found", nil)
			return
		}
		event.Outcome = audit.WriteFailure(err)
		_ = audit.Emit(r.Context(), h.Audit, event)
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "jobsadmin.unavailable", nil)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, event)
	h.Responder.OK(w, r, map[string]any{
		"scheduleId": scheduleID,
		"jobId":      jobID,
		"queued":     true,
	})
}
