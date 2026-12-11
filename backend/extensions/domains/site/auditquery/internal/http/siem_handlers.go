package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/query"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/siem"
)

const PermAuditWrite = "admin.audit.write"

var (
	auditChainVerify = audit.Define("auditquery.chain.verify")
	auditSIEMCreate  = audit.Define("auditquery.siem.create")
	auditSIEMUpdate  = audit.Define("auditquery.siem.update")
	auditSIEMDelete  = audit.Define("auditquery.siem.delete")
	auditSIEMTest    = audit.Define("auditquery.siem.test")
	auditSIEMRetry   = audit.Define("auditquery.siem.dlq_retry")
)

func fmtOptMillis(ms int64) *string {
	if ms <= 0 {
		return nil
	}
	s := time.UnixMilli(ms).UTC().Format(time.RFC3339)
	return &s
}

func toSinkDTO(s siem.Sink) map[string]any {
	return map[string]any{
		"sinkId":          s.SinkID,
		"name":            s.Name,
		"kind":            s.Kind,
		"enabled":         s.Enabled,
		"endpoint":        s.Endpoint,
		"protocol":        s.Protocol,
		"tlsSkipVerify":   s.TLSSkipVerify,
		"authHeaderName":  s.AuthHeaderName,
		"hasSecret":       s.HasSecret,
		"bucketPrefix":    s.BucketPrefix,
		"actionPrefixes":  s.ActionPrefixes,
		"lastSeq":         s.LastSeq,
		"deliveredTotal":  s.DeliveredTotal,
		"failedTotal":     s.FailedTotal,
		"lastDeliveredAt": fmtOptMillis(s.LastDeliveredAt),
		"lastError":       s.LastError,
		"createdBy":       s.CreatedBy,
		"createdAt":       time.UnixMilli(s.CreatedAt).UTC().Format(time.RFC3339),
		"updatedAt":       time.UnixMilli(s.UpdatedAt).UTC().Format(time.RFC3339),
	}
}

func toDLQDTO(d siem.DLQEntry) map[string]any {
	return map[string]any{
		"dlqId":      d.DLQID,
		"sinkId":     d.SinkID,
		"fromSeq":    d.FromSeq,
		"toSeq":      d.ToSeq,
		"eventCount": d.EventCount,
		"lastError":  d.LastError,
		"attempts":   d.Attempts,
		"createdAt":  time.UnixMilli(d.CreatedAt).UTC().Format(time.RFC3339),
		"updatedAt":  time.UnixMilli(d.UpdatedAt).UTC().Format(time.RFC3339),
	}
}

func (h Handlers) mapSIEMErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, siem.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.siem_invalid_input", nil)
	case errors.Is(err, siem.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "auditquery.siem_not_found", nil)
	default:
		h.writeErr(w, r, http.StatusBadGateway, "auditquery.siem_delivery_failed", nil)
	}
}

type verifyChainRequest struct {
	Stream   string            `json:"stream,omitempty"`
	FromSeq  int64             `json:"fromSeq,omitempty"`
	ToSeq    int64             `json:"toSeq,omitempty"`
	From     flexibleTimestamp `json:"from,omitempty"`
	To       flexibleTimestamp `json:"to,omitempty"`
	MaxItems int               `json:"maxItems,omitempty"`
}

func (h Handlers) verifyChain(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()

	verifier, ok := h.Reader.(audit.ChainVerifier)
	if !ok || verifier == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	var req verifyChainRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	opts := audit.VerifyOptions{
		Stream:   strings.TrimSpace(req.Stream),
		FromSeq:  req.FromSeq,
		ToSeq:    req.ToSeq,
		MaxItems: req.MaxItems,
	}
	if strings.TrimSpace(string(req.From)) != "" {
		t, err := query.ParseTimestamp(string(req.From))
		if err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_time_range", nil)
			return
		}
		opts.From = &t
	}
	if strings.TrimSpace(string(req.To)) != "" {
		t, err := query.ParseTimestamp(string(req.To))
		if err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "auditquery.invalid_time_range", nil)
			return
		}
		opts.To = &t
	}
	res, err := verifier.VerifyChain(r.Context(), opts)
	if err != nil {
		if errors.Is(err, audit.ErrDisabled) {
			h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.query_failed", nil)
		return
	}
	outcome := audit.Succeeded
	if !res.Valid {
		outcome = audit.Failed
	}
	// Best-effort self-audit recording of hash-chain verification run.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditChainVerify,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("audit_chain", res.Stream),
		Outcome: outcome,
	})
	anomalies := make([]map[string]any, 0, len(res.Anomalies))
	for _, a := range res.Anomalies {
		anomalies = append(anomalies, map[string]any{
			"seq":      a.Seq,
			"factId":   a.FactID,
			"kind":     a.Kind,
			"expected": a.Expected,
			"actual":   a.Actual,
			"message":  a.Message,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"stream":       res.Stream,
		"valid":        res.Valid,
		"checkedCount": res.CheckedCount,
		"firstSeq":     res.FirstSeq,
		"lastSeq":      res.LastSeq,
		"lastHash":     res.LastHash,
		"anchorSeq":    res.AnchorSeq,
		"anchorHash":   res.AnchorHash,
		"anomalies":    anomalies,
	})
}

