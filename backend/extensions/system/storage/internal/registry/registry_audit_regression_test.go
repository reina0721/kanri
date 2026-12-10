package registry_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/storage/internal/registry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type stubPubSubBroker struct {
	mu   sync.Mutex
	subs map[string][]func(context.Context, []byte)
}

func newStubPubSubBroker() *stubPubSubBroker {
	return &stubPubSubBroker{subs: make(map[string][]func(context.Context, []byte))}
}

func (b *stubPubSubBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	fns := append([]func(context.Context, []byte){}, b.subs[channel]...)
	b.mu.Unlock()
	for _, fn := range fns {
		fn(ctx, payload)
	}
	return nil
}

func (b *stubPubSubBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	b.subs[channel] = append(b.subs[channel], handler)
	b.mu.Unlock()
	return func() {}, nil
}

var _ realtime.Broker = (*stubPubSubBroker)(nil)

type stubPubSubDriver struct {
	mu      sync.Mutex
	created []*stubPubSubBroker
}

func (d *stubPubSubDriver) Meta() storage.DriverMeta {
	return storage.DriverMeta{Driver: "mem", SlotID: "pubsub:mem", Kind: storage.KindPubSub, DisplayName: "MemPubSub"}
}
func (d *stubPubSubDriver) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok"}
}
func (d *stubPubSubDriver) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	b := newStubPubSubBroker()
	d.mu.Lock()
	d.created = append(d.created, b)
	d.mu.Unlock()
	return storage.OpenedStore{
		ID:     id,
		Kind:   storage.KindPubSub,
		Driver: "mem",
		PubSub: b,
	}, nil
}

// plainDS wraps a datastore.Store while intentionally hiding GuardedInserter and ReadBatcher.
type plainDS struct{ inner datastore.Store }

func (p plainDS) ID() string                                                      { return p.inner.ID() }
func (p plainDS) Driver() string                                                  { return p.inner.Driver() }
func (p plainDS) Collection(name string) datastore.Collection                     { return p.inner.Collection(name) }
func (p plainDS) WithinTx(ctx context.Context, fn func(context.Context) error) error { return p.inner.WithinTx(ctx, fn) }
func (p plainDS) InTx(ctx context.Context) bool                                   { return p.inner.InTx(ctx) }
func (p plainDS) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error { return p.inner.EnsureSchema(ctx, spec) }
func (p plainDS) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return p.inner.InspectSchema(ctx, spec)
}
func (p plainDS) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	return p.inner.CollectionStats(ctx, names)
}
func (p plainDS) Ping(ctx context.Context) error          { return p.inner.Ping(ctx) }
func (p plainDS) Capabilities() datastore.Capabilities    { return p.inner.Capabilities() }
func (p plainDS) Close(ctx context.Context) error         { return p.inner.Close(ctx) }

type plainDSDriver struct{}

func (plainDSDriver) Meta() storage.DriverMeta {
	return storage.DriverMeta{Driver: "plain", SlotID: "datastore:plain", Kind: storage.KindDatastore, DisplayName: "Plain"}
}
func (plainDSDriver) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok"}
}
func (plainDSDriver) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	st := plainDS{inner: memstore.New(id)}
	return storage.OpenedStore{ID: id, Kind: storage.KindDatastore, Driver: "plain", Datastore: st}, nil
}

