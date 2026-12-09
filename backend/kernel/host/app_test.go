package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
)

type trace struct {
	mu     sync.Mutex
	values []string
}

func (s *trace) add(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values = append(s.values, v)
}

func (s *trace) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.values)
}

func newApp(t *testing.T, p host.Plan, o host.Options) *host.App {
	t.Helper()
	a, err := host.New(p, o)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func requireWithin[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case x := <-c:
		return x
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for signal")
		var z T
		return z
	}
}

func TestFailedStartSharesRollbackWindowAndMarksIncompleteRelease(t *testing.T) {
	startFailure := errors.New("failed to start")
	releaseFailure := errors.New("failed to close")
	deadline := time.Now().Add(time.Minute)
	for _, releaseErr := range []error{nil, releaseFailure} {
		var released time.Time
		a := newApp(t, host.Plan{Units: []host.Unit{{ID: "storage", Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if err := res.Defer("connection", func(ctx context.Context) error {
				released, _ = ctx.Deadline()
				return releaseErr
			}); err != nil {
				return err
			}
			return startFailure
		}}}}, host.Options{RollbackContext: func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithDeadline(context.WithoutCancel(ctx), deadline)
		}})
		err := a.Start(t.Context())
		if !errors.Is(err, startFailure) || !released.Equal(deadline) || errors.Is(err, host.ErrCleanupIncomplete) != (releaseErr != nil) {
			t.Fatalf("release error %v, start result %v, rollback deadline %v", releaseErr, err, released)
		}
	}
}

func TestBarriersRollbackAtEveryAcquisition(t *testing.T) {
	boom := errors.New("injected acquisition failure")
	for _, owner := range []string{"A", "B", "C"} {
		for _, phase := range []string{"Init", "Start"} {
			for point := range 2 {
				for _, kind := range []string{"error", "panic", "cancel"} {
					t.Run(fmt.Sprintf("%s/%s/%d/%s", owner, phase, point, kind), func(t *testing.T) {
						ctx, cancel := context.WithCancelCause(t.Context())
						defer cancel(nil)
						var events trace
						step := func(id, stage string) host.Step {
							return func(ctx context.Context, r host.ResourceScope, _ host.TaskScope) error {
								events.add(stage + " " + id)
								for i := range 2 {
									name := fmt.Sprintf("%s.%d", stage, i)
									label := id + "/" + name
									if err := r.Defer(name, func(ctx context.Context) error {
										if err := ctx.Err(); err != nil {
											return fmt.Errorf("rollback lost its independent budget: %w", err)
										}
										events.add("close " + label)
										return nil
									}); err != nil {
										return err
									}
									if id == owner && stage == phase && i == point {
										switch kind {
										case "error":
											return boom
										case "panic":
											panic("private diagnostic detail")
										case "cancel":
											cancel(boom)
											return nil
										}
									}
								}
								return nil
							}
						}
						plan := host.Plan{Edges: []host.Edge{{From: "A", To: "B", Reason: "requires:input"}, {From: "B", To: "C", Reason: "after"}}}
						for _, id := range []string{"C", "B", "A"} {
							plan.Units = append(plan.Units, host.Unit{ID: id, Init: step(id, "Init"), Start: step(id, "Start"), Quiesce: func(context.Context) error { events.add("quiesce " + id); return nil }})
						}
						a := newApp(t, plan, host.Options{})
						err := a.Start(ctx)
						if err == nil || !strings.Contains(err.Error(), owner) || strings.Contains(err.Error(), "private diagnostic detail") {
							t.Fatalf("failure attribution: %v", err)
						}
						if kind != "panic" && !errors.Is(err, boom) {
							t.Fatalf("missing cause: %v", err)
						}
						var want, acquired, started []string
					outer:
						for _, stage := range []string{"Init", "Start"} {
							for _, id := range []string{"A", "B", "C"} {
								want = append(want, stage+" "+id)
								if stage == "Start" {
									started = append(started, id)
								}
								for i := range 2 {
									acquired = append(acquired, fmt.Sprintf("%s/%s.%d", id, stage, i))
									if stage == phase && id == owner && i == point {
										break outer
									}
								}
							}
						}
						slices.Reverse(started)
						for _, id := range started {
							want = append(want, "quiesce "+id)
						}
						slices.Reverse(acquired)
						for _, id := range acquired {
							want = append(want, "close "+id)
						}
						if got := events.all(); !slices.Equal(got, want) {
							t.Fatalf("got %v want %v", got, want)
						}
						if a.Ready() || a.State() != "Stopped" || len(a.Resources()) != len(acquired) {
							t.Fatalf("invalid rollback: %s %v", a.State(), a.Resources())
						}
						for i, r := range a.Resources() {
							if r.Sequence != i+1 || r.Status != "released" || r.Node == "" || r.Phase == "" {
								t.Fatal(r)
							}
						}
						if a.Stop(t.Context()) != err || a.Start(t.Context()) == nil {
							t.Fatal("rollback was not final and reusable by Stop")
						}
						t.Logf("injection=%s ready=%t active=%d ledger=%+v observed=%v", kind, a.Ready(), len(a.ActiveTasks()), a.Resources(), events.all())
					})
				}
			}
		}
	}
}

