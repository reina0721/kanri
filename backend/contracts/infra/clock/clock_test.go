package clock_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

type instant struct{ at time.Time }

func (i instant) Now() time.Time { return i.at }

type waitFunc func(context.Context, time.Duration) error

func (f waitFunc) Wait(ctx context.Context, d time.Duration) error { return f(ctx, d) }

func TestClockKeepsInjectedWallTimeAndOnlyWaitsOnActiveContext(t *testing.T) {
	zone := time.FixedZone("fixture", -4*60*60)
	want := time.Date(2026, 8, 1, 23, 59, 59, 42, zone)
	if got := clock.Now(instant{want}); got != want {
		t.Fatal("source time or location changed", got)
	}
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		if got := clock.Now(nil); got != now {
			t.Fatal("unbound source did not use system time")
		}
		if err := clock.Wait(t.Context(), nil, time.Hour); err != nil || time.Since(now) != time.Hour {
			t.Fatal("unbound timer", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		completed := make(chan error, 1)
		go func() { completed <- clock.Wait(ctx, nil, 24*time.Hour) }()
		synctest.Wait()
		cancel()
		if err := <-completed; !errors.Is(err, context.Canceled) || time.Since(now) != time.Hour {
			t.Fatal("cancellation did not interrupt active timer", err)
		}
		calls := 0
		marker := errors.New("wait failed")
		w := waitFunc(func(received context.Context, d time.Duration) error {
			calls++
			if received != t.Context() || d != time.Second {
				t.Fatal("waiter inputs changed")
			}
			return marker
		})
		if err := clock.Wait(ctx, w, time.Second); err != context.Canceled || calls != 0 {
			t.Fatal("canceled call reached provider")
		}
		if err := clock.Wait(t.Context(), w, time.Second); err != marker || calls != 1 {
			t.Fatal("waiter failure or call count changed")
		}
	})
}
