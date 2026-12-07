package registry_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/storage/internal/registry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type memTopoStore struct {
	mu  sync.Mutex
	dir string
	doc *storage.TopologyDocument
}

func (m *memTopoStore) ConfigPath(context.Context) (string, error) { return m.dir + "/topology.json", nil }
func (m *memTopoStore) DataDir(context.Context) (string, error)    { return m.dir, nil }
func (m *memTopoStore) Exists(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.doc != nil, nil
}
func (m *memTopoStore) DefaultTopology(context.Context) (storage.TopologyDocument, error) {
	return storage.TopologyDocument{
		Version: storage.TopologyVersion,
		Stores: map[string]storage.StoreSpec{
			"config-mem": {Kind: storage.KindDatastore, Driver: "mem", Label: "Config"},
			"data-mem":   {Kind: storage.KindDatastore, Driver: "mem", Label: "Data"},
			"audit-mem":  {Kind: storage.KindDatastore, Driver: "mem", Label: "Audit"},
			"mem-cache":  {Kind: storage.KindCache, Driver: "mem"},
			"mem-blob":   {Kind: storage.KindBlob, Driver: "mem"},
			"mem-pubsub": {Kind: storage.KindPubSub, Driver: "mem"},
		},
		Roles: storage.RoleBindings{
			Config: "config-mem",
			Data:   "data-mem",
			Audit:  "audit-mem",
			Jobs:   "data-mem",
			Cache:  "mem-cache",
			Blob:   "mem-blob",
			PubSub: "mem-pubsub",
		},
		Bindings: map[string]storage.DomainBinding{},
	}, nil
}
func (m *memTopoStore) Load(context.Context) (*storage.TopologyDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.doc == nil {
		return nil, nil
	}
	c := m.doc.Clone()
	return &c, nil
}
func (m *memTopoStore) Save(_ context.Context, doc storage.TopologyDocument) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := doc.Clone()
	m.doc = &c
	return nil
}
func (m *memTopoStore) Rollback(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.doc = nil
	return nil
}
func (m *memTopoStore) EnvOverrides(context.Context) []string { return nil }

type memDSDriver struct{}

func (memDSDriver) Meta() storage.DriverMeta {
	return storage.DriverMeta{Driver: "mem", SlotID: "datastore:mem", Kind: storage.KindDatastore, DisplayName: "In-Memory"}
}
func (memDSDriver) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok", EngineVersion: "mem-1"}
}
func (memDSDriver) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	st := memstore.New(id)
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindDatastore,
		Driver:        "mem",
		EngineVersion: "mem-1",
		Datastore:     st,
		Ping:          st.Ping,
		Close:         st.Close,
	}, nil
}