func TestConcurrentStopAndSnapshots(t *testing.T) {
	closeErr := errors.New("release failed")
	var events trace
	var scope host.ResourceScope
	var captured host.TaskScope
	entered, release := make(chan struct{}), make(chan struct{})
	a := newApp(t, host.Plan{Units: []host.Unit{{ID: "app", Start: func(_ context.Context, r host.ResourceScope, s host.TaskScope) error {
		scope = r
		captured = s
		if e := r.Defer("first", func(context.Context) error { events.add("first"); return closeErr }); e != nil {
			return e
		}
		if e := r.Defer("second", func(context.Context) error { events.add("second"); panic("secret") }); e != nil {
			return e
		}
		if r.Defer("first", func(context.Context) error { return nil }) == nil || r.Defer("nil", nil) == nil {
			return errors.New("invalid resource accepted")
		}
		return nil
	}, Quiesce: func(context.Context) error { close(entered); <-release; return nil }}}}, host.Options{})
	if e := a.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	if !a.Ready() {
		t.Fatal(a.State())
	}
	if scope.Defer("late", func(context.Context) error { return nil }) == nil {
		t.Fatal("stale scope used")
	}
	snap := a.Snapshot()
	snap[0].State = "changed"
	if a.Snapshot()[0].State != "Ready" {
		t.Fatal("mutable snapshot")
	}
	out := make(chan error, 6)
	for range 6 {
		go func() { out <- a.Stop(t.Context()) }()
	}
	requireWithin(t, entered)
	if a.Ready() || captured.Go("late", false, func(context.Context) error { return nil }) == nil {
		t.Fatal("admitted work while quiescing")
	}
	close(release)
	first := requireWithin(t, out)
	if !errors.Is(first, closeErr) || !strings.Contains(first.Error(), "panic") || strings.Contains(first.Error(), "secret") {
		t.Fatal(first)
	}
	for range 5 {
		if got := requireWithin(t, out); got != first {
			t.Fatalf("stop results differ: %v / %v", first, got)
		}
	}
	if got := events.all(); !slices.Equal(got, []string{"second", "first"}) {
		t.Fatal(got)
	}
}

func TestStartupStopDoesNotHoldStateLock(t *testing.T) {
	entered := make(chan struct{})
	var a *host.App
	a = newApp(t, host.Plan{Units: []host.Unit{{ID: "loader", Init: func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		_ = a.Snapshot()
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}}}}, host.Options{})
	completed := make(chan error, 1)
	go func() { completed <- a.Start(t.Context()) }()
	requireWithin(t, entered)
	if err := a.Stop(t.Context()); err == nil {
		t.Fatal("interrupted startup reported success")
	}
	if err := requireWithin(t, completed); err == nil || !strings.Contains(err.Error(), "loader") {
		t.Fatal(err)
	}
}

func TestTimedOutCloserRetainsPrerequisitesAndReleasesUnrelatedNode(t *testing.T) {
	unblock, ended := make(chan struct{}), make(chan struct{})
	var events trace
	p := host.Plan{Edges: []host.Edge{{From: "A", To: "B", Reason: "resource"}}}
	for _, id := range []string{"0", "A", "B"} {
		p.Units = append(p.Units, host.Unit{ID: id, Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
			return r.Defer("one", func(context.Context) error {
				events.add(id)
				if id == "B" {
					<-unblock
					close(ended)
				}
				return nil
			})
		}})
	}
	a := newApp(t, p, host.Options{CallbackTimeout: 20 * time.Millisecond, ShutdownTimeout: 2 * time.Second})
	if err := a.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	err := a.Stop(t.Context())
	close(unblock)
	requireWithin(t, ended)
	if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(events.all(), []string{"B", "0"}) {
		t.Fatalf("release order %v err %v", events.all(), err)
	}
	rs := a.Resources()
	if rs[0].Status != "released" || rs[1].Status != "retained" || rs[2].Status != "outstanding" {
		t.Fatal(rs)
	}
	t.Logf("ready=%t active=%d ledger=%+v observed=%v", a.Ready(), len(a.ActiveTasks()), rs, events.all())
}

func TestStopBeforeStart(t *testing.T) {
	a := newApp(t, host.Plan{}, host.Options{})
	if a.Stop(t.Context()) != nil || a.Start(t.Context()) == nil || a.Wait(t.Context()) != nil {
		t.Fatal("bad stopped state")
	}
}

func TestQuiesceFailureKeepsPrerequisitesAndStillQuiescesAllEntrypoints(t *testing.T) {
	var events trace
	busy := errors.New("accepted work has not drained")
	plan := host.Plan{Edges: []host.Edge{{From: "a", To: "b", Reason: "required"}}}
	for _, id := range []string{"a", "b", "c"} {
		plan.Units = append(plan.Units, host.Unit{
			ID: id,
			Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
				return resources.Defer("one", func(context.Context) error {
					events.add("close " + id)
					return nil
				})
			},
			Quiesce: func(context.Context) error {
				events.add("quiesce " + id)
				if id == "b" {
					return busy
				}
				return nil
			},
		})
	}
	app := newApp(t, plan, host.Options{})
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	err := app.Stop(t.Context())
	want := []string{"quiesce c", "quiesce b", "quiesce a", "close c"}
	if !errors.Is(err, busy) || !slices.Equal(events.all(), want) {
		t.Fatal(err, events.all())
	}
	rs := app.Resources()
	if rs[0].Status != "retained" || rs[1].Status != "retained" || rs[2].Status != "released" {
		t.Fatal(rs)
	}
	t.Logf("ready=%t active=%d ledger=%+v observed=%v", app.Ready(), len(app.ActiveTasks()), rs, events.all())
}