func (h Handlers) listSIEMSinks(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	sinks, err := h.SIEM.ListSinks(r.Context())
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(sinks))
	for _, s := range sinks {
		out = append(out, toSinkDTO(s))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createSIEMSink(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	var req struct {
		Name           string   `json:"name"`
		Kind           string   `json:"kind"`
		Enabled        *bool    `json:"enabled,omitempty"`
		Endpoint       string   `json:"endpoint,omitempty"`
		Protocol       string   `json:"protocol,omitempty"`
		TLSSkipVerify  bool     `json:"tlsSkipVerify,omitempty"`
		AuthHeaderName string   `json:"authHeaderName,omitempty"`
		Secret         string   `json:"secret,omitempty"`
		BucketPrefix   string   `json:"bucketPrefix,omitempty"`
		ActionPrefixes []string `json:"actionPrefixes,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	created, err := h.SIEM.CreateSink(r.Context(), siem.CreateSinkInput{
		Name:           req.Name,
		Kind:           req.Kind,
		Enabled:        req.Enabled,
		Endpoint:       req.Endpoint,
		Protocol:       req.Protocol,
		TLSSkipVerify:  req.TLSSkipVerify,
		AuthHeaderName: req.AuthHeaderName,
		Secret:         req.Secret,
		BucketPrefix:   req.BucketPrefix,
		ActionPrefixes: req.ActionPrefixes,
		ActorAccountID: principal.AccountID,
	})
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	// Best-effort self-audit on SIEM sink creation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSIEMCreate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("siem_sink", created.SinkID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toSinkDTO(created))
}

func (h Handlers) updateSIEMSink(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	var req struct {
		Name           *string  `json:"name,omitempty"`
		Enabled        *bool    `json:"enabled,omitempty"`
		Endpoint       *string  `json:"endpoint,omitempty"`
		Protocol       *string  `json:"protocol,omitempty"`
		TLSSkipVerify  *bool    `json:"tlsSkipVerify,omitempty"`
		AuthHeaderName *string  `json:"authHeaderName,omitempty"`
		Secret         *string  `json:"secret,omitempty"`
		ClearSecret    bool     `json:"clearSecret,omitempty"`
		BucketPrefix   *string  `json:"bucketPrefix,omitempty"`
		ActionPrefixes []string `json:"actionPrefixes,omitempty"`
		HasPrefixes    bool     `json:"hasActionPrefixes,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	hasPrefixes := req.HasPrefixes || req.ActionPrefixes != nil
	updated, err := h.SIEM.UpdateSink(r.Context(), siem.UpdateSinkInput{
		SinkID:         strings.TrimSpace(r.PathValue("sinkId")),
		Name:           req.Name,
		Enabled:        req.Enabled,
		Endpoint:       req.Endpoint,
		Protocol:       req.Protocol,
		TLSSkipVerify:  req.TLSSkipVerify,
		AuthHeaderName: req.AuthHeaderName,
		Secret:         req.Secret,
		ClearSecret:    req.ClearSecret,
		BucketPrefix:   req.BucketPrefix,
		ActionPrefixes: req.ActionPrefixes,
		HasPrefixes:    hasPrefixes,
	})
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	// Best-effort self-audit on SIEM sink update.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSIEMUpdate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("siem_sink", updated.SinkID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toSinkDTO(updated))
}

func (h Handlers) deleteSIEMSink(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	sinkID := strings.TrimSpace(r.PathValue("sinkId"))
	if err := h.SIEM.DeleteSink(r.Context(), sinkID); err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	// Best-effort self-audit on SIEM sink removal.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSIEMDelete,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("siem_sink", sinkID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) testSIEMSink(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	sinkID := strings.TrimSpace(r.PathValue("sinkId"))
	err := h.SIEM.TestSink(r.Context(), sinkID)
	outcome := audit.Succeeded
	if err != nil {
		outcome = audit.Failed
	}
	// Best-effort self-audit on SIEM connectivity probe.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSIEMTest,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("siem_sink", sinkID),
		Outcome: outcome,
	})
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"ok": true, "sinkId": sinkID})
}

func (h Handlers) listSIEMDLQ(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	items, err := h.SIEM.ListDLQ(r.Context(), strings.TrimSpace(r.URL.Query().Get("sinkId")), limit)
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toDLQDTO(it))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) retrySIEMDLQ(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, principal)
	if !ok {
		return
	}
	defer release()
	if h.SIEM == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "auditquery.store_unavailable", nil)
		return
	}
	dlqID := strings.TrimSpace(r.PathValue("dlqId"))
	err := h.SIEM.RetryDLQ(r.Context(), dlqID)
	outcome := audit.Succeeded
	if err != nil {
		outcome = audit.Failed
	}
	// Best-effort self-audit on SIEM DLQ replay.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSIEMRetry,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("siem_sink", dlqID),
		Outcome: outcome,
	})
	if err != nil {
		h.mapSIEMErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"ok": true, "dlqId": dlqID})
}
