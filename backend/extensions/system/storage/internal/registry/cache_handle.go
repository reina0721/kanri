package registry

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type cacheTrafficReporter interface {
	LiveTrafficStats() storage.LiveTrafficStats
}

// observedCacheStore wraps a physical cache.RemoteStore with lock-free atomic counters
// while preserving cache.Availability and cache.StatsProvider.
type observedCacheStore struct {
	inner     cache.RemoteStore
	readOps   atomic.Int64
	writeOps  atomic.Int64
	deleteOps atomic.Int64
	errOps    atomic.Int64
	ewmaNs    atomic.Int64
}

var (
	_ cache.RemoteStore    = (*observedCacheStore)(nil)
	_ cache.Availability   = (*observedCacheStore)(nil)
	_ cache.StatsProvider  = (*observedCacheStore)(nil)
	_ cacheTrafficReporter = (*observedCacheStore)(nil)
)

func wrapObservedCacheStore(s cache.RemoteStore) cache.RemoteStore {
	if s == nil {
		return nil
	}
	if _, ok := s.(*observedCacheStore); ok {
		return s
	}
	return &observedCacheStore{inner: s}
}

func (c *observedCacheStore) record(started time.Time, err error) {
	dur := time.Since(started).Nanoseconds()
	if dur < 0 {
		dur = 0
	}
	for {
		prev := c.ewmaNs.Load()
		var next int64
		if prev == 0 {
			next = dur
		} else {
			next = (prev*3 + dur) / 4
		}
		if c.ewmaNs.CompareAndSwap(prev, next) {
			break
		}
	}
	if err != nil {
		c.errOps.Add(1)
	}
}

func (c *observedCacheStore) LiveTrafficStats() storage.LiveTrafficStats {
	return storage.LiveTrafficStats{
		ReadOpsTotal:   c.readOps.Load(),
		WriteOpsTotal:  c.writeOps.Load(),
		DeleteOpsTotal: c.deleteOps.Load(),
		ErrorTotal:     c.errOps.Load(),
		EWMALatencyMs:  c.ewmaNs.Load() / int64(time.Millisecond),
	}
}

func (c *observedCacheStore) Enabled() bool { return cache.IsActive(c.inner) }

func (c *observedCacheStore) Stats(ctx context.Context) (cache.EngineStats, error) {
	if sp, ok := c.inner.(cache.StatsProvider); ok {
		return sp.Stats(ctx)
	}
	return cache.EngineStats{Supported: false}, nil
}

func (c *observedCacheStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	started := time.Now()
	v, ok, err := c.inner.Get(ctx, key)
	c.readOps.Add(1)
	c.record(started, err)
	return v, ok, err
}

func (c *observedCacheStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	started := time.Now()
	err := c.inner.Set(ctx, key, value, ttl)
	c.writeOps.Add(1)
	c.record(started, err)
	return err
}

func (c *observedCacheStore) Delete(ctx context.Context, keys ...string) error {
	started := time.Now()
	err := c.inner.Delete(ctx, keys...)
	c.deleteOps.Add(1)
	c.record(started, err)
	return err
}

type cacheRouteSlot struct {
	primaryID      string
	primary        cache.RemoteStore
	drainingID     string
	draining       cache.RemoteStore
	drainUntilNano int64
}

// cacheHandle routes one owner's cache operations with lock-free steady-state reads and
// optional dual-read fallback onto a draining store during a live cache node baton pass.
type cacheHandle struct {
	ownerID string
	slot    atomic.Pointer[cacheRouteSlot]
}

var (
	_ cache.RemoteStore  = (*cacheHandle)(nil)
	_ cache.Availability = (*cacheHandle)(nil)
)

func newCacheHandle(ownerID string) *cacheHandle {
	return &cacheHandle{ownerID: ownerID}
}

func (h *cacheHandle) swap(slot *cacheRouteSlot) {
	h.slot.Store(slot)
}

func (h *cacheHandle) Enabled() bool {
	s := h.slot.Load()
	return s != nil && s.primary != nil && cache.IsActive(s.primary)
}

func (h *cacheHandle) Get(ctx context.Context, key string) ([]byte, bool, error) {
	s := h.slot.Load()
	if s == nil || s.primary == nil {
		return nil, false, nil
	}
	val, hit, err := s.primary.Get(ctx, key)
	if hit || err != nil {
		return val, hit, err
	}
	if s.draining != nil && s.drainUntilNano > 0 && time.Now().UnixNano() < s.drainUntilNano {
		if oldVal, oldHit, oldErr := s.draining.Get(ctx, key); oldErr == nil && oldHit {
			return oldVal, true, nil
		}
	}
	return nil, false, nil
}

func (h *cacheHandle) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	s := h.slot.Load()
	if s == nil || s.primary == nil {
		return nil
	}
	return s.primary.Set(ctx, key, value, ttl)
}

func (h *cacheHandle) Delete(ctx context.Context, keys ...string) error {
	s := h.slot.Load()
	if s == nil || s.primary == nil {
		return nil
	}
	err := s.primary.Delete(ctx, keys...)
	if s.draining != nil && s.drainUntilNano > 0 && time.Now().UnixNano() < s.drainUntilNano {
		// Best-effort eviction on the draining cache so deleted keys cannot resurrect via dual-read.
		_ = s.draining.Delete(ctx, keys...)
	}
	return err
}
