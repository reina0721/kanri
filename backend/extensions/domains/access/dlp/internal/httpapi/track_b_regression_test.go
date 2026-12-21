package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type countingResponder struct {
	okCount    int
	errorCount int
}

func (r *countingResponder) OK(w http.ResponseWriter, _ *http.Request, body any, _ ...*transport.Meta) {
	r.okCount++
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body) // Test stub response.
}

func (r *countingResponder) Created(http.ResponseWriter, *http.Request, any, ...*transport.Meta) {}
func (r *countingResponder) NoContent(http.ResponseWriter, *http.Request)                        {}

func (r *countingResponder) Decode(w http.ResponseWriter, req *http.Request, dst any) bool {
	if err := json.NewDecoder(req.Body).Decode(dst); err != nil {
		r.errorCount++
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func (r *countingResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	r.errorCount++
	w.WriteHeader(spec.Status)
}

func TestProbeAntivirusInvalidJSONSingleWrite(t *testing.T) {
	resp := &countingResponder{}
	h := Handlers{Responder: resp}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/av/probe", bytes.NewBufferString("{invalid-json"))
	rec := httptest.NewRecorder()
	h.probeAntivirus(rec, req, access.Principal{AccountID: "admin-1"})

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if resp.errorCount != 1 || resp.okCount != 0 {
		t.Fatalf("expected single error write without follow-up OK write: errorCount=%d okCount=%d", resp.errorCount, resp.okCount)
	}
}
