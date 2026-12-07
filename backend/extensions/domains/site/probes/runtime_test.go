package probes

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type configValues map[string]string

func (v configValues) Lookup(k string) (string, bool) { s, ok := v[k]; return s, ok }

func TestRequiredPrimaryAndPrivateReadinessPolicy(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		want       bool
	}{{"OTHER", "true", false}, {"PROBES_REQUIRE_HOST_READY", "false", false}, {"PROBES_REQUIRE_HOST_READY", "true", true}} {
		got, err := Load(t.Context(), configValues{tc.key: tc.value})
		if err != nil || got.RequireHostReady != tc.want {
			t.Fatal(got, err)
		}
	}
	_, err := Load(t.Context(), configValues{"PROBES_REQUIRE_HOST_READY": "private input"})
	var field *config.FieldError
	if !errors.As(err, &field) || field.Field != "PROBES_REQUIRE_HOST_READY" || err.Error() != "invalid configuration field PROBES_REQUIRE_HOST_READY" {
		t.Fatal(err)
	}
	c := NewChecks()
	calls := 0
	check := func(context.Context) error { calls++; return nil }
	if err := RequireWriter(WriterInputs{Probes: c}); err == nil {
		t.Fatal("missing writable store accepted")
	}
	if err := RequireWriter(WriterInputs{Probes: c, Writable: check}); err != nil {
		t.Fatal(err)
	}
	if err := RequireWriter(WriterInputs{Probes: c, Writable: check}); err == nil || calls != 0 {
		t.Fatal("duplicated primary or performed I/O during registration")
	}
	if err := c.check(t.Context()); err != nil || calls != 1 {
		t.Fatal("primary count", calls, err)
	}
}

type units []host.Unit

func (us *units) Add(u host.Unit) error { *us = append(*us, u); return nil }

type observed struct {
	telemetry.Observer
	samples []telemetry.Sample
}

func (o *observed) Record(_ context.Context, s telemetry.Sample) { o.samples = append(o.samples, s) }

func serve(ctx context.Context, routes recorder, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	routes["GET "+path].Handle.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", path, nil))
	return w
}
func assertWire(t *testing.T, w *httptest.ResponseRecorder, path string, status int) {
	t.Helper()
	want := "{\"status\":\"ready\"}"
	cache := "no-store"
	if path == "/healthz" {
		want = "{\"status\":\"ok\"}"
		cache = ""
	}
	if status == 503 {
		want = "{\"status\":\"unavailable\"}"
	}
	if w.Code != status || w.Body.String() != want || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != cache {
		t.Fatal("wire changed", w.Code, w.Body.String(), w.Header())
	}
}

