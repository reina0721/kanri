package tickets_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/tickets"
)

type disabledCache struct{}

func (disabledCache) Get(context.Context, string) ([]byte, bool, error)  { return nil, false, nil }
func (disabledCache) Set(context.Context, string, []byte, time.Duration) error { return nil }
func (disabledCache) Delete(context.Context, ...string) error            { return nil }
func (disabledCache) Enabled() bool                                      { return false }

type memRemoteCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memRemoteCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	return v, ok, nil
}
func (m *memRemoteCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = append([]byte(nil), val...)
	return nil
}
func (m *memRemoteCache) Delete(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.data, k)
	}
	return nil
}

type dynamicRouter struct {
	mu    sync.RWMutex
	store cache.RemoteStore
}

func (r *dynamicRouter) For(string) cache.RemoteStore {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.store
}

func (r *dynamicRouter) set(s cache.RemoteStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.store = s
}

func TestLazyCacheRouterResolvesPostInitAndRespectsDisabledMemoryDriver(t *testing.T) {
	ctx := context.Background()
	router := &dynamicRouter{} // nil at construction time, mimicking pre-Init assembly!

	nodeA, err := tickets.NewStore(tickets.Options{CacheRouter: router, OwnerID: "domains.gateway"})
	if err != nil {
		t.Fatal(err)
	}
	nodeB, err := tickets.NewStore(tickets.Options{CacheRouter: router, OwnerID: "domains.gateway"})
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Disabled memory cache (Enabled()==false) falls back to local store so single-node tickets work.
	router.set(disabledCache{})
	grantLocal, err := nodeA.Issue(ctx, "acct-1", 1, []string{"user:acct-1"})
	if err != nil {
		t.Fatalf("Issue with disabled remote cache: %v", err)
	}
	if rec, ok := nodeA.Redeem(ctx, grantLocal.Ticket); !ok || rec.AccountID != "acct-1" {
		t.Fatalf("expected local fallback redeem to succeed: ok=%v rec=%+v", ok, rec)
	}

	// Case 2: After Init attaches a live distributed remote cache, Node A issues and Node B redeems cross-replica.
	router.set(&memRemoteCache{data: map[string][]byte{}})
	grantDist, err := nodeA.Issue(ctx, "acct-2", 2, []string{"space:sp-1"})
	if err != nil {
		t.Fatalf("Issue with active remote cache: %v", err)
	}
	if rec, ok := nodeB.Redeem(ctx, grantDist.Ticket); !ok || rec.AccountID != "acct-2" {
		t.Fatalf("expected cross-replica redeem on nodeB to succeed: ok=%v rec=%+v", ok, rec)
	}
	// Single-use: second redeem fails.
	if _, ok := nodeB.Redeem(ctx, grantDist.Ticket); ok {
		t.Fatal("expected second redeem of same ticket to fail")
	}
}
