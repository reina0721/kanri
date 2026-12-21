package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type captureErrorResponder struct{}

func (captureErrorResponder) OK(http.ResponseWriter, *http.Request, any, ...*transport.Meta)      {}
func (captureErrorResponder) Created(http.ResponseWriter, *http.Request, any, ...*transport.Meta) {}
func (captureErrorResponder) NoContent(http.ResponseWriter, *http.Request)                        {}
func (captureErrorResponder) Decode(http.ResponseWriter, *http.Request, any) bool                 { return true }
func (captureErrorResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": spec.Code}) // Test helper response.
}

func TestMapErrDocpreviewCodes(t *testing.T) {
	h := Handlers{Responder: captureErrorResponder{}}
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"corrupted archive", docpreview.ErrCorruptedArchive, http.StatusUnprocessableEntity, "renderer.corrupted_archive"},
		{"conversion timeout", docpreview.ErrConversionTimeout, http.StatusGatewayTimeout, "renderer.timeout"},
		{"context deadline", context.DeadlineExceeded, http.StatusGatewayTimeout, "renderer.timeout"},
		{"conversion failed", docpreview.ErrConversionFailed, http.StatusBadGateway, "renderer.conversion_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			h.mapErr(rec, req, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", body.Code, tc.wantCode)
			}
		})
	}
}
