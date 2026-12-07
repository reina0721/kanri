package ratestore_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/ratestore"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitRecorder struct {
	units []host.Unit
}

func (r *unitRecorder) Add(u host.Unit) error {
	r.units = append(r.units, u)
	return nil
}

func TestBindDisabledModeReturnsErrDisabled(t *testing.T) {
	cfg, err := ratestore.Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	st, err := ratestore.Bind(ratestore.Inputs{
		Units:    &rec,
		Settings: cfg,
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if len(rec.units) != 1 || rec.units[0].ID != "integrations.ratestore.store" {
		t.Fatalf("unexpected units: %+v", rec.units)
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	allowed, retryAfter, err := st.Allow(t.Context(), "login:ip:1.2.3.4", 5, time.Minute)
	if !allowed || retryAfter != 0 || !errors.Is(err, ratestore.ErrDisabled) {
		t.Fatalf("Allow disabled = (%v, %v, %v), want (true, 0, ErrDisabled)", allowed, retryAfter, err)
	}

	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}
}

func TestBindUnreachableAddrFailsInInitNotBind(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedAddr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	cfg, err := ratestore.Load(t.Context(), configport.Values{
		"RATESTORE_ADDR":       closedAddr,
		"RATESTORE_KEY_PREFIX": "rl",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	if _, err := ratestore.Bind(ratestore.Inputs{Units: &rec, Settings: cfg}); err != nil {
		t.Fatalf("Bind must not dial during registration, got %v", err)
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := app.Start(ctx); err == nil {
		t.Fatal("expected host.Start Init error for unreachable address")
	}
}
