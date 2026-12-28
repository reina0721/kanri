package store

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
)

type inactiveNoopRemoteCache struct {
	setCalls atomic.Int64
	getCalls atomic.Int64
}

func (n *inactiveNoopRemoteCache) Enabled() bool { return false }

func (n *inactiveNoopRemoteCache) Get(_ context.Context, _ string) ([]byte, bool, error) {
	n.getCalls.Add(1)
	return nil, false, nil
}

func (n *inactiveNoopRemoteCache) Set(_ context.Context, _ string, _ []byte, _ time.Duration) error {
	n.setCalls.Add(1)
	return nil
}

func (n *inactiveNoopRemoteCache) Delete(_ context.Context, _ ...string) error {
	return nil
}

type staticCacheRouter struct {
	store cache.RemoteStore
}

func (r staticCacheRouter) For(_ string) cache.RemoteStore {
	return r.store
}

func TestTicketFallbackWhenRemoteCacheInactive(t *testing.T) {
	ctx := context.Background()
	noop := &inactiveNoopRemoteCache{}
	eng := New(Deps{
		CacheRouter: staticCacheRouter{store: noop},
	})
	t.Cleanup(func() { _ = eng.Close() })

	want := collabTicket{
		SpaceID:   "spc_1",
		NodeID:    "nod_1",
		AccountID: "u_alice",
		ReadOnly:  false,
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}

	eng.storeTicket(ctx, "tok-inactive-1", want)

	if got := noop.setCalls.Load(); got != 0 {
		t.Fatalf("expected inactive remote cache Set not to be called, got %d", got)
	}

	got, ok := eng.consumeTicket(ctx, "tok-inactive-1")
	if !ok {
		t.Fatal("expected first consumeTicket to succeed from local memory fallback")
	}
	if got.SpaceID != want.SpaceID || got.NodeID != want.NodeID || got.AccountID != want.AccountID {
		t.Fatalf("unexpected ticket payload: got %+v, want %+v", got, want)
	}
	if got := noop.getCalls.Load(); got != 0 {
		t.Fatalf("expected inactive remote cache Get not to be called, got %d", got)
	}

	if _, replayOK := eng.consumeTicket(ctx, "tok-inactive-1"); replayOK {
		t.Fatal("expected second consumeTicket (replay) to be rejected")
	}
}
