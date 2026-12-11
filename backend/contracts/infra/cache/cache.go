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

// Availability is an optional interface implemented by RemoteStore adapters
// (such as in-process memory stubs or role facades) to report whether a real
// distributed remote cache backend is currently active.
type Availability interface {
	Enabled() bool
}

// IsActive reports whether s is non-nil and backed by an enabled remote cache.
func IsActive(s RemoteStore) bool {
	if s == nil {
		return false
	}
	if av, ok := s.(Availability); ok {
		return av.Enabled()
	}
	return true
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

// EngineStats summarizes live memory and hit-rate metrics for a cache backend.
type EngineStats struct {
	Driver           string `json:"driver"`
	UsedMemoryBytes  int64  `json:"usedMemoryBytes,omitempty"`
	MaxMemoryBytes   int64  `json:"maxMemoryBytes,omitempty"`
	KeyCount         int64  `json:"keyCount,omitempty"`
	Hits             int64  `json:"hits,omitempty"`
	Misses           int64  `json:"misses,omitempty"`
	Evictions        int64  `json:"evictions,omitempty"`
	ConnectedClients int    `json:"connectedClients,omitempty"`
	Supported        bool   `json:"supported"`
}

// StatsProvider is an optional interface implemented by cache backends to expose telemetry.
type StatsProvider interface {
	Stats(ctx context.Context) (EngineStats, error)
}

// Router resolves the active remote L2 cache bound to a given owner ("cache.router@1").
type Router interface {
	For(ownerID string) RemoteStore
}
