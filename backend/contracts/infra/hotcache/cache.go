// Package hotcache defines an optional, bounded, instance-local L1 cache and
// singleflight contract. Implementations enforce strict entry (and optional byte)
// limits, isolate namespaces per consumer, and never retain unbounded state.
package hotcache

import (
	"context"
	"errors"
	"time"
)

// ErrInvalidSpec reports an invalid namespace specification (empty/illegal name,
// non-positive MaxEntries, or negative MaxBytes/MaxEntryBytes).
var ErrInvalidSpec = errors.New("hotcache: invalid namespace specification")

// Spec configures one isolated read-model cache namespace.
type Spec struct {
	// Name is a bounded metric identifier (lowercase ASCII letters, digits, '-' or '.').
	Name string
	// MaxEntries bounds the maximum cached entries in the namespace (required, > 0).
	MaxEntries int
	// MaxBytes optionally bounds the maximum estimated backing bytes in the namespace.
	// When 0 (the default), the namespace operates in pure entry-count mode without
	// requiring callers to estimate byte sizes or emitting synthetic byte eviction metrics.
	MaxBytes int64
	// DefaultTTL is the default entry lifetime. Non-positive disables caching
	// unless overridden per entry via Entry.TTL > 0, while still coalescing in-flight loads.
	DefaultTTL time.Duration
	// MaxEntryBytes optionally caps one entry's backing bytes when MaxBytes > 0
	// (defaults to MaxBytes/4, min 1) or when explicitly set > 0.
	MaxEntryBytes int64
	// Shards is retained as an optional compatibility hint and ignored by unified adaptive policies.
	Shards int
	// LoadTimeout bounds detached shared singleflight loads. Defaults to 5s.
	LoadTimeout time.Duration
}

// Entry carries one loaded value along with optional byte weight and optional TTL override.
type Entry struct {
	Value any
	// Bytes is consulted only when Spec.MaxBytes > 0 or Spec.MaxEntryBytes > 0.
	Bytes int64
	// TTL overrides Spec.DefaultTTL when > 0. A negative value bypasses caching
	// while still returning Value to waiting callers.
	TTL time.Duration
}

// Namespace is an isolated bounded L1 cache with singleflight coalescing.
type Namespace interface {
	GetOrLoad(ctx context.Context, key string, load func(context.Context) (Entry, error)) (any, error)
	Get(ctx context.Context, key string) (any, bool)
	Set(ctx context.Context, key string, entry Entry)
	Delete(key string)
	Purge()
}

// Factory opens isolated cache namespaces bound to the host's lifecycle, clock, and telemetry.
type Factory interface {
	Namespace(spec Spec) (Namespace, error)
}

// EpochGuard is an optional Namespace capability that exposes a monotonic
// invalidation epoch so batch loaders (Get + DB FindAll + Set) can avoid
// writing stale pre-invalidation snapshots back into L1 after concurrent
// Delete or Purge calls.
type EpochGuard interface {
	Epoch() uint64
	SetIfEpoch(ctx context.Context, key string, entry Entry, expectedEpoch uint64) bool
}

type freshReadKey struct{}

// WithFreshReads makes typed cache loads in this operation read their source directly.
// Nested providers receive the same context, including when a source returns an error.
func WithFreshReads(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshReadKey{}, true)
}

// IsFreshRead reports whether ctx requests bypassing instance-local L1 cache reads/writes.
func IsFreshRead(ctx context.Context) bool {
	return ctx != nil && ctx.Value(freshReadKey{}) == true
}

// Epoch returns the namespace's current invalidation epoch, or 0 if unsupported.
func Epoch(ns Namespace) uint64 {
	if ns == nil {
		return 0
	}
	if eg, ok := ns.(EpochGuard); ok {
		return eg.Epoch()
	}
	return 0
}

// SetIfEpoch writes entry into ns only when ctx does not request fresh reads and
// no invalidation (Delete or Purge) occurred since expectedEpoch was captured.
func SetIfEpoch(ctx context.Context, ns Namespace, key string, entry Entry, expectedEpoch uint64) bool {
	if ns == nil || IsFreshRead(ctx) {
		return false
	}
	if eg, ok := ns.(EpochGuard); ok {
		return eg.SetIfEpoch(ctx, key, entry, expectedEpoch)
	}
	ns.Set(ctx, key, entry)
	return true
}

// GetOrLoad fetches or coalesces a typed value using the namespace's DefaultTTL
// without requiring byte-size estimation. If ns is nil, load executes directly.
func GetOrLoad[T any](ctx context.Context, ns Namespace, key string, load func(context.Context) (T, error)) (T, error) {
	if ns == nil {
		return load(ctx)
	}
	return Load(ctx, ns, key, func(loadCtx context.Context) (T, int64, time.Duration, error) {
		v, err := load(loadCtx)
		if err != nil {
			var zero T
			return zero, 0, 0, err
		}
		return v, 0, 0, nil
	})
}

// GetOrLoadWithTTL fetches or coalesces a typed value with an explicit per-entry TTL
// (TTL == 0 uses Spec.DefaultTTL; TTL < 0 bypasses caching) without requiring byte-size estimation.
// If ns is nil, load executes directly.
func GetOrLoadWithTTL[T any](ctx context.Context, ns Namespace, key string, load func(context.Context) (T, time.Duration, error)) (T, error) {
	if ns == nil {
		v, _, err := load(ctx)
		return v, err
	}
	return Load(ctx, ns, key, func(loadCtx context.Context) (T, int64, time.Duration, error) {
		v, ttl, err := load(loadCtx)
		if err != nil {
			var zero T
			return zero, 0, ttl, err
		}
		return v, 0, ttl, nil
	})
}

// Load fetches or coalesces a typed value with explicit byte weight and TTL override.
// If ns is nil, load executes directly.
func Load[T any](ctx context.Context, ns Namespace, key string, load func(context.Context) (T, int64, time.Duration, error)) (T, error) {
	if ns == nil || ctx.Value(freshReadKey{}) == true {
		v, _, _, err := load(ctx)
		return v, err
	}
	raw, err := ns.GetOrLoad(ctx, key, func(loadCtx context.Context) (Entry, error) {
		v, size, ttl, err := load(loadCtx)
		if err != nil {
			return Entry{}, err
		}
		return Entry{Value: v, Bytes: size, TTL: ttl}, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	if raw == nil {
		var zero T
		return zero, nil
	}
	v, ok := raw.(T)
	if !ok {
		var zero T
		return zero, errors.New("hotcache: unexpected cached value type")
	}
	return v, nil
}
