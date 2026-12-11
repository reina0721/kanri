package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/secrets/internal/read"
)

type fakeReader struct {
	configured bool
	texts      map[secrets.Resource]secrets.Text
	err        error
}

func (f fakeReader) Configured() bool { return f.configured }
func (f fakeReader) ReadResource(_ context.Context, r secrets.Resource) (secrets.Text, error) {
	if f.err != nil {
		return secrets.Text{}, f.err
	}
	if t, ok := f.texts[r]; ok {
		return t, nil
	}
	return secrets.Text{State: secrets.Unbound}, nil
}

type fakeAudit struct{ events []audit.Event }

func (f *fakeAudit) Record(_ context.Context, e audit.Event) error {
	f.events = append(f.events, e)
	return nil
}

type fakeGuard struct {
	wantPerm  string
	principal access.Principal
	reject    int
	rejectKey string
}

func (g fakeGuard) RequireBearerOnly(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if perm != g.wantPerm {
			http.Error(w, "wrong permission", http.StatusInternalServerError)
			return
		}
		if g.reject != 0 {
			w.WriteHeader(g.reject)
			_, _ = w.Write([]byte(`{"error":{"code":"` + g.rejectKey + `"}}`))
			return
		}
		next(w, r, g.principal)
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (testResponder) Created(w http.ResponseWriter, r *http.Request, data any, meta ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message, Params: spec.Params},
	})
}
func (testResponder) Decode(http.ResponseWriter, *http.Request, any) bool { return true }

func TestHandlerSuccessAuditAndLocalizedErrors(t *testing.T) {
	aud := &fakeAudit{}
	reader := fakeReader{
		configured: true,
		texts: map[secrets.Resource]secrets.Text{
			"console.staging": {State: secrets.Present, Value: `{"API_HOST":"https://stg.example"}`},
			"broken.json":     {State: secrets.Present, Value: `not-json`},
		},
	}
	guard := fakeGuard{
		wantPerm:  "admin.secrets.read",
		principal: access.Principal{AccountID: "0194f000-0000-7000-8000-000000000001", UID: 1, AuthMethod: access.AuthBearer},
	}
	h := Handler(read.Service{Reader: reader, Audit: aud}, guard, testResponder{})

	// 1. Success returns clean envelope + no-store + 2 audit events (Allowed + Succeeded).
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/console.staging", nil)
	req.SetPathValue("resource", "console.staging")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), `"API_HOST":"https://stg.example"`) {
		t.Fatalf("success response: code=%d body=%s", w.Code, w.Body.String())
	}
	if len(aud.events) != 2 || aud.events[0].Outcome != audit.Allowed || aud.events[1].Outcome != audit.Succeeded {
		t.Fatalf("expected Allowed+Succeeded audit events, got %+v", aud.events)
	}

	// 2. Unbound resource returns localized zh-Hans 404 secrets.resource_not_found.
	req404 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/unknown.res", nil)
	req404.SetPathValue("resource", "unknown.res")
	req404 = req404.WithContext(transport.WithAcceptedLocales(req404.Context(), []string{"zh-Hans", "en"}))
	w404 := httptest.NewRecorder()
	h.ServeHTTP(w404, req404)
	if w404.Code != http.StatusNotFound || w404.Header().Get("Content-Language") != "zh-Hans" || !strings.Contains(w404.Body.String(), `"secrets.resource_not_found"`) || !strings.Contains(w404.Body.String(), "unknown.res") {
		t.Fatalf("404 response: code=%d lang=%q body=%s", w404.Code, w404.Header().Get("Content-Language"), w404.Body.String())
	}

	// 3. Invalid resource returns 400 secrets.invalid_resource.
	req400 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/bad", nil)
	req400.SetPathValue("resource", "../etc/passwd")
	w400 := httptest.NewRecorder()
	h.ServeHTTP(w400, req400)
	if w400.Code != http.StatusBadRequest || !strings.Contains(w400.Body.String(), `"secrets.invalid_resource"`) {
		t.Fatalf("400 response: code=%d body=%s", w400.Code, w400.Body.String())
	}

	// 4. Malformed secret JSON returns 502 secrets.invalid_payload.
	req502 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/broken.json", nil)
	req502.SetPathValue("resource", "broken.json")
	w502 := httptest.NewRecorder()
	h.ServeHTTP(w502, req502)
	if w502.Code != http.StatusBadGateway || !strings.Contains(w502.Body.String(), `"secrets.invalid_payload"`) {
		t.Fatalf("502 response: code=%d body=%s", w502.Code, w502.Body.String())
	}

	// 5. Provider error returns 503 secrets.provider_unavailable without leaking cause.
	hErr := Handler(read.Service{Reader: fakeReader{configured: true, err: errors.New("private upstream secret")}, Audit: aud}, guard, testResponder{})
	req503 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/console.staging", nil)
	req503.SetPathValue("resource", "console.staging")
	w503 := httptest.NewRecorder()
	hErr.ServeHTTP(w503, req503)
	if w503.Code != http.StatusServiceUnavailable || strings.Contains(w503.Body.String(), "private upstream secret") || !strings.Contains(w503.Body.String(), `"secrets.provider_unavailable"`) {
		t.Fatalf("503 response: code=%d body=%s", w503.Code, w503.Body.String())
	}
}

