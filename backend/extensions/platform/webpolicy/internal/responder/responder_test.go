package responder

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestSuccessEnvelopeMinimalAndErrorDualTrack(t *testing.T) {
	resp := New()

	// Default success has ONLY data, no redundant message.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/items", nil)
	resp.OK(w, req, map[string]any{"id": 1})
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d cc=%q", w.Code, w.Header().Get("Cache-Control"))
	}
	var okDoc map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &okDoc); err != nil {
		t.Fatal(err)
	}
	if _, hasMeta := okDoc["meta"]; hasMeta || len(okDoc) != 1 {
		t.Fatalf("expected minimal data-only envelope, got %v", okDoc)
	}

	// Error merges Vary without clobbering Origin and sets Content-Language + requestId.
	ew := httptest.NewRecorder()
	ew.Header().Add("Vary", "Origin")
	ctx := operation.With(transport.WithAcceptedLocales(t.Context(), []string{"zh-Hans", "en"}), operation.Info{CorrelationID: "req-42"})
	ereq := httptest.NewRequest(http.MethodDelete, "/api/v1/items", nil).WithContext(ctx)
	FallbackError(ew, ereq, http.StatusMethodNotAllowed, []string{"GET", "HEAD"})
	if ew.Code != http.StatusMethodNotAllowed || ew.Header().Get("Content-Language") != "zh-Hans" || ew.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("error headers: code=%d lang=%q allow=%q", ew.Code, ew.Header().Get("Content-Language"), ew.Header().Get("Allow"))
	}
	vary := strings.Join(ew.Header().Values("Vary"), ", ")
	if !strings.Contains(vary, "Origin") || !strings.Contains(vary, "Accept-Language") {
		t.Fatalf("Vary clobbered: %q", vary)
	}
	var errDoc transport.ErrorEnvelope
	if err := json.Unmarshal(ew.Body.Bytes(), &errDoc); err != nil {
		t.Fatal(err)
	}
	if errDoc.Error.Code != "http.method_not_allowed" || errDoc.Error.RequestID != "req-42" || !strings.Contains(errDoc.Error.Message, "DELETE") {
		t.Fatalf("unexpected error envelope: %+v", errDoc)
	}
}

func TestStrictDecodeRejectsUnknownFieldsAndOversize(t *testing.T) {
	resp := New()
	type payload struct {
		Name string `json:"name"`
	}
	var dst payload
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/demo", strings.NewReader(`{"name":"a","unknown":1}`))
	if resp.Decode(w, req, &dst) {
		t.Fatal("unknown field was accepted")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/demo", strings.NewReader(`{"name":"`+strings.Repeat("x", (1<<20)+64)+`"}`))
	if resp.Decode(w2, req2, &dst) {
		t.Fatal("oversize payload was accepted")
	}
	if w2.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", w2.Code)
	}
}
