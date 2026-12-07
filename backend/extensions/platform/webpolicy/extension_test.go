package webpolicy

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type recorder []transport.Layer

func (r *recorder) AddLayer(v transport.Layer) error { *r = append(*r, v); return nil }
func TestSixLayersDeadlineLocaleAndImplicitHEAD(t *testing.T) {
	var layers recorder
	if err := Register(Settings{Environment: "dev"}, &layers, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	var ids []string
	var orders []int
	mux := chi.NewRouter()
	for _, l := range layers {
		ids = append(ids, l.ID)
		orders = append(orders, l.Order)
		mux.Use(l.Wrap)
	}
	if !slices.Equal(ids, []string{"access-log", "recovery", "security-headers", "cors", "locale", "head", "request-timeout"}) {
		t.Fatal(ids)
	}
	if !slices.Equal(orders, []int{10, 20, 25, 30, 35, 40, 50}) {
		t.Fatal(orders)
	}
	mux.Get("/item", func(w http.ResponseWriter, r *http.Request) {
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 20*time.Second || time.Until(deadline) < 19*time.Second {
			t.Error("request budget", time.Until(deadline))
		}
		w.Header().Set("X-Visit", "one")
		w.WriteHeader(202)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest("HEAD", "/item", nil)
	req.Header.Set("Origin", "http://localhost:8080")
	mux.ServeHTTP(w, req)
	if w.Code != 202 || w.Header().Get("X-Visit") != "one" || w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal(w.Code, w.Header())
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatalf("missing default security headers: %+v", w.Header())
	}
}

func TestSecurityHeadersStaticAndDynamicProviderOverride(t *testing.T) {
	cfg, err := Load(t.Context(), policySection{
		"SERVER_ENV":                  "prod",
		"SECURITY_HSTS_HEADER":        "max-age=31536000",
		"SECURITY_FRAME_OPTIONS":      "DENY",
		"SECURITY_REFERRER_POLICY":    "same-origin",
		"SECURITY_PERMISSIONS_POLICY": "camera=()",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(t.Context(), policySection{"SECURITY_HSTS_HEADER": "bad\r\nheader"}); err == nil {
		t.Fatal("expected header injection to be rejected")
	}

	providers := NewSecurityHeaderProviders()
	if err := providers.AddSecurityHeaderProvider(nil); err == nil {
		t.Fatal("nil provider must be rejected")
	}
	if err := providers.AddSecurityHeaderProvider(func(_ context.Context) SecurityHeaderValues {
		return SecurityHeaderValues{
			FrameOptions:      "SAMEORIGIN",
			PermissionsPolicy: "microphone=()",
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := providers.AddSecurityHeaderProvider(func(context.Context) SecurityHeaderValues { return SecurityHeaderValues{} }); err == nil {
		t.Fatal("duplicate provider must be rejected")
	}

	var layers recorder
	if err := BindAdmission(LayerInputs{
		Settings:        cfg,
		Layers:          &layers,
		SecurityHeaders: providers,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	}); err != nil {
		t.Fatal(err)
	}

	mux := chi.NewRouter()
	for _, l := range layers {
		mux.Use(l.Wrap)
	}
	mux.Get("/ping", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Strict-Transport-Security") != "max-age=31536000" ||
		w.Header().Get("Referrer-Policy") != "same-origin" ||
		w.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
		w.Header().Get("Permissions-Policy") != "microphone=()" {
		t.Fatalf("unexpected merged security headers: %+v", w.Header())
	}
}
