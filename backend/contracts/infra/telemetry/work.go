package telemetry

import (
	"context"
	"time"
)

// RecordWork reports a bounded input-cost category. An optional observer is
// outside the validation and database contracts and cannot alter their results.
func RecordWork(ctx context.Context, observer Observer, operation, outcome string, duration time.Duration) {
	if observer == nil {
		return
	}
	defer func() { _ = recover() }()
	observer.Record(ctx, Sample{Signal: "input.work", Operation: operation, Outcome: outcome, Duration: duration})
}

// PageWindow describes the last position requested, without multiplying two
// potentially untrusted integers. Missing/disabled pagination has no bound.
func PageWindow(page, size, window int64) string {
	if page <= 0 || size <= 0 || window <= 0 {
		return "unknown"
	}
	if page > window/size {
		return "over"
	}
	return "within"
}

// RecordQueryWork compares completed work with the caller's deadline. A query
// error before the deadline or a missing deadline gives no measured verdict.
func RecordQueryWork(ctx context.Context, observer Observer, started time.Time, err error) {
	end := time.Now()
	outcome := "unknown"
	if deadline, ok := ctx.Deadline(); ok {
		if ctx.Err() == context.DeadlineExceeded || !end.Before(deadline) {
			outcome = "over"
		} else if err == nil {
			outcome = "within"
		}
	}
	RecordWork(ctx, observer, "query_pattern", outcome, end.Sub(started))
}
