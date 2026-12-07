package tiered_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/platform/cachecoord/internal/tiered"
)

type fakeL1Namespace struct {
	mu          sync.Mutex
	items       map[string]any
	deleteCount atomic.Int32
}

func (n *fakeL1Namespace) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if v, ok := n.items[key]; ok {
		n.mu.Unlock()
		return v, nil
	}
	n.mu.Unlock()

	entry, err := load(ctx)
	if err != nil {
		return nil, err
	}
	if entry.TTL >= 0 {
		n.mu.Lock()
		n.items[key] = entry.Value
		n.mu.Unlock()
	}
	return entry.Value, nil
}

func (n *fakeL1Namespace) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	v, ok := n.items[key]
	return v, ok
}

func (n *fakeL1Namespace) Set(_ context.Context, key string, entry hotcache.Entry) {
	n.mu.Lock()
	n.items[key] = entry.Value
	n.mu.Unlock()
}

func (n *fakeL1Namespace) Delete(key string) {
	n.deleteCount.Add(1)
	n.mu.Lock()
	delete(n.items, key)
	n.mu.Unlock()
}

func (n *fakeL1Namespace) Purge() {
	n.mu.Lock()
	clear(n.items)
	n.mu.Unlock()
}

type fakeL1Factory struct {
	mu   sync.Mutex
	last *fakeL1Namespace
}

func (f *fakeL1Factory) Namespace(_ hotcache.Spec) (hotcache.Namespace, error) {
	ns := &fakeL1Namespace{items: make(map[string]any)}
	f.mu.Lock()
	f.last = ns
	f.mu.Unlock()
	return ns, nil
}

type fakeRemoteStore struct {
	mu       sync.Mutex
	data     map[string][]byte
	gets     atomic.Int32
	sets     atomic.Int32
	deletes  atomic.Int32
	failGets bool
}

func newFakeRemoteStore() *fakeRemoteStore {
	return &fakeRemoteStore{data: make(map[string][]byte)}
}

func (r *fakeRemoteStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	r.gets.Add(1)
	if r.failGets {
		return nil, false, errors.New("remote down")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.data[key]
	return v, ok, nil
}

func (r *fakeRemoteStore) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	r.sets.Add(1)
	r.mu.Lock()
	r.data[key] = append([]byte(nil), value...)
	r.mu.Unlock()
	return nil
}

func (r *fakeRemoteStore) Delete(_ context.Context, keys ...string) error {
	r.deletes.Add(1)
	r.mu.Lock()
	for _, k := range keys {
		delete(r.data, k)
	}
	r.mu.Unlock()
	return nil
}

type fakeBroker struct {
	mu       sync.RWMutex
	nextID   int
	channels map[string]map[int]func(context.Context, []byte)
	subCount atomic.Int32
}

func newFakeBroker() *fakeBroker {
	return &fakeBroker{channels: make(map[string]map[int]func(context.Context, []byte))}
}

func (b *fakeBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.RLock()
	subs := make([]func(context.Context, []byte), 0, len(b.channels[channel]))
	for _, fn := range b.channels[channel] {
		subs = append(subs, fn)
	}
	b.mu.RUnlock()
	for _, fn := range subs {
		fn(ctx, payload)
	}
	return nil
}

func (b *fakeBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.channels[channel] == nil {
		b.channels[channel] = make(map[int]func(context.Context, []byte))
	}
	b.channels[channel][id] = handler
	b.subCount.Add(1)
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			if m := b.channels[channel]; m != nil {
				delete(m, id)
				if len(m) == 0 {
					delete(b.channels, channel)
				}
			}
			b.subCount.Add(-1)
			b.mu.Unlock()
		})
	}, nil
}

