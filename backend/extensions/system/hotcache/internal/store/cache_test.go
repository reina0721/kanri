package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/system/hotcache/internal/store"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakeObserver struct {
	mu         sync.Mutex
	registered map[string]bool
	outcomes   map[string]int
	evicted    int64
}

func newFakeObserver() *fakeObserver {
	return &fakeObserver{registered: map[string]bool{}, outcomes: map[string]int{}}
}

func (o *fakeObserver) Start(ctx context.Context, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (o *fakeObserver) Record(_ context.Context, s telemetry.Sample) {
	if s.Signal != "read.cache" {
		return
	}
	o.mu.Lock()
	o.outcomes[s.Outcome]++
	o.mu.Unlock()
}
func (o *fakeObserver) Active(context.Context, string, int64)                     {}
func (o *fakeObserver) Extract(ctx context.Context, _, _ string) context.Context { return ctx }
func (o *fakeObserver) Inject(context.Context, string) string                    { return "" }
func (o *fakeObserver) RegisterReadCache(name string) error {
	o.mu.Lock()
	o.registered[name] = true
	o.mu.Unlock()
	return nil
}
func (o *fakeObserver) Add(_ context.Context, n int64, attrs ...telemetry.Attr) {
	if len(attrs) == 1 && attrs[0].Name == "read_cache_evicted_bytes" {
		o.mu.Lock()
		o.evicted += n
		o.mu.Unlock()
	}
}

func TestSingleflightCoalescesAndSurvivesLeaderCancel(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	obs := newFakeObserver()
	f := store.NewFactory(store.Settings{Enabled: true}, clk, obs)
	t.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "videos-detail",
		MaxEntries: 64,
		DefaultTTL: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !obs.registered["videos-detail"] {
		t.Fatal("expected RegisterReadCache to be invoked")
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var loads atomic.Int32
	var gotOpOwner atomic.Value
	loader := func(ctx context.Context) (string, error) {
		if info, ok := operation.From(ctx); ok {
			gotOpOwner.Store(info.Owner)
		}
		if loads.Add(1) == 1 {
			close(started)
		}
		<-release
		return "v1", nil
	}

	leaderCtx, cancelLeader := context.WithCancel(operation.With(context.Background(), operation.Info{
		Owner: "videos",
		Name:  "GET /api/v1/videos/{videoRef}",
	}))
	var wg sync.WaitGroup
	var leaderErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, leaderErr = hotcache.GetOrLoad(leaderCtx, ns, "k1", loader)
	}()
	<-started

	const followers = 20
	results := make([]string, followers)
	errs := make([]error, followers)
	for i := 0; i < followers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = hotcache.GetOrLoad(context.Background(), ns, "k1", loader)
		}(i)
	}
	// Cancel leader while load is in flight; shared load must still succeed for followers.
	cancelLeader()
	close(release)
	wg.Wait()

	if !errors.Is(leaderErr, context.Canceled) {
		t.Fatalf("leader err = %v, want context.Canceled", leaderErr)
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loads = %d, want 1", got)
	}
	if gotOpOwner.Load() != "videos" {
		t.Fatalf("operation.Info owner = %v, want \"videos\"", gotOpOwner.Load())
	}
	for i := 0; i < followers; i++ {
		if errs[i] != nil || results[i] != "v1" {
			t.Fatalf("follower %d got (%q, %v), want (\"v1\", nil)", i, results[i], errs[i])
		}
	}
	// Subsequent read hits L1 cache directly.
	val, err := hotcache.GetOrLoad(context.Background(), ns, "k1", func(context.Context) (string, error) {
		t.Fatal("unexpected cache miss")
		return "", nil
	})
	if err != nil || val != "v1" {
		t.Fatalf("cached read got (%q, %v)", val, err)
	}
	// Advance past TTL -> cache expires and reloads.
	clk.Advance(31 * time.Second)
	val, err = hotcache.GetOrLoad(context.Background(), ns, "k1", func(context.Context) (string, error) {
		return "v2", nil
	})
	if err != nil || val != "v2" {
		t.Fatalf("post-expiry read got (%q, %v), want (\"v2\", nil)", val, err)
	}
}

func TestDeleteAndPurgeSupersedeInFlightLoad(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	obs := newFakeObserver()
	f := store.NewFactory(store.Settings{Enabled: true}, clk, obs)
	t.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "accounts-session",
		MaxEntries: 16,
		DefaultTTL: 15 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Delete(key) supersedes an in-flight load for that key.
	started1 := make(chan struct{})
	release1 := make(chan struct{})
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		_, _ = hotcache.GetOrLoad(context.Background(), ns, "tok-1", func(context.Context) (string, error) {
			close(started1)
			<-release1
			return "stale-1", nil
		})
	}()
	<-started1
	ns.Delete("tok-1")
	close(release1)
	<-done1

	if _, ok := ns.Get(context.Background(), "tok-1"); ok {
		t.Fatal("stale Delete-superseded entry must NOT be populated in cache")
	}

	// 2. Purge() supersedes an in-flight load across the namespace.
	started2 := make(chan struct{})
	release2 := make(chan struct{})
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		_, _ = hotcache.GetOrLoad(context.Background(), ns, "tok-2", func(context.Context) (string, error) {
			close(started2)
			<-release2
			return "stale-2", nil
		})
	}()
	<-started2
	ns.Purge()
	close(release2)
	<-done2

	if _, ok := ns.Get(context.Background(), "tok-2"); ok {
		t.Fatal("stale Purge-superseded entry must NOT be populated in cache")
	}

	obs.mu.Lock()
	superseded := obs.outcomes["superseded"]
	obs.mu.Unlock()
	if superseded != 2 {
		t.Fatalf("superseded count = %d, want 2", superseded)
	}
}