func TestRotateEnvelopesAndOverviewEncryptionStatus(t *testing.T) {
	aud := &fakeAudit{}
	k1, err := secrets.ParseKeyEntry("k1:first-master-passphrase", "k1")
	if err != nil {
		t.Fatal(err)
	}
	cipher := secrets.NewKeyringCipher(&k1, nil, "env", nil)
	rotGuard := fakeGuard{
		wantPerm:  "admin.secrets.write",
		principal: access.Principal{AccountID: "0194f000-0000-7000-8000-000000000001", UID: 1, AuthMethod: access.AuthBearer},
	}
	readGuard := fakeGuard{
		wantPerm:  "admin.secrets.read",
		principal: access.Principal{AccountID: "0194f000-0000-7000-8000-000000000001", UID: 1, AuthMethod: access.AuthBearer},
	}

	// Disabled keyring rejects rotation with 400.
	disabledSvc := read.Service{Reader: fakeReader{}, Audit: aud}
	wDisabled := httptest.NewRecorder()
	RotateEnvelopesHandler(disabledSvc, rotGuard, testResponder{}).ServeHTTP(wDisabled, httptest.NewRequest(http.MethodPost, "/api/v1/admin/secrets/rotate-envelopes", nil))
	if wDisabled.Code != http.StatusBadRequest || !strings.Contains(wDisabled.Body.String(), "secrets.encryption_disabled") {
		t.Fatalf("expected 400 encryption_disabled, got code=%d body=%s", wDisabled.Code, wDisabled.Body.String())
	}

	// Enabled keyring reports status and executes rotators.
	svc := read.Service{
		Reader: fakeReader{},
		Audit:  aud,
		Cipher: cipher,
		Rotators: []secrets.EnvelopeRotator{
			{
				ID: "runtimeconfig",
				Rotate: func(context.Context) (secrets.RotationResult, error) {
					return secrets.RotationResult{Target: "runtimeconfig", Scanned: 4, Rotated: 3}, nil
				},
			},
		},
	}
	wOv := httptest.NewRecorder()
	OverviewHandler(svc, readGuard, testResponder{}).ServeHTTP(wOv, httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets", nil))
	if wOv.Code != http.StatusOK || !strings.Contains(wOv.Body.String(), `"activeKeyId":"k1"`) || !strings.Contains(wOv.Body.String(), `"runtimeconfig"`) {
		t.Fatalf("unexpected overview response: code=%d body=%s", wOv.Code, wOv.Body.String())
	}

	wRot := httptest.NewRecorder()
	RotateEnvelopesHandler(svc, rotGuard, testResponder{}).ServeHTTP(wRot, httptest.NewRequest(http.MethodPost, "/api/v1/admin/secrets/rotate-envelopes", nil))
	if wRot.Code != http.StatusOK || !strings.Contains(wRot.Body.String(), `"totalRotated":3`) {
		t.Fatalf("unexpected rotate response: code=%d body=%s", wRot.Code, wRot.Body.String())
	}
}
