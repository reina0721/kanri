package geoip_test

import (
	"context"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	geoipext "github.com/reina0721/kanri/backend/extensions/integrations/geoip"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitRecorder struct {
	units []host.Unit
}

func (r *unitRecorder) Add(u host.Unit) error {
	r.units = append(r.units, u)
	return nil
}

func TestBindUnconfiguredStartsCleanlyAndNoOps(t *testing.T) {
	cfg, err := geoipext.Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	lookup, err := geoipext.Bind(geoipext.Inputs{Units: &rec, Settings: cfg})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if len(rec.units) != 1 {
		t.Fatalf("expected 1 unit, got %d", len(rec.units))
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	loc, found, err := lookup.LookupIP(t.Context(), netip.MustParseAddr("1.1.1.1"), []string{"en"})
	if err != nil || found || loc.CountryCode != "" {
		t.Fatalf("expected empty no-op lookup, got (%+v, %v, %v)", loc, found, err)
	}
	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}
}

func TestBindMissingExplicitPathFailsInInitNotBind(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.mmdb")
	cfg, err := geoipext.Load(t.Context(), configport.Values{"GEOIP_MMDB_PATH": missing})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	if _, err := geoipext.Bind(geoipext.Inputs{Units: &rec, Settings: cfg}); err != nil {
		t.Fatalf("Bind must not open files at registration time, got %v", err)
	}
	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err == nil {
		t.Fatalf("expected host.Start Init error for missing MMDB path")
	}
}
