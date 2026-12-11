package bus_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/platform/domainevents/internal/bus"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func TestTransactionalOutboxRollbackCommitRetryAndDeadLetter(t *testing.T) {
	ctx := context.Background()
	clk := &fakeClock{now: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	ds := memstore.New("outbox-test")
	if err := bus.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	router := memstore.NewRouter(ds, nil)

	var okHits atomic.Int32
	var flakyHits atomic.Int32
	listeners := bus.NewListeners()
	if err := listeners.AddListener(domainevents.Listener{
		ID:         "ok-listener",
		EventTypes: []string{"node.updated"},
		Handle: func(_ context.Context, _ domainevents.Event) error {
			okHits.Add(1)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := listeners.AddListener(domainevents.Listener{
		ID:         "flaky-listener",
		EventTypes: []string{"node.updated"},
		Handle: func(_ context.Context, _ domainevents.Event) error {
			if flakyHits.Add(1) == 1 {
				return errors.New("temporary downstream failure")
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	b := bus.New(bus.Options{
		Listeners: listeners,
		Handle:    router.For(bus.OwnerID),
		Clock:     clk,
	})
	providers := bus.NewSettingsProviders()
	if err := providers.AddSettingsProvider(domainevents.SettingsProvider{
		ID: "test-cfg",
		Load: func(context.Context) (domainevents.OutboxSettings, bool, error) {
			cfg := domainevents.DefaultOutboxSettings()
			cfg.MaxAttempts = 2
			return cfg, true, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	b.SetSettingsProviders(providers)

	// 1. Rolled-back transaction must leave ZERO outbox rows and trigger ZERO listeners.
	_ = ds.WithinTx(ctx, func(txCtx context.Context) error {
		if err := b.Publish(txCtx, domainevents.Event{Type: "node.updated", SpaceID: "sp1", NodeID: "n1"}); err != nil {
			t.Fatalf("Publish in aborted tx: %v", err)
		}
		return errors.New("abort tx")
	})
	n, err := b.FlushOnce(ctx)
	if err != nil || n != 0 || okHits.Load() != 0 || flakyHits.Load() != 0 {
		t.Fatalf("aborted tx should not deliver: n=%d ok=%d flaky=%d err=%v", n, okHits.Load(), flakyHits.Load(), err)
	}

	// 2. Committed transaction persists outbox row; first flush succeeds for ok-listener and schedules retry for flaky-listener.
	if err := ds.WithinTx(ctx, func(txCtx context.Context) error {
		return b.Publish(txCtx, domainevents.Event{Type: "node.updated", SpaceID: "sp1", NodeID: "n2", Payload: map[string]any{"v": 2}})
	}); err != nil {
		t.Fatalf("WithinTx commit: %v", err)
	}
	n, err = b.FlushOnce(ctx)
	if err != nil || n != 1 {
		t.Fatalf("FlushOnce #1: n=%d err=%v", n, err)
	}
	if okHits.Load() != 1 || flakyHits.Load() != 1 {
		t.Fatalf("after flush #1 expected ok=1 flaky=1, got ok=%d flaky=%d", okHits.Load(), flakyHits.Load())
	}

	// 3. Advance clock past backoff; second flush retries ONLY flaky-listener (ok-listener stays 1!).
	clk.now = clk.now.Add(5 * time.Second)
	n, err = b.FlushOnce(ctx)
	if err != nil || n != 1 {
		t.Fatalf("FlushOnce #2: n=%d err=%v", n, err)
	}
	if okHits.Load() != 1 || flakyHits.Load() != 2 {
		t.Fatalf("after flush #2 expected ok=1 flaky=2 (idempotent ok-listener), got ok=%d flaky=%d", okHits.Load(), flakyHits.Load())
	}

	// 4. Always-failing listener exhausts maxAttempts=2 and lands in dead_letter.
	alwaysFail := bus.NewListeners()
	_ = alwaysFail.AddListener(domainevents.Listener{
		ID: "broken",
		Handle: func(context.Context, domainevents.Event) error {
			return errors.New("permanent failure")
		},
	})
	b2 := bus.New(bus.Options{Listeners: alwaysFail, Handle: router.For(bus.OwnerID), Clock: clk})
	b2.SetSettingsProviders(providers)
	if err := b2.Publish(ctx, domainevents.Event{ID: "evt_dlq_1", Type: "node.deleted"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.FlushOnce(ctx); err != nil {
		t.Fatal(err)
	}
	clk.now = clk.now.Add(5 * time.Second)
	if _, err := b2.FlushOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Status string `ds:"status"`
	}
	found, err := ds.Collection(bus.OutboxCollection).FindOne(ctx, datastore.Eq("eventId", "evt_dlq_1"), &doc)
	if err != nil || !found || doc.Status != "dead_letter" {
		t.Fatalf("expected dead_letter status, got found=%v status=%q err=%v", found, doc.Status, err)
	}
}

func TestOutboxHostUnitStartAndQuiesceCleanly(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("outbox-host")
	if err := bus.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	var delivered atomic.Int32
	listeners := bus.NewListeners()
	_ = listeners.AddListener(domainevents.Listener{
		ID: "l1",
		Handle: func(context.Context, domainevents.Event) error {
			delivered.Add(1)
			return nil
		},
	})
	b := bus.New(bus.Options{
		Listeners: listeners,
		Handle:    memstore.NewRouter(ds, nil).For(bus.OwnerID),
	})
	h, err := host.New(host.Plan{Units: []host.Unit{b.Unit("platform.domainevents.bus")}}, host.Options{ShutdownTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Publish(ctx, domainevents.Event{Type: "space.created", SpaceID: "sp-1"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for delivered.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if delivered.Load() != 1 {
		t.Fatalf("expected async outbox delivery=1, got %d", delivered.Load())
	}
	if err := h.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
