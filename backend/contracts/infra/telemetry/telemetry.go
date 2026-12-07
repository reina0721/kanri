// Package telemetry declares optional observation facets. Exporters own their
// resources and backend-specific lifecycles.
package telemetry

import (
	"context"
	"errors"
	"time"
)

type Attr struct{ Name, Value string }
type Tracer interface {
	Start(context.Context, string) (context.Context, func(error))
}
type Counter interface {
	Add(context.Context, int64, ...Attr)
}

// ReadCacheRegistrar binds one bounded read-model cache name for cache telemetry.
type ReadCacheRegistrar interface {
	RegisterReadCache(name string) error
}

// ErrRoutineProbe lets the trace adapter omit successful periodic health checks.
var ErrRoutineProbe = errors.New("routine probe completed")

// Sample describes one completed operation. Callers supply fixed categories,
// never request paths, database documents, remote addresses or error messages.
type Sample struct {
	Signal, Operation, Outcome string
	Duration                   time.Duration
}

// Observer is the optional per-instance observation capability. Extract accepts
// the socket peer and W3C traceparent. Inject returns only a traceparent for a
// permitted origin. No carrier or configuration is retained by the caller.
type Observer interface {
	Tracer
	Record(context.Context, Sample)
	Active(context.Context, string, int64)
	Extract(ctx context.Context, peer, traceparent string) context.Context
	Inject(ctx context.Context, origin string) string
}
