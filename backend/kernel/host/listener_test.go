package host_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestAcquiredListenerRollsBackAndUnexpectedAcceptFailureStopsHost(t *testing.T) {
	for _, stage := range []string{"Start", "Serve"} {
		t.Run(stage, func(t *testing.T) {
			opened := errors.New("injected after listen")
			var listener *net.TCPListener
			var closed atomic.Int32
			var acceptErr error
			plan := host.Plan{
				Units: []host.Unit{{ID: "A"}, {ID: "B"}, {ID: "C", Start: func(ctx context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
					local, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
					if err != nil {
						return err
					}
					if err := resources.Defer("listener", func(context.Context) error {
						closed.Add(1)
						return local.Close()
					}); err != nil {
						return errors.Join(err, local.Close())
					}
					listener = local
					if stage == "Start" {
						return opened
					}
					return tasks.Go("accept", true, func(context.Context) error {
						conn, err := local.Accept()
						if err == nil {
							return conn.Close()
						}
						acceptErr = err
						return err
					})
				}}},
				Edges: []host.Edge{{From: "A", To: "B", Reason: "input"}, {From: "B", To: "C", Reason: "ready"}},
			}
			app := newApp(t, plan, host.Options{})
			err := app.Start(t.Context())
			if stage == "Start" {
				if !errors.Is(err, opened) {
					t.Fatalf("lost post-listen failure: %v", err)
				}
			} else {
				if err != nil || !app.Ready() {
					t.Fatalf("accept loop did not start: %v", err)
				}
				if err := listener.SetDeadline(time.Now()); err != nil {
					t.Fatal(err)
				}
				requireWithin(t, app.Done())
				err = app.Wait(t.Context())
				if acceptErr == nil || !errors.Is(err, acceptErr) || !strings.Contains(err.Error(), "node C task accept") {
					t.Fatal(err)
				}
			}
			if app.Ready() || app.State() != "Stopped" || closed.Load() != 1 {
				t.Fatal(app.State(), closed.Load())
			}
			reopened, err := net.Listen("tcp4", listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := reopened.Close(); err != nil {
				t.Fatal(err)
			}
			t.Logf("state=%s ready=%t closes=%d active=%d ledger=%+v", app.State(), app.Ready(), closed.Load(), len(app.ActiveTasks()), app.Resources())
		})
	}
}
