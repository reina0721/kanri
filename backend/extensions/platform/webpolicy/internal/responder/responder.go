// Package responder implements the modern uniform JSON HTTP responder for Kanri.
package responder

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/locales"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB

// Responder writes uniform modern JSON envelopes and strictly decodes JSON bodies.
type Responder struct{}

// New constructs a stateless modern Responder.
func New() Responder { return Responder{} }

func (Responder) OK(w http.ResponseWriter, r *http.Request, data any, meta ...*transport.Meta) {
	writeSuccess(w, r, http.StatusOK, data, firstMeta(meta))
}

func (Responder) Created(w http.ResponseWriter, r *http.Request, data any, meta ...*transport.Meta) {
	writeSuccess(w, r, http.StatusCreated, data, firstMeta(meta))
}

func (Responder) NoContent(w http.ResponseWriter, _ *http.Request) {
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (Responder) Error(w http.ResponseWriter, r *http.Request, spec transport.ErrorSpec) {
	status := spec.Status
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	loc := spec.Locale
	if loc == "" {
		loc = transport.DefaultLocale
	}
	code := spec.Code
	if code == "" {
		code = "http.internal_error"
	}
	msg := spec.Message
	if msg == "" {
		loc, msg = locales.Catalog().Render(transport.AcceptedLocales(r.Context()), code, spec.Params)
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Language", loc)
	transport.MergeVary(h, "Accept-Language")
	if spec.RetryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(spec.RetryAfter))
	}
	var reqID string
	if info, ok := operation.From(r.Context()); ok {
		reqID = info.CorrelationID
	}
	if status >= 500 {
		transport.ReportResult(r.Context(), transport.DependencyFailure)
	} else {
		transport.ReportResult(r.Context(), transport.BusinessFailure)
	}
	w.WriteHeader(status)
	body := transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:      code,
			Message:   msg,
			Params:    spec.Params,
			Details:   spec.Details,
			RequestID: reqID,
		},
	}
	writeJSON(w, r, body)
}

// Decode strictly parses a single JSON object into dst, rejecting unknown fields,
// trailing data, empty bodies, and bodies larger than 1 MiB with localized errors.
func (resp Responder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		transport.WriteError(resp, w, r, locales.Catalog(), http.StatusBadRequest, "http.bad_request", nil)
		return false
	}
	limited := http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if err == nil {
		var trailing json.RawMessage
		err = dec.Decode(&trailing)
		if errors.Is(err, io.EOF) {
			return true
		}
		if err == nil {
			err = errors.New("trailing JSON content")
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		transport.WriteError(resp, w, r, locales.Catalog(), http.StatusRequestEntityTooLarge, "http.payload_too_large", nil)
		return false
	}
	transport.WriteError(resp, w, r, locales.Catalog(), http.StatusBadRequest, "http.bad_request", nil)
	return false
}

// FallbackError renders router-level 404/405/501 responses in the uniform error envelope.
func FallbackError(w http.ResponseWriter, r *http.Request, status int, allowed []string) {
	resp := New()
	switch status {
	case http.StatusMethodNotAllowed:
		if len(allowed) > 0 && w.Header().Get("Allow") == "" {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
		}
		transport.WriteError(resp, w, r, locales.Catalog(), http.StatusMethodNotAllowed, "http.method_not_allowed", map[string]any{"method": r.Method})
	case http.StatusNotImplemented:
		transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotImplemented, "http.not_implemented", nil)
	default:
		transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotFound, "http.not_found", nil)
	}
}

func firstMeta(meta []*transport.Meta) *transport.Meta {
	for _, m := range meta {
		if m != nil {
			return m
		}
	}
	return nil
}

func writeSuccess(w http.ResponseWriter, r *http.Request, status int, data any, meta *transport.Meta) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	if meta != nil && meta.Notice != nil {
		transport.MergeVary(h, "Accept-Language")
	}
	w.WriteHeader(status)
	writeJSON(w, r, transport.Envelope[any]{Data: data, Meta: meta})
}

func writeJSON(w http.ResponseWriter, r *http.Request, payload any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		transport.ReportResult(r.Context(), transport.ResponseWriteFailure)
	}
}
