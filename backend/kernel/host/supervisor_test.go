package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestSupervisedTasksHaveIndependentOperations(t *testing.T) {
	type privateKey struct{}
	start, cancel := context.WithCancel(operation.With(context.WithValue(t.Context(), privateKey{}, "startup-only"),
		operation.Info{Owner: "caller", Name: "start", CorrelationID: "caller-id", TraceLink: "caller-trace"}))
	defer cancel()
	seen := make(chan context.Context, 4)
	plan := host.Plan{Units: []host.Unit{{ID: "runner.node", Start: func(_ context.Context, _ host.ResourceScope, scope host.TaskScope) error {
		if err := host.Once(scope, "once", true, func(ctx context.Context) error { seen <- ctx; return nil }); err != nil {
			return err
		}
		return scope.Go("worker", true, func(ctx context.Context) error {
			seen <- ctx
			<-ctx.Done()
			return ctx.Err()
		})
	}}}}
	for range 2 {
		app := newApp(t, plan, host.Options{Owners: map[string]string{"runner.node": "declared-owner"}})
		if err := app.Start(start); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := app.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	cancel()
	ids := map[string]bool{}
	counts := map[string]int{}
	for range 4 {
		ctx := requireWithin(t, seen)
		info, ok := operation.From(ctx)
		if !ok || ctx.Err() != nil || ctx.Value(privateKey{}) != nil || info.Owner != "declared-owner" ||
			info.TraceLink != "" || info.CorrelationID == "" || info.CorrelationID == "caller-id" || ids[info.CorrelationID] {
			t.Fatal("host task missing its own operation or inherited startup state")
		}
		counts[info.Name]++
		ids[info.CorrelationID] = true
	}
	if counts["worker"] != 2 || counts["once"] != 2 {
		t.Fatalf("wrong task names %v", counts)
	}
}

func TestFatalTaskWakesWaitBeforeResourceRelease(t *testing.T) {
	trigger, draining, drained := make(chan struct{}), make(chan struct{}), make(chan struct{})
	sentinel := errors.New("scanner failed")
	type privateKey struct{}
	var a *host.App
	var firstReady, secondReady func() bool
	p := host.Plan{Units: []host.Unit{
		{ID: "source", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
			firstReady = host.Readiness(r)
			return nil
		}, Start: func(_ context.Context, _ host.ResourceScope, s host.TaskScope) error {
			if err := host.Once(s, "finite", true, func(context.Context) error { return nil }); err != nil {
				return err
			}
			if s.Go("finite", true, func(context.Context) error { return nil }) == nil {
				return errors.New("duplicate task allowed")
			}
			return s.Go("scan", true, func(ctx context.Context) error {
				if ctx.Value(privateKey{}) != nil {
					return errors.New("inherited request state")
				}
				<-trigger
				return sentinel
			})
		}},
		{ID: "consumer", Quiesce: func(context.Context) error { close(draining); <-drained; return nil }},
	}, Edges: []host.Edge{{From: "source", To: "consumer", Reason: "input"}}}
	a = newApp(t, p, host.Options{})
	two := newApp(t, host.Plan{Units: []host.Unit{{ID: "source", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
		secondReady = host.Readiness(r)
		return nil
	}}}}, host.Options{})
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), privateKey{}, "request"))
	if err := a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := two.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if firstReady == nil || secondReady == nil || !firstReady() || !secondReady() {
		t.Fatal("running hosts missed readiness")
	}
	close(trigger)
	requireWithin(t, draining)
	if err := a.Wait(t.Context()); !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "source task scan") {
		t.Fatal(err)
	}
	if a.RuntimeContext().Err() != nil || a.Ready() || !two.Ready() || firstReady() || !secondReady() {
		t.Fatal("runtime lifetime or host isolation lost")
	}
	if !strings.Contains(a.Snapshot()[1].Health, "unavailable") {
		t.Fatal(a.Snapshot())
	}
	close(drained)
	requireWithin(t, a.Done())
	if !errors.Is(a.Stop(t.Context()), sentinel) {
		t.Fatal("fatal lost")
	}
	if e := two.Stop(t.Context()); e != nil {
		t.Fatal(e)
	}
}

func TestOptionalWorkerPanicDegradesOnlyOwner(t *testing.T) {
	trigger := make(chan struct{})
	var ready func() bool
	a := newApp(t, host.Plan{Units: []host.Unit{{ID: "observer", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
		ready = host.Readiness(r)
		return nil
	}, Start: func(_ context.Context, _ host.ResourceScope, s host.TaskScope) error {
		return s.Go("watch", false, func(context.Context) error { <-trigger; panic("private payload") })
	}}}}, host.Options{})
	if e := a.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	close(trigger)
	end := time.Now().Add(time.Second)
	for a.State() != "Degraded" && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if a.State() != "Degraded" || !a.Ready() || ready == nil || !ready() {
		t.Fatalf("%s", a.State())
	}
	health := a.Snapshot()[0].Health
	if !strings.Contains(health, "owner observer task watch panic") || strings.Contains(health, "private") {
		t.Fatal(health)
	}
	if e := a.Stop(t.Context()); e != nil {
		t.Fatal(e)
	}
}

func TestBlockedTaskDeadlineKeepsHeldResources(t *testing.T) {
	release, ended := make(chan struct{}), make(chan struct{})
	a := newApp(t, host.Plan{Units: []host.Unit{{ID: "worker", Start: func(_ context.Context, r host.ResourceScope, s host.TaskScope) error {
		if e := r.Defer("input", func(context.Context) error { t.Error("released resource still used by worker"); return nil }); e != nil {
			return e
		}
		return s.Go("long", true, func(context.Context) error { <-release; close(ended); return nil })
	}}}}, host.Options{ShutdownTimeout: 20 * time.Millisecond})
	if e := a.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	err := a.Stop(t.Context())
	close(release)
	requireWithin(t, ended)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "long still active") || a.Resources()[0].Status != "retained" {
		t.Fatal(err, a.Resources())
	}
}

func TestFirstFatalAndSubsequentFailures(t *testing.T) {
	exit := make(chan struct{})
	second := errors.New("compensation failed")
	cleanup := errors.New("release failed")
	a := newApp(t, host.Plan{Units: []host.Unit{{ID: "unit", Start: func(_ context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
		if err := resources.Defer("handle", func(context.Context) error { return cleanup }); err != nil {
			return err
		}
		if err := tasks.Go("other", true, func(ctx context.Context) error { <-ctx.Done(); return second }); err != nil {
			return err
		}
		return tasks.Go("primary", true, func(context.Context) error { <-exit; return nil })
	}}}}, host.Options{})
	if err := a.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(exit)
	requireWithin(t, a.Done())
	err := a.Wait(t.Context())
	if err == nil || !errors.Is(err, second) || !errors.Is(err, cleanup) || !strings.Contains(err.Error(), "primary: unexpected worker exit") || a.Stop(t.Context()) != err {
		t.Fatalf("fatal or later errors lost: %v", err)
	}
}