func TestRegistryOnSwitchNoDeadlockInPlaceUpsertCapabilitiesAndPubSubResubscribe(t *testing.T) {
	ctx := context.Background()
	topoStore := &memTopoStore{dir: t.TempDir()}

	var drivers registry.DriverCollection
	_ = drivers.Add(memDSDriver{})
	_ = drivers.Add(plainDSDriver{})
	pubsubDrv := &stubPubSubDriver{}
	_ = drivers.Add(pubsubDrv)

	var descs registry.DescriptorCollection
	_ = descs.Add(storage.DomainDescriptor{
		OwnerID:     "domains.test",
		Group:       "test",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"items"},
		Order:       10,
	})

	reg := registry.New(topoStore, nil, &drivers, &descs)
	plan := host.Plan{
		Units: []host.Unit{{ID: "system.storage.registry", Init: reg.Init, Quiesce: reg.Quiesce}},
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Stop(context.Background()) }()

	// 1. DefaultRateStoreFacade must implement admission.MultiDistributedStore (P1-8).
	if _, ok := reg.DefaultRateStoreFacade().(admission.MultiDistributedStore); !ok {
		t.Fatalf("DefaultRateStoreFacade must implement admission.MultiDistributedStore")
	}

	// 2. OnSwitch callback synchronously invoking DefaultBrokerFacade.Publish must NOT deadlock (P0-7).
	broker := reg.DefaultBrokerFacade()
	var received atomic.Int32
	unsub, err := broker.Subscribe(ctx, "test:invalidate", func(_ context.Context, _ []byte) {
		received.Add(1)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	handle := reg.DatastoreRouter().For("domains.test")
	var switchCount atomic.Int32
	handle.OnSwitch(func() {
		switchCount.Add(1)
		_ = broker.Publish(context.Background(), "test:invalidate", []byte(`{}`))
	})

	// Upsert a second datastore ("plain") and switch via ApplyBindings inside a bounded deadline.
	if _, err := reg.UpsertStore(ctx, "plain-ds", storage.StoreSpec{Kind: storage.KindDatastore, Driver: "plain"}); err != nil {
		t.Fatal(err)
	}
	snap, err := reg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, applyErr := reg.ApplyBindings(ctx, snap.Roles, map[string]storage.DomainBinding{
			"domains.test": {Datastore: "plain-ds"},
		})
		done <- applyErr
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ApplyBindings failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("ApplyBindings deadlocked when OnSwitch invoked broker.Publish")
	}
	if switchCount.Load() != 1 || received.Load() != 1 {
		t.Fatalf("expected 1 switch and 1 broker message, got switch=%d msg=%d", switchCount.Load(), received.Load())
	}

	// 3. observedStore must NOT expose GuardedInserter/ReadBatcher when inner store lacks them (P0-8).
	st, err := handle.Store()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(datastore.GuardedInserter); ok {
		t.Fatalf("observedStore falsely exposed GuardedInserter for plainDS")
	}
	if _, ok := st.(datastore.ReadBatcher); ok {
		t.Fatalf("observedStore falsely exposed ReadBatcher for plainDS")
	}
	// Verify fallback batch helpers on observedPlain do NOT recurse infinitely.
	if err := datastore.EnsureSchemas(ctx, st, []datastore.SchemaSpec{{Collection: "items"}}); err != nil {
		t.Fatalf("EnsureSchemas fallback on observedPlain failed: %v", err)
	}

	// 4. In-place UpsertStore on the same storeID must still invoke OnSwitch (P1-9).
	if _, err := reg.UpsertStore(ctx, "plain-ds", storage.StoreSpec{Kind: storage.KindDatastore, Driver: "plain", Label: "Updated"}); err != nil {
		t.Fatal(err)
	}
	if switchCount.Load() != 2 {
		t.Fatalf("expected in-place UpsertStore to trigger OnSwitch, got count=%d", switchCount.Load())
	}

	// 5. Hot-swapping KindPubSub via UpsertStore must re-subscribe tracked listeners (P2).
	if _, err := reg.UpsertStore(ctx, "mem-pubsub", storage.StoreSpec{Kind: storage.KindPubSub, Driver: "mem", Label: "Swapped"}); err != nil {
		t.Fatal(err)
	}
	before := received.Load()
	if err := broker.Publish(ctx, "test:invalidate", []byte(`{"after":"swap"}`)); err != nil {
		t.Fatal(err)
	}
	if received.Load() != before+1 {
		t.Fatalf("expected tracked subscriber to receive publish after KindPubSub hot-swap")
	}
}
