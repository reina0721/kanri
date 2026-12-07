package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestLastStartCanceledAndStopErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	closeErr := errors.New("close failed")
	released := make(chan struct{})
	app := newApp(t, host.Plan{Units: []host.Unit{{ID: "entry", Start: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
		if err := r.Defer("entrypoint", func(cleanup context.Context) error {
			if err := cleanup.Err(); err != nil {
				return err
			}
			close(released)
			return closeErr
		}); err != nil {
			return err
		}
		cancel()
		return nil
	}}}}, host.Options{})
	err := app.Start(ctx)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) {
		t.Fatalf("missing cancellation or close failure: %v", err)
	}
	requireWithin(t, released)
	if app.Start(t.Context()) == nil {
		t.Fatal("restarted canceled host")
	}
}

func TestQuiesceAndReleasePanicsNameTheNodeAndRecover(t *testing.T) {
	for _, point := range []string{"quiesce", "release"} {
		t.Run(point, func(t *testing.T) {
			closed := make(chan struct{})
			store := host.Unit{ID: "store", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
				return r.Defer("connection", func(context.Context) error { close(closed); return nil })
			}}
			unit := host.Unit{ID: "listener", Start: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
				return r.Defer("listener", func(context.Context) error {
					if point == "release" {
						panic("private diagnostic")
					}
					return nil
				})
			}, Quiesce: func(context.Context) error {
				if point == "quiesce" {
					panic("private diagnostic")
				}
				return nil
			}}
			app := newApp(t, host.Plan{Units: []host.Unit{store, unit}}, host.Options{Owners: map[string]string{"listener": "slice"}})
			if err := app.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			err := app.Stop(t.Context())
			if err == nil || !strings.Contains(err.Error(), "panic") || !strings.Contains(err.Error(), "slice") || !strings.Contains(err.Error(), "listener") || strings.Contains(err.Error(), "private diagnostic") {
				t.Fatalf("lost failure attribution or exposed panic: %v", err)
			}
			requireWithin(t, closed)
		})
	}
}
