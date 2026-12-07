package listener

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

func TestStreamServerTimeoutConfiguration(t *testing.T) {
	srv, err := NewStreamServer(
		StreamConfig{Address: "127.0.0.1:0", TLSMode: "proxy", DrainGrace: 2 * time.Second},
		func() (http.Handler, error) { return http.NotFoundHandler(), nil },
		nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		nil,
		func(serve func(context.Context) error) error {
			go func() {
				// Ignore serve return value in test launcher; server shutdown closes listener cleanly.
				_ = serve(t.Context())
			}()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewStreamServer: %v", err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		if err := srv.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()

	httpSrv := srv.running.server
	if httpSrv.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", httpSrv.ReadHeaderTimeout)
	}
	if httpSrv.ReadTimeout != 0 {
		t.Errorf("ReadTimeout = %v, want 0", httpSrv.ReadTimeout)
	}
	if httpSrv.WriteTimeout != 0 {
		t.Errorf("WriteTimeout = %v, want 0", httpSrv.WriteTimeout)
	}
	if httpSrv.IdleTimeout != 120*time.Second {
		t.Errorf("IdleTimeout = %v, want 120s", httpSrv.IdleTimeout)
	}
	if httpSrv.MaxHeaderBytes != 64<<10 {
		t.Errorf("MaxHeaderBytes = %d, want %d", httpSrv.MaxHeaderBytes, 64<<10)
	}
	if srv.Addr() == "" {
		t.Error("expected non-empty Addr while running")
	}
}

func TestDrainHooksRegistryAndPanicIsolation(t *testing.T) {
	hooks := NewDrainHooks()
	if err := hooks.AddDrainHook(realtime.DrainHook{}); err == nil {
		t.Fatal("expected empty drain hook to fail")
	}
	var secondCalled atomic.Bool
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID:    "b-ok",
		Drain: func(context.Context, time.Duration) error { secondCalled.Store(true); return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID:    "a-panic",
		Drain: func(context.Context, time.Duration) error { panic("hook exploded") },
	}); err != nil {
		t.Fatal(err)
	}
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID:    "b-ok",
		Drain: func(context.Context, time.Duration) error { return nil },
	}); err == nil {
		t.Fatal("expected duplicate drain hook ID to fail")
	}
	snap := hooks.Snapshot()
	if len(snap) != 2 || snap[0].ID != "a-panic" || snap[1].ID != "b-ok" {
		t.Fatalf("unexpected deterministic hook snapshot: %+v", snap)
	}
	if hooks.DrainHookID(snap[0]) != "a-panic" {
		t.Fatal("unexpected DrainHookID")
	}

	srv, err := NewStreamServer(
		StreamConfig{Address: "127.0.0.1:0", TLSMode: "proxy", DrainGrace: time.Second},
		func() (http.Handler, error) { return http.NotFoundHandler(), nil },
		snap,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		nil,
		func(serve func(context.Context) error) error {
			go func() {
				// Ignore serve return value in test launcher; server shutdown closes listener cleanly.
				_ = serve(t.Context())
			}()
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := srv.Stop(t.Context()); err != nil {
		t.Fatalf("Stop after panicking hook: %v", err)
	}
	if !secondCalled.Load() {
		t.Fatal("non-panicking drain hook did not run alongside panicking hook")
	}
}
