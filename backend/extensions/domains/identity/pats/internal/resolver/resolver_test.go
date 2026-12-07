package resolver

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type fakeClock struct {
	mu  sync.RWMutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakeRuntimeCfg struct {
	raw []byte
}

func (f fakeRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != "pats" || len(f.raw) == 0 {
		return nil, 0, false, nil
	}
	return f.raw, 1, true, nil
}

type memCacheFactory struct {
	mu sync.Mutex
	ns *memCacheNS
}

func (f *memCacheFactory) Namespace(_ hotcache.Spec) (hotcache.Namespace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ns == nil {
		f.ns = &memCacheNS{entries: make(map[string]any)}
	}
	return f.ns, nil
}

type memCacheNS struct {
	mu      sync.Mutex
	entries map[string]any
}

func (n *memCacheNS) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if v, ok := n.entries[key]; ok {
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
		n.entries[key] = entry.Value
		n.mu.Unlock()
	}
	return entry.Value, nil
}

func (n *memCacheNS) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	v, ok := n.entries[key]
	return v, ok
}

func (n *memCacheNS) Set(_ context.Context, key string, entry hotcache.Entry) {
	n.mu.Lock()
	n.entries[key] = entry.Value
	n.mu.Unlock()
}

func (n *memCacheNS) Delete(key string) {
	n.mu.Lock()
	delete(n.entries, key)
	n.mu.Unlock()
}

func (n *memCacheNS) Purge() {
	n.mu.Lock()
	clear(n.entries)
	n.mu.Unlock()
}

type fakeStore struct {
	mu           sync.Mutex
	byHash       map[string]api.TokenRecord
	findCalls    atomic.Int32
	lastUsedHits map[string]int64
	batchCalls   atomic.Int32
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		byHash:       make(map[string]api.TokenRecord),
		lastUsedHits: make(map[string]int64),
	}
}

func (s *fakeStore) CreateToken(context.Context, api.CreateTokenInput) (api.TokenRecord, error) {
	return api.TokenRecord{}, nil
}
func (s *fakeStore) ListByAccount(context.Context, string) ([]api.TokenRecord, error) {
	return nil, nil
}
func (s *fakeStore) FindByHash(_ context.Context, tokenHash string) (api.TokenRecord, bool, error) {
	s.findCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[tokenHash]
	return rec, ok, nil
}
func (s *fakeStore) RevokeToken(context.Context, string, string, int64) (api.TokenRecord, error) {
	return api.TokenRecord{}, nil
}
func (s *fakeStore) BatchUpdateLastUsed(_ context.Context, updates map[string]int64) error {
	s.batchCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ts := range updates {
		if ts > s.lastUsedHits[id] {
			s.lastUsedHits[id] = ts
		}
	}
	return nil
}
func (s *fakeStore) ExportAccountData(context.Context, string) ([]api.TokenRecord, error) {
	return nil, nil
}
func (s *fakeStore) CleanupAccountData(context.Context, string) ([]string, error) {
	return nil, nil
}

