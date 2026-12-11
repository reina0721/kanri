package http

import (
	"context"
	"io"
	"log/slog"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestPrivateMetricsConfigurationRequiresNumericLoopback(t *testing.T) {
	for _, input := range []string{"", "127.0.0.1:0", "[::1]:9091"} {
		if _, err := metricsAddress(input); err != nil {
			t.Errorf("rejected private address %s", input)
		}
	}
	for _, input := range []string{":9090", "0.0.0.0:9091", "[::]:9091", "localhost:90", "192.0.2.7:9090", "127.0.0.1:99999"} {
		if _, err := metricsAddress(input); err == nil {
			t.Errorf("accepted non-private or invalid address %s", input)
		}
	}
}

func TestBusyMetricsListenerDegradesOnlyItsOwnUnit(t *testing.T) {
	other := httptest.NewServer(stdhttp.NotFoundHandler())
	defer other.Close()
	var out capturedUnit
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := RegisterMetrics(MetricsInputs{Units: &out, Settings: MetricsSettings{Address: other.Listener.Addr().String()}, Logger: log, Handler: stdhttp.NotFoundHandler()}); err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{out.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	limit := time.NewTimer(3 * time.Second)
	defer limit.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for app.State() != "Degraded" {
		select {
		case <-limit.C:
			t.Fatal("occupied observation socket did not mark its optional unit degraded")
		case <-tick.C:
		}
	}
	if !app.Ready() {
		t.Fatal("metrics socket failure removed application readiness")
	}
	conn, err := net.DialTimeout("tcp", other.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal("the listener owned by another instance was closed")
	}
	conn.Close()
}

func TestMetricsNonLoopbackRequiresExplicitCIDROrBearerGuard(t *testing.T) {
	// Fail-closed: non-loopback without CIDR or Bearer must be rejected.
	if _, err := validateMetricsSettings(MetricsSettings{Address: "0.0.0.0:9091"}); err == nil {
		t.Fatal("expected non-loopback address without guard to be rejected")
	}
	// Allowed when explicit CIDR or Bearer token is configured.
	cidr := netip.MustParsePrefix("10.0.0.0/8")
	if addr, err := validateMetricsSettings(MetricsSettings{Address: "0.0.0.0:9091", AllowedCIDRs: []netip.Prefix{cidr}}); err != nil || addr != "0.0.0.0:9091" {
		t.Fatalf("expected non-loopback with CIDR to pass: addr=%q err=%v", addr, err)
	}
	if addr, err := validateMetricsSettings(MetricsSettings{Address: "0.0.0.0:9091", BearerToken: "scrape-secret"}); err != nil || addr != "0.0.0.0:9091" {
		t.Fatalf("expected non-loopback with Bearer token to pass: addr=%q err=%v", addr, err)
	}

	okHandler := stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.WriteHeader(stdhttp.StatusOK)
	})
	guarded := protectMetricsHandler(okHandler, []netip.Prefix{cidr}, "scrape-secret")

	// Disallowed IP -> 403.
	req := httptest.NewRequest(stdhttp.MethodGet, "/metrics", nil)
	req.RemoteAddr = "198.51.100.7:44000"
	req.Header.Set("Authorization", "Bearer scrape-secret")
	rec := httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusForbidden {
		t.Fatalf("expected 403 for untrusted IP, got %d", rec.Code)
	}

	// Allowed IP without token -> 401.
	req = httptest.NewRequest(stdhttp.MethodGet, "/metrics", nil)
	req.RemoteAddr = "10.1.2.3:44000"
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", rec.Code)
	}

	// Allowed IP + valid token -> 200.
	req = httptest.NewRequest(stdhttp.MethodGet, "/metrics", nil)
	req.RemoteAddr = "10.1.2.3:44000"
	req.Header.Set("Authorization", "Bearer scrape-secret")
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("expected 200 with valid CIDR and bearer token, got %d", rec.Code)
	}
}
