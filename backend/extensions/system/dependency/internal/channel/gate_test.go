package channel

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestLateFinishCannotReleaseAReusedPermitOrTripItsBreaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New("smtp", Policy{MaxInFlight: 1, Timeout: time.Second, Failures: 1, OpenFor: time.Minute}, nil)
		first, finish, err := g.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		<-first.Done()
		finish(false) // SMTP DATA was accepted; QUIT exceeded the channel budget.
		current, release, err := g.Begin(t.Context())
		if err != nil {
			t.Fatal("confirmed success opened circuit")
		}
		var group sync.WaitGroup
		for range 32 {
			group.Go(func() { finish(true) })
		}
		group.Wait()
		if _, f, e := g.Begin(t.Context()); e != errLimited || f != nil {
			t.Fatal("stale finish released the next caller's permit")
		}
		if current.Err() != nil {
			t.Fatal("stale finish canceled a different operation")
		}
		release(true) // an actual upstream failure opens the configured circuit
		if _, _, e := g.Begin(t.Context()); e != errOpen {
			t.Fatal("actual upstream failure not accounted")
		}
		time.Sleep(time.Minute + time.Nanosecond)
		probe, done, e := g.Begin(t.Context())
		if e != nil || probe.Err() != nil {
			t.Fatal("probe not admitted")
		}
		done(false)
		_, ok, e := g.Begin(context.Background())
		if e != nil {
			t.Fatal("successful probe did not close breaker")
		}
		ok(false)
	})
}