func TestMultiStoreRegistryIsolationAndLiveSwitch(t *testing.T) {
	ctx := context.Background()
	topoStore := &memTopoStore{dir: t.TempDir()}

	var drivers registry.DriverCollection
	if err := drivers.Add(memDSDriver{}); err != nil {
		t.Fatalf("add driver: %v", err)
	}

	var descs registry.DescriptorCollection
	_ = descs.Add(storage.DomainDescriptor{
		OwnerID:     "domains.runtimeconfig",
		Group:       "control",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"runtime-settings"},
		Order:       10,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			return ds.EnsureSchema(ctx, datastore.SchemaSpec{
				Collection: "runtime-settings",
				Indexes:    []datastore.IndexSpec{{Name: "uniq_ns", Keys: []datastore.IndexKey{{Field: "namespace"}}, Unique: true}},
			})
		},
	})
	_ = descs.Add(storage.DomainDescriptor{
		OwnerID:     "domains.spaces",
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"kb_spaces"},
		TxPartners:  []string{"domains.acl"},
		Order:       20,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			return ds.EnsureSchema(ctx, datastore.SchemaSpec{
				Collection: "kb_spaces",
				Indexes:    []datastore.IndexSpec{{Name: "uniq_space", Keys: []datastore.IndexKey{{Field: "spaceId"}}, Unique: true}},
			})
		},
	})
	_ = descs.Add(storage.DomainDescriptor{
		OwnerID:     "domains.acl",
		Group:       "access",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"acl_rules"},
		TxPartners:  []string{"domains.spaces"},
		Order:       21,
	})

	reg := registry.New(topoStore, nil, &drivers, &descs)
	plan := host.Plan{
		Units: []host.Unit{{ID: "system.storage.registry", Init: reg.Init, Quiesce: reg.Quiesce}},
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() { _ = app.Stop(context.Background()) })

	// 1. Control plane & business data are physically isolated by default.
	router := reg.DatastoreRouter()
	cfgHandle := router.For("domains.runtimeconfig")
	spacesHandle := router.For("domains.spaces")
	if cfgHandle.StoreID() == spacesHandle.StoreID() {
		t.Fatalf("expected config and business data on separate stores, both on %q", cfgHandle.StoreID())
	}
	if !router.SameStore("domains.spaces", "domains.acl") {
		t.Fatalf("expected spaces and acl co-located by default")
	}

	// Write a setting to config store and a space to business store.
	cfgDS, _ := cfgHandle.Store()
	if err := cfgDS.Collection("runtime-settings").Insert(ctx, map[string]any{"_id": "ns1", "namespace": "pats", "version": 1}); err != nil {
		t.Fatalf("insert config: %v", err)
	}
	spDS, _ := spacesHandle.Store()
	if err := spDS.Collection("kb_spaces").Insert(ctx, map[string]any{"_id": "sp1", "spaceId": "sp1", "name": "Old Space"}); err != nil {
		t.Fatalf("insert space: %v", err)
	}

	// 2. Add a brand-new dedicated store for knowledge base live (no restart).
	added, err := reg.UpsertStore(ctx, "kb-dedicated", storage.StoreSpec{
		Kind:   storage.KindDatastore,
		Driver: "mem",
		Label:  "Dedicated KB Store",
	})
	if err != nil {
		t.Fatalf("UpsertStore kb-dedicated: %v", err)
	}
	if added.ID != "kb-dedicated" {
		t.Fatalf("unexpected added store: %+v", added)
	}

	// 3. Preview switching domains.spaces -> kb-dedicated (splits from domains.acl => Split Saga!).
	snap, err := reg.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	nextBindings := map[string]storage.DomainBinding{
		"domains.spaces": {Datastore: "kb-dedicated"},
	}
	preview, err := reg.PreviewBindings(ctx, snap.Roles, nextBindings)
	if err != nil {
		t.Fatalf("PreviewBindings: %v", err)
	}
	if !preview.Allowed || preview.RequiresRestart || len(preview.Impacts) != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if preview.Impacts[0].ConsistencyBefore != storage.ConsistencyNativeACID || preview.Impacts[0].ConsistencyAfter != storage.ConsistencySplitSaga {
		t.Fatalf("expected ACID->SplitSaga impact, got %+v", preview.Impacts[0])
	}

	// 4. Register cache-flush callback and live-apply binding switch!
	flushed := false
	spacesHandle.OnSwitch(func() { flushed = true })

	applied, err := reg.ApplyBindings(ctx, snap.Roles, nextBindings)
	if err != nil {
		t.Fatalf("ApplyBindings: %v", err)
	}
	if !applied.Applied || !applied.HotSwapped || applied.RequiresRestart || !flushed {
		t.Fatalf("expected live hot swap + cache flush, got applied=%+v flushed=%v", applied, flushed)
	}
	if spacesHandle.StoreID() != "kb-dedicated" {
		t.Fatalf("expected spaces handle on kb-dedicated, got %q", spacesHandle.StoreID())
	}
	if router.SameStore("domains.spaces", "domains.acl") {
		t.Fatalf("expected spaces and acl split after rebinding")
	}
	// Attempting co-located tx across split stores must return ErrCrossStoreTx.
	if err := router.WithinCoLocatedTx(ctx, []string{"domains.spaces", "domains.acl"}, func(context.Context) error { return nil }); !errors.Is(err, datastore.ErrCrossStoreTx) {
		t.Fatalf("expected ErrCrossStoreTx, got %v", err)
	}

	// Config store remains untouched & intact.
	cnt, err := cfgDS.Collection("runtime-settings").Count(ctx, datastore.Eq("namespace", "pats"))
	if err != nil || cnt != 1 {
		t.Fatalf("config store affected by business switch: cnt=%d err=%v", cnt, err)
	}

	// Cannot delete store while in use.
	if err := reg.DeleteStore(ctx, "kb-dedicated"); !errors.Is(err, registry.ErrStoreInUse) {
		t.Fatalf("expected ErrStoreInUse deleting bound store, got %v", err)
	}
}
