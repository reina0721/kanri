package blobs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/maypok86/otter/v2"
)

type CachedObject struct {
	Data        []byte
	ContentType string
	ETag        string
}

// CASReadCache provides a bounded, cost-weighted W-TinyLFU read-through cache for immutable
// SHA-256 content-addressed objects fetched from remote object stores (e.g. S3/R2/MinIO).
// Concurrent misses for the same key coalesce inside otter's built-in singleflight loader.
type CASReadCache struct {
	mu           sync.RWMutex
	maxBytes     uint64
	maxObjectB   int64
	cache        *otter.Cache[string, CachedObject]
}

func NewCASReadCache(maxMB int, maxObjectKB int) *CASReadCache {
	c := &CASReadCache{}
	c.Reconfigure(maxMB, maxObjectKB)
	return c
}

func (c *CASReadCache) Reconfigure(maxMB int, maxObjectKB int) {
	if c == nil {
		return
	}
	var wantMaxBytes uint64
	if maxMB > 0 {
		wantMaxBytes = uint64(maxMB) << 20
	}
	wantObjBytes := int64(maxObjectKB) << 10
	if wantObjBytes <= 0 {
		wantObjBytes = int64(DefaultCASReadCacheMaxObjectKB) << 10
	}

	c.mu.RLock()
	same := c.maxBytes == wantMaxBytes && c.maxObjectB == wantObjBytes && ((wantMaxBytes == 0) == (c.cache == nil))
	c.mu.RUnlock()
	if same {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maxBytes == wantMaxBytes && c.maxObjectB == wantObjBytes && ((wantMaxBytes == 0) == (c.cache == nil)) {
		return
	}
	c.maxBytes = wantMaxBytes
	c.maxObjectB = wantObjBytes
	if wantMaxBytes == 0 {
		c.cache = nil
		return
	}
	cache, err := otter.New(&otter.Options[string, CachedObject]{
		MaximumWeight: wantMaxBytes,
		Weigher: func(_ string, v CachedObject) uint32 {
			n := len(v.Data)
			if n <= 0 {
				return 1
			}
			if n > int(^uint32(0)) {
				return ^uint32(0)
			}
			return uint32(n)
		},
		ExpiryCalculator: otter.ExpiryAccessing[string, CachedObject](30 * time.Minute),
	})
	if err != nil {
		c.cache = nil
		return
	}
	c.cache = cache
}

func (c *CASReadCache) MaxObjectBytes() int64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.cache == nil {
		return 0
	}
	return c.maxObjectB
}

func (c *CASReadCache) GetOrLoad(ctx context.Context, key string, loader func(context.Context) (CachedObject, error)) (CachedObject, bool, error) {
	if c == nil {
		return CachedObject{}, false, nil
	}
	c.mu.RLock()
	cache := c.cache
	maxObj := c.maxObjectB
	c.mu.RUnlock()
	if cache == nil {
		return CachedObject{}, false, nil
	}
	if existing, ok := cache.GetIfPresent(key); ok {
		return existing, true, nil
	}
	val, err := cache.Get(ctx, key, otter.LoaderFunc[string, CachedObject](func(loadCtx context.Context, _ string) (CachedObject, error) {
		obj, lErr := loader(loadCtx)
		if lErr != nil {
			return CachedObject{}, lErr
		}
		if maxObj > 0 && int64(len(obj.Data)) > maxObj {
			return CachedObject{}, ErrCASSkipCache
		}
		return obj, nil
	}))
	if errors.Is(err, ErrCASSkipCache) {
		return CachedObject{}, false, nil
	}
	if err != nil {
		return CachedObject{}, false, err
	}
	return val, true, nil
}

func (c *CASReadCache) Set(key string, obj CachedObject) {
	if c == nil {
		return
	}
	c.mu.RLock()
	cache := c.cache
	maxObj := c.maxObjectB
	c.mu.RUnlock()
	if cache == nil || (maxObj > 0 && int64(len(obj.Data)) > maxObj) {
		return
	}
	cache.Set(key, obj)
}

var ErrCASSkipCache = errors.New("cas cache: object exceeds max entry size")
