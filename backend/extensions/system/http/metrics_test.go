package http

import (
	"context"
	"io"
	"log/slog"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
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
	if err := RegisterMetrics(MetricsInputs{Units: &out, Address: other.Listener.Addr().String(), Logger: log, Handler: stdhttp.NotFoundHandler()}); err != nil {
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
