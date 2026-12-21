package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/presenter"
)

const (
	PermDiagnosticsRead     = "admin.diagnostics.read"
	PermDiagnosticsLogLevel = "admin.diagnostics.logs.level"
	PermDiagnosticsExec     = "admin.diagnostics.exec"
)

type Guard interface {
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Service   *presenter.Service
	Guard     Guard
	Responder transport.Responder
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, r := range []transport.Route{
		{
			ID:             "GET /api/v1/admin/diagnostics/logs",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/diagnostics/logs",
			OperationOwner: "diagnostics",
			OperationName:  "GET /api/v1/admin/diagnostics/logs",
			Permission:     PermDiagnosticsRead,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsRead, h.queryLogs),
		},
		{
			ID:             "GET /api/v1/admin/diagnostics/logs/stream",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/diagnostics/logs/stream",
			OperationOwner: "diagnostics",
			OperationName:  "GET /api/v1/admin/diagnostics/logs/stream",
			Permission:     PermDiagnosticsRead,
			Streaming:      true,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsRead, h.streamLogs),
		},
		{
			ID:             "GET /api/v1/admin/diagnostics/logs/level",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/diagnostics/logs/level",
			OperationOwner: "diagnostics",
			OperationName:  "GET /api/v1/admin/diagnostics/logs/level",
			Permission:     PermDiagnosticsRead,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsRead, h.getLogLevel),
		},
		{
			ID:             "PUT /api/v1/admin/diagnostics/logs/level",
			Method:         http.MethodPut,
			Path:           "/api/v1/admin/diagnostics/logs/level",
			OperationOwner: "diagnostics",
			OperationName:  "PUT /api/v1/admin/diagnostics/logs/level",
			Permission:     PermDiagnosticsLogLevel,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsLogLevel, h.setLogLevel),
		},
		{
			ID:             "GET /api/v1/admin/diagnostics/commands",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/diagnostics/commands",
			OperationOwner: "diagnostics",
			OperationName:  "GET /api/v1/admin/diagnostics/commands",
			Permission:     PermDiagnosticsRead,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsRead, h.listCommands),
		},
		{
			ID:             "POST /api/v1/admin/diagnostics/commands/exec",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/diagnostics/commands/exec",
			OperationOwner: "diagnostics",
			OperationName:  "POST /api/v1/admin/diagnostics/commands/exec",
			Permission:     PermDiagnosticsExec,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsExec, h.execCommand),
		},
		{
			ID:             "POST /api/v1/admin/diagnostics/bundle",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/diagnostics/bundle",
			OperationOwner: "diagnostics",
			OperationName:  "POST /api/v1/admin/diagnostics/bundle",
			Permission:     PermDiagnosticsRead,
			Handle:         h.Guard.RequirePermission(PermDiagnosticsRead, h.generateBundle),
		},
	} {
		if err := routes.AddRoute(r); err != nil {
			return err
		}
	}
	return nil
}

func parseFilter(r *http.Request) telemetry.LogQueryFilter {
	q := r.URL.Query()
	var sinceSeq uint64
	if raw := strings.TrimSpace(q.Get("sinceSeq")); raw != "" {
		if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
			sinceSeq = n
		}
	}
	limit := 200
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	return telemetry.LogQueryFilter{
		MinLevel:      strings.TrimSpace(q.Get("level")),
		Query:         strings.TrimSpace(q.Get("q")),
		Category:      strings.TrimSpace(q.Get("category")),
		Operation:     strings.TrimSpace(q.Get("operation")),
		CorrelationID: strings.TrimSpace(q.Get("correlationId")),
		TraceID:       strings.TrimSpace(q.Get("traceId")),
		SinceSeq:      sinceSeq,
		Limit:         limit,
	}
}

func (h Handlers) queryLogs(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	entries, latest, stats, err := h.Service.QueryLogs(r.Context(), parseFilter(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"items":     entries,
		"latestSeq": latest,
		"stats":     stats,
	})
}

func (h Handlers) streamLogs(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		h.writeError(w, r, errors.New("streaming unsupported"))
		return
	}
	filter := parseFilter(r)
	ch, release, err := h.Service.SubscribeLogs(r.Context(), filter)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	defer release()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// Emit initial recent backlog so the live console immediately displays context.
	if backlog, _, _, qErr := h.Service.QueryLogs(r.Context(), telemetry.LogQueryFilter{
		MinLevel:      filter.MinLevel,
		Query:         filter.Query,
		Category:      filter.Category,
		Operation:     filter.Operation,
		CorrelationID: filter.CorrelationID,
		TraceID:       filter.TraceID,
		SinceSeq:      filter.SinceSeq,
		Limit:         min(filter.Limit, 200),
	}); qErr == nil {
		for _, entry := range backlog {
			if raw, mErr := json.Marshal(entry); mErr == nil {
				_, _ = fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", entry.Seq, raw)
			}
		}
		flusher.Flush()
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case entry, open := <-ch:
			if !open {
				return
			}
			if raw, mErr := json.Marshal(entry); mErr == nil {
				_, _ = fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", entry.Seq, raw)
				flusher.Flush()
			}
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

func (h Handlers) getLogLevel(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	stats, err := h.Service.GetLogStats(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, stats)
}

func (h Handlers) setLogLevel(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	var body struct {
		Level      string `json:"level"`
		TTLSeconds int    `json:"ttlSeconds"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	stats, err := h.Service.SetLogLevel(r.Context(), principal, body.Level, body.TTLSeconds)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, stats)
}

func (h Handlers) listCommands(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	policy := h.Service.Policy(r.Context())
	h.Responder.OK(w, r, map[string]any{
		"enabled":               policy.Enabled && policy.CommandConsoleEnabled,
		"allowMutatingCommands": policy.AllowMutatingCommands,
		"commands":              h.Service.ListCommands(),
	})
}

func (h Handlers) execCommand(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	var body struct {
		Command string `json:"command"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	elevated := strings.HasPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	res, err := h.Service.ExecCommand(r.Context(), principal, body.Command, elevated)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, res)
}

func (h Handlers) generateBundle(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	var req presenter.BundleRequest
	if r.ContentLength > 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.GenerateBundle(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, res)
}

func (h Handlers) writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "diagnostics.internal"
	switch {
	case errors.Is(err, presenter.ErrDisabled):
		status = http.StatusForbidden
		code = "diagnostics.disabled"
	case errors.Is(err, presenter.ErrStreamDisabled):
		status = http.StatusForbidden
		code = "diagnostics.stream_disabled"
	case errors.Is(err, presenter.ErrTooManyStreams):
		status = http.StatusTooManyRequests
		code = "diagnostics.too_many_streams"
	case errors.Is(err, presenter.ErrConsoleDisabled):
		status = http.StatusForbidden
		code = "diagnostics.console_disabled"
	case errors.Is(err, presenter.ErrMutatingDisabled):
		status = http.StatusForbidden
		code = "diagnostics.mutating_disabled"
	case errors.Is(err, presenter.ErrSudoRequired):
		status = http.StatusForbidden
		code = "diagnostics.sudo_required"
	case errors.Is(err, presenter.ErrUnknownCommand):
		status = http.StatusUnprocessableEntity
		code = "diagnostics.unknown_command"
	case errors.Is(err, presenter.ErrInvalidArgument):
		status = http.StatusUnprocessableEntity
		code = "diagnostics.invalid_input"
	case errors.Is(err, presenter.ErrLogInspectorMissing):
		status = http.StatusServiceUnavailable
		code = "diagnostics.unavailable"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}
