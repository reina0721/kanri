// Package httpapi implements the Bearer-only HTTP transport handlers for domains.auditquery.
package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/query"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/siem"
)

const (
	PermAuditRead = "admin.audit.read"

	exportDigestPrefixLen = 16
)

var auditExportAction = audit.Define("auditquery.logs.export")

// Guard structurally matches the high-sensitivity Bearer-only facet of sessionguard.decisions@1.
type Guard interface {
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// Handlers binds all HTTP routes owned by domains.auditquery.
type Handlers struct {
	Reader     audit.Reader
	SIEM       *siem.Forwarder
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	RuntimeCfg runtimecfg.Reader
	Admission  admission.Policy
	Clock      clock.Source
}

type auditFactDTO struct {
	ID            string `json:"id"`
	CorrelationID string `json:"correlationId"`
	Action        string `json:"action"`
	Actor         string `json:"actor"`
	Object        string `json:"object"`
	Outcome       string `json:"outcome"`
	OccurredAt    string `json:"occurredAt"`
	ChainStream   string `json:"chainStream,omitempty"`
	ChainSeq      int64  `json:"chainSeq,omitempty"`
	PrevHash      string `json:"prevHash,omitempty"`
	EntryHash     string `json:"entryHash,omitempty"`
	HashVersion   int    `json:"hashVersion,omitempty"`
	Category      string `json:"category,omitempty"`
	ActorDisplay  string `json:"actorDisplay,omitempty"`
	ObjectDisplay string `json:"objectDisplay,omitempty"`
	ClientIP      string `json:"clientIp,omitempty"`
	UserAgent     string `json:"userAgent,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	Summary       string `json:"summary,omitempty"`
	Details       string `json:"details,omitempty"`
}

type auditLogsPagePayload struct {
	Items []auditFactDTO `json:"items"`
}

// flexibleTimestamp accepts RFC3339 strings, stringified Unix milliseconds, or JSON integer Unix milliseconds.
type flexibleTimestamp string

func (f *flexibleTimestamp) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexibleTimestamp(strings.TrimSpace(s))
		return nil
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return err
	}
	*f = flexibleTimestamp(strconv.FormatInt(n, 10))
	return nil
}

type exportRequest struct {
	Format        string            `json:"format"`
	Action        string            `json:"action"`
	ActionPrefix  string            `json:"actionPrefix"`
	Category      string            `json:"category"`
	Actor         string            `json:"actor"`
	Object        string            `json:"object"`
	Outcome       string            `json:"outcome"`
	ClientIP      string            `json:"clientIp"`
	CorrelationID string            `json:"correlationId"`
	SessionID     string            `json:"sessionId"`
	From          flexibleTimestamp `json:"from"`
	To            flexibleTimestamp `json:"to"`
	MaxRecords    int               `json:"maxRecords"`
	Reason        string            `json:"reason"`
}

// Register contributes all Bearer-only HTTP routes owned by domains.auditquery.
func (h Handlers) Register(routes transport.Routes) error {
	defs := []transport.Route{
		{
			ID:             "GET /api/v1/admin/audit-logs",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/audit-logs",
			OperationOwner: "auditquery",
			OperationName:  "GET /api/v1/admin/audit-logs",
			Permission:     PermAuditRead,
			Handle:         h.Guard.RequireBearerOnly(PermAuditRead, h.listLogs),
		},
		{
			ID:             "POST /api/v1/admin/audit-logs/export",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/audit-logs/export",
			OperationOwner: "auditquery",
			OperationName:  "POST /api/v1/admin/audit-logs/export",
			Permission:     PermAuditRead,
			Handle:         h.Guard.RequireBearerOnly(PermAuditRead, h.exportLogs),
		},
		{
			ID:             "POST /api/v1/admin/audit-logs/verify",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/audit-logs/verify",
			OperationOwner: "auditquery",
			OperationName:  "POST /api/v1/admin/audit-logs/verify",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.verifyChain),
		},
		{
			ID:             "GET /api/v1/admin/audit-siem/sinks",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/audit-siem/sinks",
			OperationOwner: "auditquery",
			OperationName:  "GET /api/v1/admin/audit-siem/sinks",
			Permission:     PermAuditRead,
			Handle:         h.Guard.RequireBearerOnly(PermAuditRead, h.listSIEMSinks),
		},
		{
			ID:             "POST /api/v1/admin/audit-siem/sinks",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/audit-siem/sinks",
			OperationOwner: "auditquery",
			OperationName:  "POST /api/v1/admin/audit-siem/sinks",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.createSIEMSink),
		},
		{
			ID:             "PATCH /api/v1/admin/audit-siem/sinks/{sinkId}",
			Method:         http.MethodPatch,
			Path:           "/api/v1/admin/audit-siem/sinks/{sinkId}",
			OperationOwner: "auditquery",
			OperationName:  "PATCH /api/v1/admin/audit-siem/sinks/{sinkId}",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.updateSIEMSink),
		},
		{
			ID:             "DELETE /api/v1/admin/audit-siem/sinks/{sinkId}",
			Method:         http.MethodDelete,
			Path:           "/api/v1/admin/audit-siem/sinks/{sinkId}",
			OperationOwner: "auditquery",
			OperationName:  "DELETE /api/v1/admin/audit-siem/sinks/{sinkId}",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.deleteSIEMSink),
		},
		{
			ID:             "POST /api/v1/admin/audit-siem/sinks/{sinkId}/test",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/audit-siem/sinks/{sinkId}/test",
			OperationOwner: "auditquery",
			OperationName:  "POST /api/v1/admin/audit-siem/sinks/{sinkId}/test",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.testSIEMSink),
		},
		{
			ID:             "GET /api/v1/admin/audit-siem/dlq",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/audit-siem/dlq",
			OperationOwner: "auditquery",
			OperationName:  "GET /api/v1/admin/audit-siem/dlq",
			Permission:     PermAuditRead,
			Handle:         h.Guard.RequireBearerOnly(PermAuditRead, h.listSIEMDLQ),
		},
		{
			ID:             "POST /api/v1/admin/audit-siem/dlq/{dlqId}/retry",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/audit-siem/dlq/{dlqId}/retry",
			OperationOwner: "auditquery",
			OperationName:  "POST /api/v1/admin/audit-siem/dlq/{dlqId}/retry",
			Permission:     PermAuditWrite,
			Handle:         h.Guard.RequireBearerOnly(PermAuditWrite, h.retrySIEMDLQ),
		},
	}

	for _, rt := range defs {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any, details ...transport.FieldError) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params, details...)
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, principal access.Principal) (func(), bool) {
	release, allowed, retryAfter := admission.BeginWithRetry(r.Context(), h.Admission, admission.Guarded, admission.VerifiedUUID(principal.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retryAfter, "auditquery.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) listLogs(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()

	if h.Reader == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}

	cfg := policy.Load(r.Context(), h.RuntimeCfg)
	now := clock.Now(h.Clock).UTC()
	q := r.URL.Query()

	page, pageSize, err := query.ParsePagination(q.Get("page"), q.Get("pageSize"), cfg)
	if err != nil {
		h.writeDomainErr(w, r, cfg, err)
		return
	}

	filter, err := query.NormalizeFilter(query.FilterInput{
		Action:        q.Get("action"),
		ActionPrefix:  q.Get("actionPrefix"),
		Category:      q.Get("category"),
		Actor:         q.Get("actor"),
		Object:        q.Get("object"),
		Outcome:       q.Get("outcome"),
		ClientIP:      q.Get("clientIp"),
		CorrelationID: q.Get("correlationId"),
		SessionID:     q.Get("sessionId"),
		FromRaw:       q.Get("from"),
		ToRaw:         q.Get("to"),
	}, cfg, now)
	if err != nil {
		h.writeDomainErr(w, r, cfg, err)
		return
	}
	filter.Page = page
	filter.PageSize = pageSize

	res, err := h.Reader.Query(r.Context(), filter)
	if err != nil {
		if errors.Is(err, audit.ErrDisabled) {
			h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
			return
		}
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.query_failed", nil)
		return
	}

	items := make([]auditFactDTO, 0, len(res.Items))
	for _, f := range res.Items {
		items = append(items, toFactDTO(f))
	}
	hasMore := int64(page*pageSize) < res.Total
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, auditLogsPagePayload{Items: items}, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     page,
			PageSize: pageSize,
			Total:    res.Total,
			HasMore:  hasMore,
		},
	})
}

func (h Handlers) exportLogs(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()

	var req exportRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}

	if h.Reader == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}

	cfg := policy.Load(r.Context(), h.RuntimeCfg)
	now := clock.Now(h.Clock).UTC()

	out, err := query.CollectExport(r.Context(), h.Reader, query.ExportInput{
		Filter: query.FilterInput{
			Action:        req.Action,
			ActionPrefix:  req.ActionPrefix,
			Category:      req.Category,
			Actor:         req.Actor,
			Object:        req.Object,
			Outcome:       req.Outcome,
			ClientIP:      req.ClientIP,
			CorrelationID: req.CorrelationID,
			SessionID:     req.SessionID,
			FromRaw:       string(req.From),
			ToRaw:         string(req.To),
		},
		Format:     req.Format,
		MaxRecords: req.MaxRecords,
		Reason:     req.Reason,
	}, cfg, now, func(f audit.Fact) ([]byte, error) {
		return json.Marshal(toFactDTO(f))
	})
	if err != nil {
		h.writeDomainErr(w, r, cfg, err)
		return
	}

	digestPrefix := out.SHA256Hex
	if len(digestPrefix) > exportDigestPrefixLen {
		digestPrefix = digestPrefix[:exportDigestPrefixLen]
	}
	// Self-audit emission is owned by the recorder; export payload is already assembled and verified.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditExportAction,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("export", digestPrefix),
		Outcome: audit.Succeeded,
	})

	filename := fmt.Sprintf("audit-export-%s.%s", now.Format("20060102T150405Z"), out.Extension)
	w.Header().Set("Content-Type", out.ContentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Export-SHA256", out.SHA256Hex)
	w.Header().Set("X-Export-Count", strconv.Itoa(out.Count))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	transport.ReportResult(r.Context(), transport.Succeeded)
	w.WriteHeader(http.StatusOK)
	// Response status and compliance headers are committed; client disconnect write error cannot change status.
	_, _ = w.Write(out.Payload)
}

func (h Handlers) writeDomainErr(w http.ResponseWriter, r *http.Request, cfg policy.Config, err error) {
	switch {
	case errors.Is(err, query.ErrStoreUnavailable):
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
	case errors.Is(err, query.ErrInvalidActor):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_actor", nil)
	case errors.Is(err, query.ErrInvalidOutcome):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_outcome", nil)
	case errors.Is(err, query.ErrInvalidTimeRange):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_time_range", nil)
	case errors.Is(err, query.ErrWindowTooLarge):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.window_too_large", map[string]any{"maxDays": cfg.MaxWindowDays})
	case errors.Is(err, query.ErrInvalidPagination):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_pagination", nil)
	case errors.Is(err, query.ErrUnsupportedFormat):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.unsupported_format", nil)
	case errors.Is(err, query.ErrInvalidFilter):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_filter", nil)
	default:
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.query_failed", nil)
	}
}

func toFactDTO(f audit.Fact) auditFactDTO {
	occurred := ""
	if !f.OccurredAt.IsZero() {
		occurred = f.OccurredAt.UTC().Format(time.RFC3339Nano)
	}
	return auditFactDTO{
		ID:            f.ID,
		CorrelationID: f.CorrelationID,
		Action:        f.Action,
		Actor:         f.Actor,
		Object:        f.Object,
		Outcome:       f.Outcome,
		OccurredAt:    occurred,
		ChainStream:   f.ChainStream,
		ChainSeq:      f.ChainSeq,
		PrevHash:      f.PrevHash,
		EntryHash:     f.EntryHash,
		HashVersion:   f.HashVersion,
		Category:      f.Category,
		ActorDisplay:  f.ActorDisplay,
		ObjectDisplay: f.ObjectDisplay,
		ClientIP:      f.ClientIP,
		UserAgent:     f.UserAgent,
		SessionID:     f.SessionID,
		Summary:       f.Summary,
		Details:       f.Details,
	}
}
