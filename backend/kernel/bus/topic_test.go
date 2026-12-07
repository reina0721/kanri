package bus_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/bus"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func topic[T any](t *testing.T, copy func(T) T) *bus.Topic[T] {
	t.Helper()
	v, e := bus.NewTopic("sample", 1, copy)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func take[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("worker signal timed out")
		var zero T
		return zero
	}
}

func TestPartialReceiptsAndBoundedQueues(t *testing.T) {
	events := topic[int](t, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	fast := make(chan int, 5)
	slow := make(chan int, 3)
	if e := events.Subscribe(bus.Options{Owner: "a", ID: "slow", Capacity: 1, Workers: 1, Ordered: true}, func(_ context.Context, v int) error {
		if v == 1 {
			close(entered)
			<-release
		}
		slow <- v
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := events.Subscribe(bus.Options{Owner: "b", ID: "fast", Capacity: 1, Workers: 1}, func(_ context.Context, v int) error { fast <- v; return nil }); e != nil {
		t.Fatal(e)
	}
	if e := events.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e := events.Publish(t.Context(), 1); e != nil {
		t.Fatal(e)
	}
	take(t, entered)
	if take(t, fast) != 1 {
		t.Fatal("lost first")
	}
	if _, e := events.Publish(t.Context(), 2); e != nil {
		t.Fatal(e)
	}
	if take(t, fast) != 2 {
		t.Fatal("lost second")
	}
	receipt, e := events.Publish(t.Context(), 3)
	if !errors.Is(e, bus.ErrFull) || !slices.Equal(receipt.Deliveries, []bus.Outcome{{Subscriber: "a/slow", Result: "full"}, {Subscriber: "b/fast", Result: "accepted"}}) {
		t.Fatal(receipt, e)
	}
	close(release)
	if e := events.Drain(t.Context()); e != nil {
		t.Fatal(e)
	}
	if take(t, slow) != 1 || take(t, slow) != 2 || take(t, fast) != 3 {
		t.Fatal("broken ordering")
	}
	stats := events.Stats()
	if stats[0].Full != 1 || stats[0].Accepted != 2 || stats[1].Processed != 3 || stats[0].Health != "degraded" {
		t.Fatal(stats)
	}
}

func TestCopiedPayloadAndOperationOnly(t *testing.T) {
	type reqKey struct{}
	type rootKey struct{}
	if _, e := bus.NewTopic[[]int]("mutable", 1, nil); e == nil {
		t.Fatal("mutable payload accepted without copier")
	}
	events := topic(t, slices.Clone[[]int])
	release := make(chan struct{})
	out := make(chan int, 2)
	for _, id := range []string{"one", "two"} {
		if err := events.Subscribe(bus.Options{Owner: id, ID: "receive", Capacity: 1, Workers: 1}, func(ctx context.Context, v []int) error {
			<-release
			info, ok := operation.From(ctx)
			if !ok || info.Owner != id || info.Name != "sample" || info.CorrelationID != "op" || info.TraceLink != "link" || ctx.Value(reqKey{}) != nil || ctx.Value(rootKey{}) != "runtime" {
				out <- -1
				return nil
			}
			out <- v[0]
			v[0] = 8
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if e := events.Start(context.WithValue(t.Context(), rootKey{}, "runtime")); e != nil {
		t.Fatal(e)
	}
	publishing, cancel := context.WithCancel(context.WithValue(t.Context(), reqKey{}, "request"))
	ctx := operation.With(publishing, operation.Info{Owner: "sender", CorrelationID: "op", TraceLink: "link"})
	data := []int{5}
	if _, e := events.Publish(ctx, data); e != nil {
		t.Fatal(e)
	}
	cancel()
	data[0] = 7
	close(release)
	if e := events.Drain(t.Context()); e != nil {
		t.Fatal(e)
	}
	if take(t, out) != 5 || take(t, out) != 5 {
		t.Fatal("mutable value or request lifetime escaped")
	}
}

func TestDrainInterruptsContendingOffersAndReportsStuckConsumer(t *testing.T) {
	publishing := make(chan struct{}, 2)
	events := topic(t, func(v int) int {
		if v >= 3 {
			publishing <- struct{}{}
		}
		return v
	})
	entered, block := make(chan struct{}), make(chan struct{})
	if e := events.Subscribe(bus.Options{Owner: "owner", ID: "wait", Capacity: 1, Workers: 1, WaitForSpace: true}, func(_ context.Context, v int) error {
		if v == 1 {
			close(entered)
			<-block
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := events.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e := events.Publish(t.Context(), 1); e != nil {
		t.Fatal(e)
	}
	take(t, entered)
	if _, e := events.Publish(t.Context(), 2); e != nil {
		t.Fatal(e)
	}
	finished := make(chan error, 2)
	for i := range 2 {
		go func() { _, e := events.Publish(t.Context(), i+3); finished <- e }()
	}
	for range 2 {
		take(t, publishing)
	}
	until, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	err := events.Drain(until)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "owner/wait pending=2") {
		t.Fatal(err)
	}
	for range 2 {
		if e := take(t, finished); !errors.Is(e, bus.ErrStopped) {
			t.Fatal(e)
		}
	}
	receipt, e := events.Publish(t.Context(), 6)
	if !errors.Is(e, bus.ErrStopped) || receipt.Deliveries[0].Result != "stopped" {
		t.Fatal(receipt, e)
	}
	close(block)
	if e := events.Drain(t.Context()); e != err {
		t.Fatalf("lost timeout %v", e)
	}
	if s := events.Stats()[0]; s.Abandoned != 1 || s.Processed != 1 || s.Active != 0 {
		t.Fatal(s)
	}
}

func TestCriticalSubscriberFailureAndInstanceIsolation(t *testing.T) {
	a, b := topic[int](t, nil), topic[int](t, nil)
	opt := bus.Options{Owner: "fixture", ID: "sink", Capacity: 1, Workers: 1, Critical: true}
	signal := make(chan int, 1)
	if e := a.Subscribe(opt, func(context.Context, int) error { panic("private") }); e != nil {
		t.Fatal(e)
	}
	if e := b.Subscribe(opt, func(_ context.Context, v int) error { signal <- v; return nil }); e != nil {
		t.Fatal(e)
	}
	if e := a.Subscribe(opt, func(context.Context, int) error { return nil }); e == nil {
		t.Fatal("duplicate accepted")
	}
	if e := a.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e := b.Start(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e := a.Publish(t.Context(), 1); e != nil {
		t.Fatal(e)
	}
	timeout, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if e := a.Wait(timeout); e == nil || !strings.Contains(e.Error(), "fixture/sink") || strings.Contains(e.Error(), "private") {
		t.Fatal(e)
	}
	if _, e := b.Publish(t.Context(), 7); e != nil {
		t.Fatal(e)
	}
	if take(t, signal) != 7 {
		t.Fatal("instances crossed")
	}
	if e := a.Drain(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e := b.Drain(t.Context()); e != nil {
		t.Fatal(e)
	}
	if a.Stats()[0].Failed != 1 || b.Stats()[0].Failed != 0 {
		t.Fatal(a.Stats(), b.Stats())
	}
}

func TestSubscriptionValidationAndSealing(t *testing.T) {
	events := topic[int](t, nil)
	fn := func(context.Context, int) error { return nil }
	for _, o := range []bus.Options{{}, {Owner: "o", ID: "s", Capacity: 1}, {Owner: "o", ID: "s", Workers: 1}, {Owner: "o", ID: "s", Workers: 2, Capacity: 1, Ordered: true}} {
		if e := events.Subscribe(o, fn); e == nil {
			t.Fatal(o)
		}
	}
	if e := events.Drain(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e := events.Start(t.Context()); e == nil {
		t.Fatal("reopened topic")
	}
	if e := events.Subscribe(bus.Options{Owner: "x", ID: "y", Capacity: 1, Workers: 1}, fn); e == nil {
		t.Fatal("late subscription")
	}
}

func TestCriticalBackpressureDeadline(t *testing.T) {
	events := topic[int](t, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	err := events.Subscribe(bus.Options{Owner: "required", ID: "sink", Capacity: 1, Workers: 1, Critical: true, WaitForSpace: true}, func(_ context.Context, v int) error {
		if v == 1 {
			close(entered)
			<-release
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := events.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := events.Publish(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	take(t, entered)
	if _, err := events.Publish(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	receipt, err := events.Publish(ctx, 3)
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, bus.ErrFull) || receipt.Deliveries[0].Result != "full" {
		t.Fatal(receipt, err)
	}
	if err := events.Wait(t.Context()); !errors.Is(err, bus.ErrFull) {
		t.Fatal(err)
	}
	close(release)
	if err := events.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := events.Stats()[0]; s.Full != 1 || s.Accepted != 2 || s.Processed != 2 {
		t.Fatal(s)
	}
}

func TestDrainWithPublisherCopyInProgress(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	events := topic(t, func(v []int) []int { close(entered); <-release; return slices.Clone(v) })
	if err := events.Subscribe(bus.Options{Owner: "owner", ID: "copy", Capacity: 1, Workers: 1}, func(context.Context, []int) error {
		t.Error("delivered after drain sealed the queue")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := events.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := events.Publish(t.Context(), []int{1})
		result <- err
	}()
	take(t, entered)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := events.Drain(ctx)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "publishing=1") {
		t.Fatal(err)
	}
	close(release)
	if err := take(t, result); !errors.Is(err, bus.ErrStopped) {
		t.Fatal(err)
	}
	if e := events.Drain(t.Context()); e != err || events.Stats()[0].Accepted != 0 {
		t.Fatal(e, events.Stats())
	}
}

func TestFailedCopyRejectsDeliveryBeforeItIsCounted(t *testing.T) {
	events := topic(t, func([]int) []int { panic("sensitive payload") })
	opts := bus.Options{Owner: "input", ID: "copy", Workers: 1, Capacity: 1, Critical: true}
	if err := events.Subscribe(opts, func(context.Context, []int) error { t.Error("received rejected payload"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := events.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	receipt, err := events.Publish(t.Context(), []int{1})
	if err == nil || strings.Contains(err.Error(), "sensitive payload") || receipt.Deliveries[0].Result != "stopped" {
		t.Fatal(receipt, err)
	}
	if err := events.Wait(t.Context()); err == nil {
		t.Fatal("critical copy failure was lost")
	}
	if err := events.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := events.Stats()[0]; s.Accepted != 0 || s.Failed != 0 || s.Rejected != 1 {
		t.Fatal(s)
	}
}
