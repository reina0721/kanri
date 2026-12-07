package host_test

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestOrderDrainAndIsolation(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		var calls trace
		var app *host.App
		plan := host.Plan{Units: []host.Unit{
			{ID: "store", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
				calls.add("open")
				return r.Defer("connection", func(context.Context) error { calls.add("close"); return nil })
			}},
			{ID: "entry", Start: func(context.Context, host.ResourceScope, host.TaskScope) error { calls.add("listen"); return nil }, Quiesce: func(context.Context) error { calls.add("drain"); return app.RuntimeContext().Err() }},
		}, Edges: []host.Edge{{From: "store", To: "entry", Reason: "requires connection"}}}
		if reverse {
			slices.Reverse(plan.Units)
		}
		app = newApp(t, plan, host.Options{})
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		signal, cancel := context.WithCancel(t.Context())
		cancel()
		if err := app.Wait(signal); err != nil || app.RuntimeContext().Err() != nil {
			t.Fatalf("stop signal interrupted accepted work: %v", err)
		}
		if err := app.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if app.RuntimeContext().Err() == nil || !slices.Equal(calls.all(), []string{"open", "listen", "drain", "close"}) {
			t.Fatalf("lifecycle %v, runtime %v", calls.all(), app.RuntimeContext().Err())
		}
	}
}
