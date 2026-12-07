package security_test

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/security"
)

func TestMiddlewareStaticDefaultsAndHTTPS(t *testing.T) {
	mw := security.Middleware(security.Config{
		PermissionsPolicy: "camera=(), microphone=()",
	}, nil)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Plain HTTP: default headers set, HSTS omitted unless configured or HTTPS.
	reqHTTP := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	wHTTP := httptest.NewRecorder()
	handler.ServeHTTP(wHTTP, reqHTTP)
	if got := wHTTP.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := wHTTP.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
	if got := wHTTP.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
	if got := wHTTP.Header().Get("Permissions-Policy"); got != "camera=(), microphone=()" {
		t.Fatalf("Permissions-Policy = %q", got)
	}
	if got := wHTTP.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("plain HTTP should not emit default HSTS, got %q", got)
	}

	// HTTPS request: default HSTS emitted automatically.
	reqTLS := httptest.NewRequest(http.MethodGet, "https://example.test/api", nil)
	reqTLS.TLS = &tls.ConnectionState{}
	wTLS := httptest.NewRecorder()
	handler.ServeHTTP(wTLS, reqTLS)
	if got := wTLS.Header().Get("Strict-Transport-Security"); got != security.DefaultHSTS {
		t.Fatalf("HTTPS Strict-Transport-Security = %q, want %q", got, security.DefaultHSTS)
	}

	// Reverse-proxied HTTPS via X-Forwarded-Proto.
	reqProxied := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	reqProxied.Header.Set("X-Forwarded-Proto", "https")
	wProxied := httptest.NewRecorder()
	handler.ServeHTTP(wProxied, reqProxied)
	if got := wProxied.Header().Get("Strict-Transport-Security"); got != security.DefaultHSTS {
		t.Fatalf("proxied HTTPS Strict-Transport-Security = %q", got)
	}
}

func TestMiddlewareDynamicProviderOverridesStaticConfig(t *testing.T) {
	dynamicFrame := "SAMEORIGIN"
	dynamicHSTS := "max-age=63072000; includeSubDomains; preload"
	dynamicPerm := "geolocation=()"
	provider := func(_ context.Context) security.HeaderValues {
		return security.HeaderValues{
			FrameOptions:      dynamicFrame,
			ReferrerPolicy:    "no-referrer",
			HSTS:              dynamicHSTS,
			PermissionsPolicy: dynamicPerm,
		}
	}
	mw := security.Middleware(security.Config{
		FrameOptions:   "DENY",
		ReferrerPolicy: "strict-origin",
	}, provider)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "http://example.test/embed", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
		w.Header().Get("Referrer-Policy") != "no-referrer" ||
		w.Header().Get("Strict-Transport-Security") != dynamicHSTS ||
		w.Header().Get("Permissions-Policy") != dynamicPerm {
		t.Fatalf("unexpected dynamic headers: %+v", w.Header())
	}

	// Runtime update takes effect immediately on next request, and "off" suppresses HSTS.
	dynamicFrame = "DENY"
	dynamicHSTS = "off"
	req2 := httptest.NewRequest(http.MethodGet, "https://example.test/embed", nil)
	req2.TLS = &tls.ConnectionState{}
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Header().Get("X-Frame-Options") != "DENY" || w2.Header().Get("Strict-Transport-Security") != "" {
		t.Fatalf("expected updated headers with HSTS suppressed, got %+v", w2.Header())
	}
}
