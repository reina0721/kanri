package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/maypok86/otter/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"golang.org/x/sync/singleflight"
)

type Settings struct {
	Enabled bool
}

func LoadSettings(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	raw, _ := section.Lookup("HOTCACHE_ENABLED")
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "true", "1", "yes", "on":
		return Settings{Enabled: true}, nil
	case "false", "0", "no", "off":
		return Settings{Enabled: false}, nil
	default:
		return Settings{}, &config.FieldError{Field: "HOTCACHE_ENABLED"}
	}
}

type Factory struct {
	enabled    bool
	now        func() time.Time
	observer   telemetry.Observer
	counter    telemetry.Counter
	registrar  telemetry.ReadCacheRegistrar
	rootCtx    context.Context
	rootCancel context.CancelFunc

	mu         sync.Mutex
	closed     bool
	namespaces []*namespace
	wg         sync.WaitGroup
}

func NewFactory(cfg Settings, clk clock.Source, obs telemetry.Observer) *Factory {
	now := time.Now
	if clk != nil {
		now = clk.Now
	}
	var counter telemetry.Counter
	var registrar telemetry.ReadCacheRegistrar
	if obs != nil {
		if c, ok := obs.(telemetry.Counter); ok {
			counter = c
		}
		if r, ok := obs.(telemetry.ReadCacheRegistrar); ok {
			registrar = r
		}
	}
	rootCtx, rootCancel := context.WithCancel(context.Background())
	return &Factory{
		enabled:    cfg.Enabled,
		now:        now,
		observer:   obs,
		counter:    counter,
		registrar:  registrar,
		rootCtx:    rootCtx,
		rootCancel: rootCancel,
	}
}

type otterClock struct {
	now func() time.Time
}

func (c otterClock) NowNano() int64 {
	return c.now().UnixNano()
}

func (c otterClock) Tick(time.Duration) <-chan time.Time {
	return nil
}

type cachedItem struct {
	value any
	bytes int64
	ttl   time.Duration
}

type flightResult struct {
	val    any
	leader *byte
	hit    bool
}

type namespace struct {
	factory       *Factory
	name          string
	maxEntries    int
	weighted      bool
	maxEntryBytes int64
	defaultTTL    time.Duration
	loadTimeout   time.Duration

	cache *otter.Cache[string, cachedItem]
	sf    singleflight.Group

	genMu    sync.Mutex
	purgeGen uint64
	invEpoch uint64
	inFlight map[string]int
	keyGen   map[string]uint64
}

func (f *Factory) Namespace(spec hotcache.Spec) (hotcache.Namespace, error) {
	if !dependency.ValidName(spec.Name) || spec.MaxEntries <= 0 || spec.MaxBytes < 0 || spec.MaxEntryBytes < 0 {
		return nil, hotcache.ErrInvalidSpec
	}
	if f.registrar != nil {
		if err := f.registrar.RegisterReadCache(spec.Name); err != nil {
			return nil, fmt.Errorf("hotcache: register metric %q: %w", spec.Name, err)
		}
	}
	weighted := spec.MaxBytes > 0
	maxEntryBytes := spec.MaxEntryBytes
	if weighted && maxEntryBytes <= 0 {
		maxEntryBytes = spec.MaxBytes / 4
		if maxEntryBytes < 1 {
			maxEntryBytes = 1
		}
	}
	loadTimeout := spec.LoadTimeout
	if loadTimeout <= 0 {
		loadTimeout = 5 * time.Second
	}

	ns := &namespace{
		factory:       f,
		name:          spec.Name,
		maxEntries:    spec.MaxEntries,
		weighted:      weighted,
		maxEntryBytes: maxEntryBytes,
		defaultTTL:    spec.DefaultTTL,
		loadTimeout:   loadTimeout,
		inFlight:      make(map[string]int),
		keyGen:        make(map[string]uint64),
	}

	opts := &otter.Options[string, cachedItem]{
		Clock: otterClock{now: f.now},
		ExpiryCalculator: otter.ExpiryWritingFunc(func(e otter.Entry[string, cachedItem]) time.Duration {
			if e.Value.ttl > 0 {
				return e.Value.ttl
			}
			if ns.defaultTTL > 0 {
				return ns.defaultTTL
			}
			return time.Nanosecond
		}),
		Executor: f.execute,
	}
	if weighted {
		opts.MaximumWeight = uint64(spec.MaxBytes)
		opts.Weigher = func(_ string, it cachedItem) uint32 {
			if it.bytes <= 1 {
				return 1
			}
			if it.bytes > math.MaxUint32 {
				return math.MaxUint32
			}
			return uint32(it.bytes)
		}
		opts.OnAtomicDeletion = func(e otter.DeletionEvent[string, cachedItem]) {
			if e.WasEvicted() {
				ns.recordEvicted(context.Background(), e.Value.bytes)
			}
		}
	} else {
		opts.MaximumSize = spec.MaxEntries
	}

	c, err := otter.New(opts)
	if err != nil {
		return nil, fmt.Errorf("hotcache: build cache %q: %w", spec.Name, err)
	}
	ns.cache = c

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		c.StopAllGoroutines()
		return ns, nil
	}
	f.namespaces = append(f.namespaces, ns)
	f.mu.Unlock()
	return ns, nil
}