func TestHostReadinessAcrossActualPhases(t *testing.T) {
	for _, strict := range []bool{false, true} {
		name := "shadow"
		if strict {
			name = "strict"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				routes := recorder{}
				state := new(observed)
				checks := NewChecks()
				var down atomic.Bool
				var pings atomic.Int64
				if err := RequireWriter(WriterInputs{
					Probes: checks,
					Writable: func(ctx context.Context) error {
						pings.Add(1)
						deadline, ok := ctx.Deadline()
						if !ok || time.Until(deadline) > 2*time.Second || time.Until(deadline) <= 0 {
							t.Error("lost dependency deadline")
						}
						if down.Load() {
							return errors.New("private cause")
						}
						return nil
					},
				}); err != nil {
					t.Fatal(err)
				}
				var us units
				if err := Bind(&us, Settings{RequireHostReady: strict}, routes, checks, state); err != nil {
					t.Fatal(err)
				}
				if err := us[0].Init(t.Context(), nil, nil); err == nil {
					t.Fatal("accepted foreign host scope")
				}
				initGate, startGate, stopGate := make(chan struct{}), make(chan struct{}), make(chan struct{})
				degrade, fatal := make(chan struct{}), make(chan struct{})
				us = append(us, host.Unit{ID: "phase", Init: func(context.Context, host.ResourceScope, host.TaskScope) error { <-initGate; return nil },
					Start: func(_ context.Context, _ host.ResourceScope, workers host.TaskScope) error {
						if err := workers.Go("optional", false, func(context.Context) error { <-degrade; return errors.New("optional exited") }); err != nil {
							return err
						}
						if err := workers.Go("critical", true, func(context.Context) error { <-fatal; return errors.New("critical exited") }); err != nil {
							return err
						}
						<-startGate
						return nil
					}, Quiesce: func(context.Context) error { <-stopGate; return nil }})
				app, err := host.New(host.Plan{Units: us, Edges: []host.Edge{{From: "domains.probes.http", To: "phase", Reason: "stage fixture"}}}, host.Options{})
				if err != nil {
					t.Fatal(err)
				}
				check := func(status int, outcome string, delta int64) {
					t.Helper()
					before := pings.Load()
					events := len(state.samples)
					assertWire(t, serve(t.Context(), routes, "/healthz"), "/healthz", 200)
					if pings.Load() != before || len(state.samples) != events {
						t.Fatal("liveness touched dependencies")
					}
					assertWire(t, serve(t.Context(), routes, "/readyz"), "/readyz", status)
					if len(state.samples) != events+1 || pings.Load()-before != delta {
						t.Fatal("unexpected ping or sample count", state.samples, pings.Load()-before)
					}
					got := state.samples[events]
					if got.Signal != "readiness.compare" || got.Operation != "check" || got.Outcome != outcome || got.Duration < 0 {
						t.Fatal(got)
					}
				}
				started := make(chan error, 1)
				go func() { started <- app.Start(t.Context()) }()
				synctest.Wait()
				if app.State() != "Initializing" {
					t.Fatal(app.State())
				}
				if strict {
					check(503, "skipped_host_unready", 0)
				}
				close(initGate)
				synctest.Wait()
				if app.State() != "Starting" {
					t.Fatal(app.State())
				}
				if strict {
					check(503, "skipped_host_unready", 0)
				} else {
					check(200, "dependencies_only", 1)
					down.Store(true)
					check(503, "neither_ready", 1)
					down.Store(false)
				}
				close(startGate)
				if err := <-started; err != nil {
					t.Fatal(err)
				}
				check(200, "both_ready", 1)
				down.Store(true)
				check(503, "host_only", 1)
				down.Store(false)
				close(degrade)
				synctest.Wait()
				if app.State() != "Degraded" {
					t.Fatal(app.State())
				}
				check(200, "both_ready", 1)
				close(fatal)
				synctest.Wait()
				if app.State() != "Quiescing" {
					t.Fatal(app.State())
				}
				if strict {
					check(503, "skipped_host_unready", 0)
				} else {
					check(200, "dependencies_only", 1)
				}
				close(stopGate)
				<-app.Done()
				if app.State() != "Stopped" {
					t.Fatal(app.State())
				}
				assertWire(t, serve(t.Context(), routes, "/healthz"), "/healthz", 200)
				assertWire(t, serve(t.Context(), routes, "/readyz"), "/readyz", 503)
			})
		})
	}
}

func runRoutes(t *testing.T, checks *Checks, strict bool) (recorder, *host.App) {
	t.Helper()
	routes := recorder{}
	var us units
	if err := Bind(&us, Settings{RequireHostReady: strict}, routes, checks, nil); err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: us}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return routes, app
}

func TestReadinessSharesOnlyLiveWorkAndBoundsEveryCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pings atomic.Int64
		block := make(chan struct{})
		checks := NewChecks()
		if err := RequireWriter(WriterInputs{
			Probes: checks,
			Writable: func(context.Context) error {
				n := pings.Add(1)
				if n == 1 {
					<-block
					return nil
				} // A non-cooperative adapter returns late success.
				return errors.New("latest primary unavailable")
			},
		}); err != nil {
			t.Fatal(err)
		}
		routes, app := runRoutes(t, checks, false)
		type reply chan *httptest.ResponseRecorder
		async := func(ctx context.Context) reply {
			done := make(reply, 1)
			go func() { done <- serve(ctx, routes, "/readyz") }()
			return done
		}
		lead := async(t.Context())
		waiterCtx, cancel := context.WithCancel(t.Context())
		short := async(waiterCtx)
		var waiters []reply
		for range 12 {
			waiters = append(waiters, async(t.Context()))
		}
		synctest.Wait()
		if pings.Load() != 1 {
			t.Fatal("concurrent checks", pings.Load())
		}
		cancel()
		assertWire(t, <-short, "/readyz", 503)
		select {
		case <-lead:
			t.Fatal("another waiter's cancellation ended the request")
		default:
		}

		// A second instance without Mongo has its own worker and empty probe set.
		independent, other := runRoutes(t, NewChecks(), true)
		assertWire(t, serve(t.Context(), independent, "/readyz"), "/readyz", 200)
		if err := other.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}

		time.Sleep(2 * time.Second)
		assertWire(t, <-lead, "/readyz", 503)
		for _, w := range waiters {
			assertWire(t, <-w, "/readyz", 503)
		}
		if pings.Load() != 1 {
			t.Fatal("expired callback started overlapping polls", pings.Load())
		}
		newRequest := async(t.Context())
		synctest.Wait()
		close(block)
		assertWire(t, <-newRequest, "/readyz", 503)
		if pings.Load() != 2 {
			t.Fatal("new request reused expired primary result", pings.Load())
		}
		if err := app.Stop(t.Context()); err != nil || len(app.ActiveTasks()) != 0 {
			t.Fatal(err, app.ActiveTasks())
		}
	})
}
