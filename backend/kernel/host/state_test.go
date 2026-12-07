package host_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestReadinessBindsOnlyDuringInitAndObservesDrain(t *testing.T) {
	if host.Readiness(nil) != nil || host.Readiness(struct{ host.ResourceScope }{}) != nil {
		t.Fatal("foreign resource scope acquired host readiness")
	}
	var ready func() bool
	var saved host.ResourceScope
	app := newApp(t, host.Plan{Units: []host.Unit{{
		ID: "probe",
		Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
			saved, ready = r, host.Readiness(r)
			if ready == nil || ready() {
				return errors.New("incomplete initialization reported ready")
			}
			return nil
		},
		Start: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
			if ready() || host.Readiness(saved) != nil || host.Readiness(r) != nil {
				return errors.New("start admitted traffic or a late readiness binding")
			}
			return nil
		},
		Quiesce: func(context.Context) error {
			if ready() {
				return errors.New("draining host still admits traffic")
			}
			return nil
		},
	}}}, host.Options{})
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !ready() {
		t.Fatal("started host is unavailable")
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ready() || host.Readiness(saved) != nil {
		t.Fatal("stopped host exposed readiness")
	}
}

func TestLateReadinessBindingDuringStartupCancellation(t *testing.T) {
	for _, interrupt := range []string{"stop", "cancel"} {
		t.Run(interrupt, func(t *testing.T) {
			entered := make(chan struct{})
			var ready, late func() bool
			app := newApp(t, host.Plan{Units: []host.Unit{{ID: "probe", Init: func(ctx context.Context, r host.ResourceScope, _ host.TaskScope) error {
				ready = host.Readiness(r)
				close(entered)
				<-ctx.Done()
				late = host.Readiness(r)
				return ctx.Err()
			}}}}, host.Options{})
			start, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- app.Start(start) }()
			requireWithin(t, entered)
			if interrupt == "cancel" {
				cancel()
			} else if err := app.Stop(t.Context()); err == nil {
				t.Fatal("interrupted startup reported success")
			}
			if err := requireWithin(t, done); err == nil || ready == nil || ready() || late != nil {
				t.Fatal("interrupted initializer granted a late or live readiness view")
			}
		})
	}
}

func TestInstalledInventoryOrderAndOwners(t *testing.T) {
	plan := host.Plan{Edges: []host.Edge{{From: "storage.open", To: "api.listen", Reason: "requires database"}}}
	for _, name := range []string{"api.listen", "storage.open"} {
		u := host.Unit{ID: name}
		reserve := func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
			return r.Defer("handle", func(context.Context) error { return nil })
		}
		if name == "storage.open" {
			u.Init = reserve
		} else {
			u.Start = reserve
		}
		plan.Units = append(plan.Units, u)
	}
	app := newApp(t, plan, host.Options{Owners: map[string]string{"api.listen": "api", "storage.open": "storage"}})
	for _, state := range []string{"Bound", "Ready"} {
		if app.State() != state {
			t.Fatalf("host %q, want %q", app.State(), state)
		}
		got := app.Snapshot()
		if len(got) != 2 || got[0].ID != "storage.open" || got[1].ID != "api.listen" || got[0].State != state || got[1].State != state {
			t.Fatalf("inventory %v", got)
		}
		if state == "Bound" {
			if err := app.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []host.ResourceRecord{
		{Owner: "storage", Node: "storage.open", Phase: "Init", Name: "handle", Status: "released", Sequence: 1},
		{Owner: "api", Node: "api.listen", Phase: "Start", Name: "handle", Status: "released", Sequence: 2},
	}
	if got := app.Resources(); !slices.Equal(got, want) {
		t.Fatalf("diagnostic inventory %v, want %v", got, want)
	}
}