func TestResolveCacheInvalidationAndExpiry(t *testing.T) {
	baseTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: baseTime}
	st := newFakeStore()
	cache := &memCacheFactory{}

	raw, prefix, hash, err := GenerateToken(nil)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if !strings.HasPrefix(raw, api.TokenPrefix) || !strings.HasPrefix(prefix, api.TokenPrefix) {
		t.Fatalf("unexpected token/prefix: %q / %q", raw, prefix)
	}
	st.byHash[hash] = api.TokenRecord{
		TokenID:        "tok-1",
		AccountID:      "acct-1",
		UID:            42,
		Name:           "cli-key",
		TokenPrefix:    prefix,
		TokenHash:      hash,
		Scopes:         []string{"videos:read", "feed:read"},
		ExpiresAt:      baseTime.Add(24 * time.Hour).UnixMilli(),
		CreatedAt:      baseTime.UnixMilli(),
		LifecycleState: access.LifecycleActive,
	}

	res, err := New(Options{
		Store:    st,
		HotCache: cache,
		Clock:    clk,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Non-PAT prefix rejected without hitting store.
	if _, ok, err := res.Resolve(t.Context(), "regular-session-token"); err != nil || ok {
		t.Fatalf("expected non-PAT rejection, got ok=%v err=%v", ok, err)
	}
	if st.findCalls.Load() != 0 {
		t.Fatalf("expected 0 store calls for non-PAT, got %d", st.findCalls.Load())
	}

	// Valid PAT hits store once, then serves from L1 cache.
	p1, ok, err := res.Resolve(t.Context(), raw)
	if err != nil || !ok {
		t.Fatalf("expected valid PAT resolution, got ok=%v err=%v", ok, err)
	}
	if p1.AccountID != "acct-1" || p1.UID != 42 || p1.AuthMethod != access.AuthPAT || p1.TokenID != "tok-1" || p1.SessionID != "pat:tok-1" {
		t.Fatalf("unexpected principal: %+v", p1)
	}
	if !p1.HasScope("videos:read") || p1.HasScope("videos:write") {
		t.Fatalf("unexpected scopes on principal: %q", p1.ScopeList)
	}

	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || !ok {
		t.Fatalf("second resolve failed: ok=%v err=%v", ok, err)
	}
	if st.findCalls.Load() != 1 {
		t.Fatalf("expected cache hit (1 store call), got %d", st.findCalls.Load())
	}

	// Revoke in store and invalidate cache -> immediate rejection.
	revokedAt := baseTime.Add(1 * time.Minute).UnixMilli()
	rec := st.byHash[hash]
	rec.RevokedAt = &revokedAt
	st.byHash[hash] = rec
	res.InvalidateHash(hash)

	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || ok {
		t.Fatalf("expected revoked PAT rejection, got ok=%v err=%v", ok, err)
	}

	// Unrevoke and advance past ExpiresAt -> expired rejection.
	rec.RevokedAt = nil
	st.byHash[hash] = rec
	res.InvalidateHash(hash)
	clk.Advance(25 * time.Hour)
	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || ok {
		t.Fatalf("expected expired PAT rejection, got ok=%v err=%v", ok, err)
	}
}

func TestResolveDisabledViaRuntimeCfg(t *testing.T) {
	baseTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	st := newFakeStore()
	raw, prefix, hash, _ := GenerateToken(nil)
	st.byHash[hash] = api.TokenRecord{
		TokenID:     "tok-disabled",
		AccountID:   "acct-1",
		UID:         1,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      []string{"profile:read"},
		ExpiresAt:   baseTime.Add(time.Hour).UnixMilli(),
	}

	res, err := New(Options{
		Store:      st,
		RuntimeCfg: fakeRuntimeCfg{raw: []byte(`{"enabled":false}`)},
		Clock:      &fakeClock{now: baseTime},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || ok {
		t.Fatalf("expected disabled PAT rejection, got ok=%v err=%v", ok, err)
	}
}

func TestLastUsedThrottleAndQuiesceDrain(t *testing.T) {
	baseTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: baseTime}
	st := newFakeStore()
	raw, prefix, hash, _ := GenerateToken(nil)
	st.byHash[hash] = api.TokenRecord{
		TokenID:     "tok-drain",
		AccountID:   "acct-2",
		UID:         7,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      []string{"feed:read"},
		ExpiresAt:   baseTime.Add(24 * time.Hour).UnixMilli(),
	}

	res, err := New(Options{
		Store:         st,
		Clock:         clk,
		FlushInterval: time.Hour, // relies on Quiesce to drain deterministically
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app, err := host.New(host.Plan{
		Units: []host.Unit{res.Unit("domains.pats.resolver")},
	}, host.Options{ShutdownTimeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	// First call records pending lastUsedAt at T0.
	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || !ok {
		t.Fatalf("first resolve failed: ok=%v err=%v", ok, err)
	}
	// Second call 10s later is throttled (default flush window is 60s).
	clk.Advance(10 * time.Second)
	if _, ok, err := res.Resolve(t.Context(), raw); err != nil || !ok {
		t.Fatalf("second resolve failed: ok=%v err=%v", ok, err)
	}
	// Stop triggers Quiesce -> drains pending T0 write cleanly before returning.
	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}

	st.mu.Lock()
	gotTS := st.lastUsedHits["tok-drain"]
	st.mu.Unlock()
	if gotTS != baseTime.UnixMilli() {
		t.Fatalf("expected throttled drained lastUsedAt=%d, got %d", baseTime.UnixMilli(), gotTS)
	}
}