func TestL1HitAndL2FallbackAndBackfill(t *testing.T) {
	remote := newFakeRemoteStore()
	l1A := &fakeL1Factory{}
	l1B := &fakeL1Factory{}
	facA := tiered.NewFactory(tiered.Options{NodeID: "node-a", L1: l1A, Remote: remote})
	facB := tiered.NewFactory(tiered.Options{NodeID: "node-b", L1: l1B, Remote: remote})
	defer func() {
		_ = facA.Close(context.Background())
		_ = facB.Close(context.Background())
	}()

	nsA, err := facA.Namespace("profiles", 128, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	nsB, err := facB.Namespace("profiles", 128, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	var originLoads atomic.Int32
	loader := func(_ context.Context) ([]byte, time.Duration, error) {
		originLoads.Add(1)
		return []byte("v1"), 30 * time.Second, nil
	}

	// 1. Cold miss on node A -> calls origin, populates L2 and L1.
	got, err := nsA.GetOrLoad(t.Context(), "u1", loader)
	if err != nil || string(got) != "v1" || originLoads.Load() != 1 {
		t.Fatalf("cold load = %q err=%v loads=%d", got, err, originLoads.Load())
	}
	if remote.sets.Load() != 1 {
		t.Fatalf("expected L2 backfill set=1, got %d", remote.sets.Load())
	}

	// Mutating returned slice must not corrupt cached L1 bytes.
	got[0] = 'X'

	// 2. Second read on node A -> pure L1 hit (no L2 Get, no origin load).
	getsBefore := remote.gets.Load()
	got2, err := nsA.GetOrLoad(t.Context(), "u1", loader)
	if err != nil || string(got2) != "v1" || remote.gets.Load() != getsBefore || originLoads.Load() != 1 {
		t.Fatalf("L1 hit failed: got=%q getsDelta=%d loads=%d", got2, remote.gets.Load()-getsBefore, originLoads.Load())
	}

	// 3. Cold L1 on node B -> hits L2 and backfills node B's L1 without calling origin!
	gotB, err := nsB.GetOrLoad(t.Context(), "u1", loader)
	if err != nil || string(gotB) != "v1" || originLoads.Load() != 1 {
		t.Fatalf("L2 fallback failed: got=%q err=%v loads=%d", gotB, err, originLoads.Load())
	}
	// Follow-up read on node B is now an L1 hit!
	getsBeforeB := remote.gets.Load()
	gotB2, err := nsB.GetOrLoad(t.Context(), "u1", loader)
	if err != nil || string(gotB2) != "v1" || remote.gets.Load() != getsBeforeB {
		t.Fatalf("node B L1 backfill hit failed: got=%q getsDelta=%d", gotB2, remote.gets.Load()-getsBeforeB)
	}
}

func TestCrossNodeInvalidationWithOwnNodeDeduplication(t *testing.T) {
	remote := newFakeRemoteStore()
	broker := newFakeBroker()
	l1A := &fakeL1Factory{}
	l1B := &fakeL1Factory{}

	facA := tiered.NewFactory(tiered.Options{NodeID: "node-a", L1: l1A, Remote: remote, Broker: broker})
	facB := tiered.NewFactory(tiered.Options{NodeID: "node-b", L1: l1B, Remote: remote, Broker: broker})

	nsA, err := facA.Namespace("videos", 128, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	nsB, err := facB.Namespace("videos", 128, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	version := "v1"
	load := func(_ context.Context) ([]byte, time.Duration, error) {
		return []byte(version), time.Minute, nil
	}

	// Prime both nodes' L1 + shared L2.
	if v, err := nsA.GetOrLoad(t.Context(), "k1", load); err != nil || string(v) != "v1" {
		t.Fatalf("prime A: %q %v", v, err)
	}
	if v, err := nsB.GetOrLoad(t.Context(), "k1", load); err != nil || string(v) != "v1" {
		t.Fatalf("prime B: %q %v", v, err)
	}

	// Invalidate on node A -> deletes node A L1 once (own broker message deduped!), deletes L2, and evicts node B L1!
	version = "v2"
	if err := nsA.Invalidate(t.Context(), "k1"); err != nil {
		t.Fatal(err)
	}
	if got := l1A.last.deleteCount.Load(); got != 1 {
		t.Fatalf("node A L1 deleteCount = %d, want 1 (own broker message should be deduped)", got)
	}
	if got := l1B.last.deleteCount.Load(); got != 1 {
		t.Fatalf("node B L1 deleteCount = %d, want 1 (remote invalidation)", got)
	}

	// Node B now reloads fresh v2!
	if v, err := nsB.GetOrLoad(t.Context(), "k1", load); err != nil || string(v) != "v2" {
		t.Fatalf("node B after invalidation = %q err=%v, want v2", v, err)
	}

	// Closing factories cleans up broker subscriptions.
	if err := facA.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := facB.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := broker.subCount.Load(); got != 0 {
		t.Fatalf("broker subscriptions after Close = %d, want 0", got)
	}
}

func TestDegradesGracefullyWithoutL1OrWhenRemoteFails(t *testing.T) {
	remote := newFakeRemoteStore()
	remote.failGets = true
	fac := tiered.NewFactory(tiered.Options{Remote: remote})
	defer func() { _ = fac.Close(context.Background()) }()

	if _, err := fac.Namespace("", 10, time.Second); !errors.Is(err, hotcache.ErrInvalidSpec) {
		t.Fatalf("expected ErrInvalidSpec for empty name, got %v", err)
	}
	ns, err := fac.Namespace("fallback", 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	v, err := ns.GetOrLoad(t.Context(), "k", func(context.Context) ([]byte, time.Duration, error) {
		return []byte("fresh"), time.Second, nil
	})
	if err != nil || string(v) != "fresh" {
		t.Fatalf("fallback load = %q err=%v", v, err)
	}
}

type fakeCacheRouter struct {
	mu     sync.RWMutex
	byName map[string]cache.RemoteStore
}

func (r *fakeCacheRouter) For(ownerID string) cache.RemoteStore {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byName[ownerID]
}

func TestCacheRouterPerNamespaceDefaultFallbackAndLiveSwitch(t *testing.T) {
	dedicated := newFakeRemoteStore()
	defaultRouted := newFakeRemoteStore()
	directFallback := newFakeRemoteStore()

	router := &fakeCacheRouter{
		byName: map[string]cache.RemoteStore{
			"profiles": dedicated,
			"":         defaultRouted,
		},
	}

	fac := tiered.NewFactory(tiered.Options{
		CacheRouter: router,
		Remote:      directFallback,
	})
	defer func() { _ = fac.Close(context.Background()) }()

	// 1. Dedicated per-namespace binding hits dedicated store.
	nsProfiles, err := fac.Namespace("profiles", 32, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nsProfiles.GetOrLoad(t.Context(), "u1", func(context.Context) ([]byte, time.Duration, error) {
		return []byte("p1"), time.Minute, nil
	}); err != nil {
		t.Fatal(err)
	}
	if dedicated.sets.Load() != 1 || defaultRouted.sets.Load() != 0 || directFallback.sets.Load() != 0 {
		t.Fatalf("expected dedicated store hit, got dedicated=%d default=%d fallback=%d",
			dedicated.sets.Load(), defaultRouted.sets.Load(), directFallback.sets.Load())
	}

	// 2. Unbound namespace falls back to router default ("").
	nsOther, err := fac.Namespace("spaces", 32, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nsOther.GetOrLoad(t.Context(), "s1", func(context.Context) ([]byte, time.Duration, error) {
		return []byte("sp1"), time.Minute, nil
	}); err != nil {
		t.Fatal(err)
	}
	if defaultRouted.sets.Load() != 1 || directFallback.sets.Load() != 0 {
		t.Fatalf("expected router default store hit, got default=%d fallback=%d",
			defaultRouted.sets.Load(), directFallback.sets.Load())
	}

	// 3. Live rebind switches namespace to a new store without recreating namespace.
	switched := newFakeRemoteStore()
	router.mu.Lock()
	router.byName["profiles"] = switched
	router.mu.Unlock()

	if err := nsProfiles.Invalidate(t.Context(), "u1"); err != nil {
		t.Fatal(err)
	}
	if switched.deletes.Load() != 1 {
		t.Fatalf("expected invalidation routed to live-switched store, got deletes=%d", switched.deletes.Load())
	}

	// 4. When router returns nil for both namespace and default, falls back to Options.Remote.
	router.mu.Lock()
	delete(router.byName, "")
	router.mu.Unlock()

	if _, err := nsOther.GetOrLoad(t.Context(), "s2", func(context.Context) ([]byte, time.Duration, error) {
		return []byte("sp2"), time.Minute, nil
	}); err != nil {
		t.Fatal(err)
	}
	if directFallback.sets.Load() != 1 {
		t.Fatalf("expected fallback to Options.Remote, got sets=%d", directFallback.sets.Load())
	}
}