func (f *Factory) execute(fn func()) {
	if !f.tryAcquire() {
		return
	}
	defer f.wg.Done()
	fn()
}

func (f *Factory) tryAcquire() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.wg.Add(1)
	return true
}

// Close cancels in-flight detached singleflight loads, waits for all tracked
// loaders and maintenance tasks to reach quiescence, and clears all namespaces.
func (f *Factory) Close(ctx context.Context) error {
	f.mu.Lock()
	f.closed = true
	cancel := f.rootCancel
	namespaces := append([]*namespace(nil), f.namespaces...)
	f.mu.Unlock()

	cancel()
	for _, ns := range namespaces {
		ns.cache.StopAllGoroutines()
	}

	done := make(chan struct{})
	go func() {
		f.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	for _, ns := range namespaces {
		ns.Purge()
	}
	return nil
}

func (n *namespace) record(ctx context.Context, outcome string, d time.Duration) {
	if n.factory.observer != nil {
		n.factory.observer.Record(ctx, telemetry.Sample{
			Signal:    "read.cache",
			Operation: n.name,
			Outcome:   outcome,
			Duration:  d,
		})
	}
}

func (n *namespace) recordEvicted(ctx context.Context, bytes int64) {
	if n.weighted && bytes > 0 && n.factory.counter != nil {
		n.factory.counter.Add(ctx, bytes, telemetry.Attr{Name: "read_cache_evicted_bytes", Value: n.name})
	}
}

func (n *namespace) normalizeWeight(raw int64) (int64, bool) {
	if n.maxEntryBytes > 0 {
		size := raw
		if size < 1 {
			size = 1
		}
		if size > n.maxEntryBytes {
			return 0, false
		}
		if n.weighted {
			return size, true
		}
		return 0, true
	}
	if !n.weighted {
		return 0, true
	}
	if raw < 1 {
		return 1, true
	}
	return raw, true
}

// enforceEntryCapWhenWeighted trims coldest entries if a byte-weighted namespace
// exceeds Spec.MaxEntries while total byte weight is still within Spec.MaxBytes.
func (n *namespace) enforceEntryCapWhenWeighted(ctx context.Context) {
	if !n.weighted {
		return
	}
	excess := n.cache.EstimatedSize() - n.maxEntries
	if excess <= 0 {
		return
	}
	type victim struct {
		key   string
		bytes int64
	}
	victims := make([]victim, 0, excess)
	for e := range n.cache.Coldest() {
		victims = append(victims, victim{key: e.Key, bytes: e.Value.bytes})
		if len(victims) >= excess {
			break
		}
	}
	for _, v := range victims {
		if _, removed := n.cache.Invalidate(v.key); removed {
			n.recordEvicted(ctx, v.bytes)
		}
	}
}

func (n *namespace) Get(ctx context.Context, key string) (any, bool) {
	if !n.factory.enabled || hotcache.IsFreshRead(ctx) {
		return nil, false
	}
	it, ok := n.cache.GetIfPresent(key)
	if !ok {
		return nil, false
	}
	n.record(ctx, "hit", 0)
	return it.value, true
}

func (n *namespace) Epoch() uint64 {
	n.genMu.Lock()
	ep := n.invEpoch
	n.genMu.Unlock()
	return ep
}

func (n *namespace) SetIfEpoch(ctx context.Context, key string, entry hotcache.Entry, expectedEpoch uint64) bool {
	if !n.factory.enabled || hotcache.IsFreshRead(ctx) {
		return false
	}
	ttl := entry.TTL
	if ttl == 0 {
		ttl = n.defaultTTL
	}
	if ttl <= 0 {
		return false
	}
	size, fits := n.normalizeWeight(entry.Bytes)
	if !fits {
		n.record(ctx, "oversize", 0)
		return false
	}
	n.genMu.Lock()
	if n.invEpoch != expectedEpoch {
		n.genMu.Unlock()
		n.record(ctx, "superseded", 0)
		return false
	}
	if n.inFlight[key] > 0 {
		n.keyGen[key]++
	}
	n.cache.Set(key, cachedItem{value: entry.Value, bytes: size, ttl: ttl})
	n.genMu.Unlock()
	n.enforceEntryCapWhenWeighted(ctx)
	return true
}

func (n *namespace) Set(ctx context.Context, key string, entry hotcache.Entry) {
	if !n.factory.enabled {
		return
	}
	ttl := entry.TTL
	if ttl == 0 {
		ttl = n.defaultTTL
	}
	if ttl <= 0 {
		return
	}
	size, fits := n.normalizeWeight(entry.Bytes)
	if !fits {
		n.record(ctx, "oversize", 0)
		return
	}
	n.genMu.Lock()
	if n.inFlight[key] > 0 {
		n.keyGen[key]++
	}
	n.cache.Set(key, cachedItem{value: entry.Value, bytes: size, ttl: ttl})
	n.genMu.Unlock()
	n.enforceEntryCapWhenWeighted(ctx)
}

func (n *namespace) Delete(key string) {
	n.genMu.Lock()
	n.invEpoch++
	if n.inFlight[key] > 0 {
		n.keyGen[key]++
	}
	n.cache.Invalidate(key)
	n.genMu.Unlock()
	n.sf.Forget(key)
}

func (n *namespace) Purge() {
	n.genMu.Lock()
	n.invEpoch++
	n.purgeGen++
	clear(n.keyGen)
	n.cache.InvalidateAll()
	n.genMu.Unlock()
}

func (n *namespace) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	start := n.factory.now()
	if !n.factory.enabled {
		entry, err := load(ctx)
		if err != nil {
			n.record(ctx, "error", n.factory.now().Sub(start))
			return nil, err
		}
		n.record(ctx, "bypass", n.factory.now().Sub(start))
		return entry.Value, nil
	}

	if it, ok := n.cache.GetIfPresent(key); ok {
		n.record(ctx, "hit", n.factory.now().Sub(start))
		return it.value, nil
	}
	if err := ctx.Err(); err != nil {
		n.record(ctx, "wait_canceled", n.factory.now().Sub(start))
		return nil, err
	}

	// If the factory is already closing, run directly against caller ctx without spawning.
	if !n.factory.tryAcquire() {
		entry, err := load(ctx)
		if err != nil {
			n.record(ctx, "error", n.factory.now().Sub(start))
			return nil, err
		}
		n.record(ctx, "bypass", n.factory.now().Sub(start))
		return entry.Value, nil
	}
	defer n.factory.wg.Done()

	loadBase := n.factory.rootCtx
	if info, ok := operation.From(ctx); ok {
		loadBase = operation.With(loadBase, info)
	}
	leaderToken := new(byte)

	ch := n.sf.DoChan(key, func() (res any, err error) {
		if !n.factory.tryAcquire() {
			return flightResult{leader: leaderToken}, context.Canceled
		}
		defer n.factory.wg.Done()

		if it, ok := n.cache.GetIfPresent(key); ok {
			return flightResult{val: it.value, leader: leaderToken, hit: true}, nil
		}

		n.genMu.Lock()
		n.inFlight[key]++
		startPurge := n.purgeGen
		startKeyGen := n.keyGen[key]
		n.genMu.Unlock()

		loadCtx, cancel := context.WithTimeout(loadBase, n.loadTimeout)
		defer cancel()

		var entry hotcache.Entry
		defer func() {
			if r := recover(); r != nil {
				err = errors.New("hotcache: loader panic")
			}
			doneAt := n.factory.now()
			var outcome string
			var trimWeighted bool

			n.genMu.Lock()
			superseded := n.purgeGen != startPurge || n.keyGen[key] != startKeyGen
			n.inFlight[key]--
			if n.inFlight[key] == 0 {
				delete(n.keyGen, key)
			}
			switch {
			case err != nil:
				outcome = "error"
			case superseded:
				outcome = "superseded"
			default:
				ttl := entry.TTL
				if ttl == 0 {
					ttl = n.defaultTTL
				}
				if ttl <= 0 {
					outcome = "bypass"
				} else if size, fits := n.normalizeWeight(entry.Bytes); !fits {
					outcome = "oversize"
				} else {
					n.cache.Set(key, cachedItem{value: entry.Value, bytes: size, ttl: ttl})
					trimWeighted = n.weighted
					outcome = "load"
				}
			}
			n.genMu.Unlock()

			if trimWeighted {
				n.enforceEntryCapWhenWeighted(loadCtx)
			}
			n.record(loadCtx, outcome, doneAt.Sub(start))
			res = flightResult{val: entry.Value, leader: leaderToken}
		}()

		entry, err = load(loadCtx)
		return flightResult{val: entry.Value, leader: leaderToken}, err
	})

	select {
	case out := <-ch:
		fr, _ := out.Val.(flightResult)
		isLeader := fr.leader == leaderToken
		if out.Err != nil {
			if !isLeader {
				n.record(ctx, "error", n.factory.now().Sub(start))
			}
			return nil, out.Err
		}
		if fr.hit {
			n.record(ctx, "hit", n.factory.now().Sub(start))
		} else if !isLeader {
			n.record(ctx, "join", n.factory.now().Sub(start))
		}
		return fr.val, nil
	case <-ctx.Done():
		n.record(ctx, "wait_canceled", n.factory.now().Sub(start))
		return nil, ctx.Err()
	}
}
