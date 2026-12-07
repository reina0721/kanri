package cachestore_test

import (
	"context"
	"net"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/cachestore"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitRecorder struct {
	units []host.Unit
}

func (r *unitRecorder) Add(u host.Unit) error {
	r.units = append(r.units, u)
	return nil
}

func TestBindDisabledModeStartsCleanlyAndNoOps(t *testing.T) {
	cfg, err := cachestore.Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	st, err := cachestore.Bind(cachestore.Inputs{
		Units:    &rec,
		Settings: cfg,
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if len(rec.units) != 1 || rec.units[0].ID != "integrations.cachestore.remote" {
		t.Fatalf("unexpected units: %+v", rec.units)
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	val, found, err := st.Get(t.Context(), "video:1")
	if err != nil || found || val != nil {
		t.Fatalf("Get disabled = (%v, %v, %v), want (nil, false, nil)", val, found, err)
	}
	if err := st.Set(t.Context(), "video:1", []byte("data"), time.Minute); err != nil {
		t.Fatalf("Set disabled: %v", err)
	}
	if err := st.Delete(t.Context(), "video:1"); err != nil {
		t.Fatalf("Delete disabled: %v", err)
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

	cfg, err := cachestore.Load(t.Context(), configport.Values{
		"CACHESTORE_ADDR":       closedAddr,
		"CACHESTORE_KEY_PREFIX": "doki",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	if _, err := cachestore.Bind(cachestore.Inputs{Units: &rec, Settings: cfg}); err != nil {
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
