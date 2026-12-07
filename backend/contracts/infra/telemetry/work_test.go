package telemetry

import (
	"context"
	"math"
	"testing"
	"time"
)

type testWorkObserver struct {
	Observer
	sample        Sample
	panicOnRecord bool
}

func (o *testWorkObserver) Record(_ context.Context, s Sample) {
	o.sample = s
	if o.panicOnRecord {
		panic("synthetic observer unavailable")
	}
}
func TestWorkWindowAndCompletedQueryBudget(t *testing.T) {
	for _, tc := range []struct {
		p, n int64
		want string
	}{{1, 100, "within"}, {10, 10, "within"}, {11, 10, "over"}, {0, 100, "unknown"}, {1, 0, "unknown"}, {math.MaxInt64, math.MaxInt64, "over"}} {
		if got := PageWindow(tc.p, tc.n, 100); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	o := &testWorkObserver{panicOnRecord: true}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	past, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	for _, tc := range []struct {
		ctx  context.Context
		err  error
		want string
	}{{context.Background(), nil, "unknown"}, {ctx, nil, "within"}, {ctx, context.Canceled, "unknown"}, {past, context.DeadlineExceeded, "over"}} {
		RecordQueryWork(tc.ctx, o, time.Now().Add(-time.Millisecond), tc.err)
		if s := o.sample; s.Signal != "input.work" || s.Operation != "query_pattern" || s.Outcome != tc.want || s.Duration < time.Millisecond {
			t.Fatal(s)
		}
	}
}
