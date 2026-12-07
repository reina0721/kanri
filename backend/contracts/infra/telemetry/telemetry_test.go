package telemetry_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type spanKey struct{}
type recorder struct {
	ended []error
	count int64
	attr  telemetry.Attr
}

func (r *recorder) Start(ctx context.Context, name string) (context.Context, func(error)) {
	return context.WithValue(ctx, spanKey{}, name), func(err error) { r.ended = append(r.ended, err) }
}
func (r *recorder) Add(ctx context.Context, n int64, a ...telemetry.Attr) {
	if ctx.Value(spanKey{}) == "read" && len(a) == 1 {
		r.count += n
		r.attr = a[0]
	}
}
func TestTracePropagatesCancellationAndOwnedCounterLabels(t *testing.T) {
	r := &recorder{}
	var trace telemetry.Tracer = r
	var count telemetry.Counter = r
	root, cancel := context.WithCancel(t.Context())
	span, end := trace.Start(root, "read")
	count.Add(span, 1, telemetry.Attr{Name: "outcome", Value: "closed"})
	cancel()
	end(span.Err())
	if r.count != 1 || r.attr.Value != "closed" || len(r.ended) != 1 || !errors.Is(r.ended[0], context.Canceled) {
		t.Fatal(r)
	}
}