func TestPureEntryCountModeSkipsFakeEvictedBytes(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	obs := newFakeObserver()
	f := store.NewFactory(store.Settings{Enabled: true}, clk, obs)
	t.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "votes-summary",
		MaxEntries: 4,
		DefaultTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 32; i++ {
		ns.Set(context.Background(), fmt.Sprintf("k-%d", i), hotcache.Entry{Value: i})
	}
	obs.mu.Lock()
	evictedBytes := obs.evicted
	obs.mu.Unlock()
	if evictedBytes != 0 {
		t.Fatalf("pure MaxEntries mode emitted %d fake evicted_bytes, want 0", evictedBytes)
	}
}

func TestByteAndEntryEvictionAndOversizeBypass(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	obs := newFakeObserver()
	f := store.NewFactory(store.Settings{Enabled: true}, clk, obs)
	t.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:          "profiles-card",
		MaxEntries:    2,
		MaxBytes:      100,
		MaxEntryBytes: 60,
		DefaultTTL:    time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Oversize entry is returned but not stored.
	v, err := ns.GetOrLoad(context.Background(), "huge", func(context.Context) (hotcache.Entry, error) {
		return hotcache.Entry{Value: "big", Bytes: 80}, nil
	})
	if err != nil || v != "big" {
		t.Fatalf("oversize load got (%v, %v)", v, err)
	}
	if _, ok := ns.Get(context.Background(), "huge"); ok {
		t.Fatal("oversize entry must not be stored")
	}

	ns.Set(context.Background(), "a", hotcache.Entry{Value: 1, Bytes: 50})
	ns.Set(context.Background(), "b", hotcache.Entry{Value: 2, Bytes: 50})
	ns.Set(context.Background(), "c", hotcache.Entry{Value: 3, Bytes: 50}) // exceeds MaxBytes=100 & MaxEntries=2
	if _, ok := ns.Get(context.Background(), "c"); !ok {
		t.Fatal("expected newest entry 'c' to remain")
	}
	present := 0
	for _, k := range []string{"a", "b", "c"} {
		if _, ok := ns.Get(context.Background(), k); ok {
			present++
		}
	}
	if present > 2 {
		t.Fatalf("present entries = %d, want <= 2", present)
	}
	obs.mu.Lock()
	evicted := obs.evicted
	obs.mu.Unlock()
	if evicted < 50 {
		t.Fatalf("evicted bytes = %d, want >= 50", evicted)
	}
}

func TestQuiesceCloseCancelsInFlightLoadsAndDrainsCleanly(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	f := store.NewFactory(store.Settings{Enabled: true}, clk, newFakeObserver())

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "blocking-policy",
		MaxEntries: 32,
		DefaultTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	ns.Set(context.Background(), "warm", hotcache.Entry{Value: "cached"})

	started := make(chan struct{})
	loaderExited := make(chan struct{})
	go func() {
		defer close(loaderExited)
		_, _ = hotcache.GetOrLoad(context.Background(), ns, "inflight", func(loadCtx context.Context) (string, error) {
			close(started)
			<-loadCtx.Done()
			return "", loadCtx.Err()
		})
	}()
	<-started

	closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.Close(closeCtx); err != nil {
		t.Fatalf("Factory.Close failed: %v", err)
	}
	<-loaderExited

	if _, ok := ns.Get(context.Background(), "warm"); ok {
		t.Fatal("expected Close to purge cached entries")
	}
}

func TestWTinyLFUScanResistanceRetainsHotWorkingSet(t *testing.T) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	f := store.NewFactory(store.Settings{Enabled: true}, clk, nil)
	t.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "scan-guard",
		MaxEntries: 200,
		DefaultTTL: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	const hotCount = 100
	ctx := context.Background()
	for i := 0; i < hotCount; i++ {
		key := fmt.Sprintf("hot-%d", i)
		ns.Set(ctx, key, hotcache.Entry{Value: i})
	}
	// Establish high access frequency on the hot working set.
	for round := 0; round < 32; round++ {
		for i := 0; i < hotCount; i++ {
			_, _ = ns.Get(ctx, fmt.Sprintf("hot-%d", i))
		}
	}

	// Simulate a sequential crawler/maintenance scan over 10,000 one-off cold keys
	// (50x total cache capacity), which would wipe 100% of a classical LRU cache.
	for i := 0; i < 10_000; i++ {
		ns.Set(ctx, fmt.Sprintf("cold-scan-%d", i), hotcache.Entry{Value: i})
	}

	retained := 0
	for i := 0; i < hotCount; i++ {
		if _, ok := ns.Get(ctx, fmt.Sprintf("hot-%d", i)); ok {
			retained++
		}
	}
	if retained <= 95 {
		t.Fatalf("W-TinyLFU retained %d/%d hot keys (%.1f%%), want > 95%%", retained, hotCount, float64(retained))
	}
}

func BenchmarkGetOrLoadHit(b *testing.B) {
	clk := &fakeClock{now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	f := store.NewFactory(store.Settings{Enabled: true}, clk, nil)
	b.Cleanup(func() { _ = f.Close(context.Background()) })

	ns, err := f.Namespace(hotcache.Spec{
		Name:       "bench-hit",
		MaxEntries: 1024,
		DefaultTTL: time.Minute,
	})
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	ns.Set(ctx, "hot-key", hotcache.Entry{Value: "payload"})

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			v, err := hotcache.GetOrLoad(ctx, ns, "hot-key", func(context.Context) (string, error) {
				return "payload", nil
			})
			if err != nil || v != "payload" {
				b.Fatalf("unexpected result: (%q, %v)", v, err)
			}
		}
	})
}
