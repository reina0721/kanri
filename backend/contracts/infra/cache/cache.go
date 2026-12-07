// Package cache defines vendor-neutral remote L2 cache and coordinated L1+L2
// tiered cache contracts for multi-replica deployments.
package cache

import (
	"context"
	"time"
)

// RemoteStore is an optional cross-replica L2 key-value cache ("cache.remote@1").
type RemoteStore interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
}

// TieredNamespace combines local L1 caching with optional remote L2 caching
// and cross-node invalidation.
type TieredNamespace interface {
	GetOrLoad(ctx context.Context, key string, load func(context.Context) ([]byte, time.Duration, error)) ([]byte, error)
	Invalidate(ctx context.Context, keys ...string) error
}

// TieredFactory constructs isolated L1+L2 namespaces ("cache.tiered@1").
type TieredFactory interface {
	Namespace(name string, maxEntries int, defaultTTL time.Duration) (TieredNamespace, error)
}

// Router resolves the active remote L2 cache bound to a given owner ("cache.router@1").
type Router interface {
	For(ownerID string) RemoteStore
}
