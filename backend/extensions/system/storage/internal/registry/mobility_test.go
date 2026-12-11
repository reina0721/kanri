package registry_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/storage/internal/registry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type stubBlobStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	failGet atomic.Bool
}

func newStubBlobStore() *stubBlobStore {
	return &stubBlobStore{objects: make(map[string][]byte)}
}

func (s *stubBlobStore) DriverName() string { return "mem" }
func (s *stubBlobStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	s.mu.Lock()
	s.objects[in.Key] = b
	s.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))}, nil
}
func (s *stubBlobStore) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	if s.failGet.Load() {
		return objectstore.GetOutput{}, errors.New("simulated io failure")
	}
	s.mu.Lock()
	b, ok := s.objects[in.Key]
	s.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{
		Body:          io.NopCloser(bytes.NewReader(b)),
		Info:          objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))},
		ContentLength: int64(len(b)),
	}, nil
}
func (s *stubBlobStore) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	if s.failGet.Load() {
		return objectstore.ObjectInfo{}, errors.New("simulated io failure")
	}
	s.mu.Lock()
	b, ok := s.objects[key]
	s.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(b))}, nil
}
func (s *stubBlobStore) DeleteObject(_ context.Context, key string) error {
	s.mu.Lock()
	delete(s.objects, key)
	s.mu.Unlock()
	return nil
}
func (s *stubBlobStore) ListPrefix(_ context.Context, _ string, _ int, _ string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (s *stubBlobStore) PresignPut(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (s *stubBlobStore) PresignGet(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (s *stubBlobStore) InitMultipart(_ context.Context, key, _ string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{Key: key, UploadID: "u1"}, nil
}
func (s *stubBlobStore) PresignUploadPart(_ context.Context, _, _ string, _ int32, _ time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (s *stubBlobStore) CompleteMultipart(_ context.Context, key, _ string, _ []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{Key: key}, nil
}
func (s *stubBlobStore) AbortMultipart(_ context.Context, _, _ string) error { return nil }

type stubBlobDriver struct {
	mu     sync.Mutex
	stores map[string]*stubBlobStore
}

func (d *stubBlobDriver) Meta() storage.DriverMeta {
	return storage.DriverMeta{Driver: "mem", SlotID: "blob:mem", Kind: storage.KindBlob, DisplayName: "MemBlob"}
}
func (d *stubBlobDriver) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok"}
}
func (d *stubBlobDriver) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	d.mu.Lock()
	if d.stores == nil {
		d.stores = map[string]*stubBlobStore{}
	}
	st, ok := d.stores[id]
	if !ok {
		st = newStubBlobStore()
		d.stores[id] = st
	}
	d.mu.Unlock()
	return storage.OpenedStore{ID: id, Kind: storage.KindBlob, Driver: "mem", Blob: st}, nil
}

type stubCacheStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newStubCacheStore() *stubCacheStore { return &stubCacheStore{data: map[string][]byte{}} }
func (c *stubCacheStore) Enabled() bool  { return true }
func (c *stubCacheStore) IsActive() bool { return true }
func (c *stubCacheStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	v, ok := c.data[key]
	c.mu.Unlock()
	return v, ok, nil
}
func (c *stubCacheStore) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	c.mu.Lock()
	c.data[key] = append([]byte(nil), value...)
	c.mu.Unlock()
	return nil
}
func (c *stubCacheStore) Delete(_ context.Context, keys ...string) error {
	c.mu.Lock()
	for _, k := range keys {
		delete(c.data, k)
	}
	c.mu.Unlock()
	return nil
}

type stubCacheDriver struct {
	mu     sync.Mutex
	stores map[string]*stubCacheStore
}

func (d *stubCacheDriver) Meta() storage.DriverMeta {
	return storage.DriverMeta{Driver: "mem", SlotID: "cache:mem", Kind: storage.KindCache, DisplayName: "MemCache"}
}
func (d *stubCacheDriver) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok"}
}
func (d *stubCacheDriver) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	d.mu.Lock()
	if d.stores == nil {
		d.stores = map[string]*stubCacheStore{}
	}
	st, ok := d.stores[id]
	if !ok {
		st = newStubCacheStore()
		d.stores[id] = st
	}
	d.mu.Unlock()
	return storage.OpenedStore{ID: id, Kind: storage.KindCache, Driver: "mem", Cache: st}, nil
}

var _ cache.RemoteStore = (*stubCacheStore)(nil)

func TestBlobGroupsLifecycleCacheDrainAndLivePubSubBridge(t *testing.T) {
	ctx := context.Background()
	topoStore := &memTopoStore{dir: t.TempDir()}

	var drivers registry.DriverCollection
	_ = drivers.Add(memDSDriver{})
	blobDrv := &stubBlobDriver{}
	_ = drivers.Add(blobDrv)
	cacheDrv := &stubCacheDriver{}
	_ = drivers.Add(cacheDrv)
	pubsubDrv := &stubPubSubDriver{}
	_ = drivers.Add(pubsubDrv)

	var descs registry.DescriptorCollection
	_ = descs.Add(storage.DomainDescriptor{
		OwnerID:     "domains.blobs",
		Group:       "storage",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore, storage.KindBlob, storage.KindCache, storage.KindPubSub},
		Order:       10,
	})

	reg := registry.New(topoStore, nil, &drivers, &descs)
	providers := registry.NewSettingsProviders()
	_ = providers.AddSettingsProvider(storage.SettingsProvider{
		ID: "test",
		Load: func(context.Context) (storage.RuntimeSettings, bool, error) {
			s := storage.DefaultRuntimeSettings()
			s.Mobility.CacheDrainGraceSeconds = 2
			s.Mobility.PubSubBridgeSeconds = 2
			return s, true, nil
		},
	})
	reg.SetSettingsProviders(providers)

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
	t.Cleanup(func() { _ = app.Stop(context.Background()) })

	// Seed an object in original primary blob store ("mem-blob").
	blobStore, err := reg.BlobRouter().For("domains.blobs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blobStore.PutObject(ctx, objectstore.PutInput{
		Key:  "cas/legacy",
		Body: bytes.NewReader([]byte("legacy-data")),
		Size: 11,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Add second idle blob store ("blob-b"), verify Lifecycle == idle while mem-blob == active.
	addedBlob, err := reg.UpsertStore(ctx, "blob-b", storage.StoreSpec{
		Kind:   storage.KindBlob,
		Driver: "mem",
		Config: map[string]any{"budgetBytes": int64(1024 * 1024)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if addedBlob.Lifecycle != storage.LifecycleIdle {
		t.Fatalf("expected new unbound store lifecycle=idle, got %q", addedBlob.Lifecycle)
	}

	// 2. Create read_fallback BlobGroup (primary=blob-b, fallback=[mem-blob]) and bind RoleBlob -> grp-migrate.
	if _, err := reg.UpsertBlobGroup(ctx, "grp-migrate", storage.BlobGroupSpec{
		Mode:             "read_fallback",
		PrimaryStoreID:   "blob-b",
		FallbackStoreIDs: []string{"mem-blob"},
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := reg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roles := snap.Roles
	roles.Blob = "grp-migrate"
	if _, err := reg.ApplyBindings(ctx, roles, nil); err != nil {
		t.Fatalf("bind blob group: %v", err)
	}

	// MultiPoolRouter reports physical primary store ID ("blob-b").
	mpr := reg.BlobRouter().(objectstore.MultiPoolRouter)
	if got := mpr.PrimaryStoreIDFor("domains.blobs"); got != "blob-b" {
		t.Fatalf("expected PrimaryStoreIDFor=blob-b, got %q", got)
	}
	// Reading "cas/legacy" falls back transparently to mem-blob!
	out, err := blobStore.GetObject(ctx, objectstore.GetInput{Key: "cas/legacy"})
	if err != nil {
		t.Fatalf("read_fallback GetObject failed: %v", err)
	}
	raw, _ := io.ReadAll(out.Body)
	_ = out.Body.Close()
	if string(raw) != "legacy-data" {
		t.Fatalf("unexpected fallback payload: %q", string(raw))
	}
	// Writing a new object goes to primary ("blob-b").
	if _, err := blobStore.PutObject(ctx, objectstore.PutInput{
		Key:  "cas/new",
		Body: bytes.NewReader([]byte("fresh-data")),
		Size: 10,
	}); err != nil {
		t.Fatal(err)
	}
	// Verify Lifecycle badges: blob-b == active, mem-blob == replica.
	snap2, err := reg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lcByID := map[string]storage.LifecycleState{}
	for _, s := range snap2.Stores {
		lcByID[s.ID] = s.Lifecycle
	}
	if lcByID["blob-b"] != storage.LifecycleActive || lcByID["mem-blob"] != storage.LifecycleReplica {
		t.Fatalf("unexpected lifecycles: blob-b=%q mem-blob=%q", lcByID["blob-b"], lcByID["mem-blob"])
	}

	// Telemetry on blob-b reflects atomic traffic counters without full scan.
	tel, err := reg.InspectStoreTelemetry(ctx, "blob-b")
	if err != nil {
		t.Fatal(err)
	}
	if tel.Traffic.WriteOpsTotal < 1 || tel.Traffic.IngressBytesTotal < 10 || tel.BudgetBytes != 1024*1024 {
		t.Fatalf("unexpected blob-b telemetry: %+v", tel)
	}

	// 3. Test active_standby read failover when primary fails.
	if _, err := reg.UpsertBlobGroup(ctx, "grp-migrate", storage.BlobGroupSpec{
		Mode:            "active_standby",
		PrimaryStoreID:  "blob-b",
		ReplicaStoreIDs: []string{"mem-blob"},
		ReadFailover:    true,
	}); err != nil {
		t.Fatal(err)
	}
	blobDrv.stores["blob-b"].failGet.Store(true)
	outFailover, err := blobStore.GetObject(ctx, objectstore.GetInput{Key: "cas/legacy"})
	if err != nil {
		t.Fatalf("active_standby failover failed: %v", err)
	}
	_ = outFailover.Body.Close()
	blobDrv.stores["blob-b"].failGet.Store(false)

	// 4. Test Cache live switch with dual-read drain window.
	cacheH := reg.CacheRouter().For("domains.blobs")
	if err := cacheH.Set(ctx, "k1", []byte("from-old-cache"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.UpsertStore(ctx, "cache-b", storage.StoreSpec{Kind: storage.KindCache, Driver: "mem"}); err != nil {
		t.Fatal(err)
	}
	roles.Cache = "cache-b"
	if _, err := reg.ApplyBindings(ctx, roles, nil); err != nil {
		t.Fatalf("live cache switch failed: %v", err)
	}
	// Dual-read hits draining old cache seamlessly!
	gotVal, hit, err := cacheH.Get(ctx, "k1")
	if err != nil || !hit || string(gotVal) != "from-old-cache" {
		t.Fatalf("expected dual-read hit from draining cache, got hit=%v val=%q err=%v", hit, string(gotVal), err)
	}
	// Delete invalidates both primary and draining cache.
	if err := cacheH.Delete(ctx, "k1"); err != nil {
		t.Fatal(err)
	}
	if _, hitAfterDel, _ := cacheH.Get(ctx, "k1"); hitAfterDel {
		t.Fatalf("expected key deleted from draining cache too")
	}

	// 5. Test zero-restart KindPubSub live switch + dual-publish dedup bridge!
	if _, err := reg.UpsertStore(ctx, "pubsub-b", storage.StoreSpec{Kind: storage.KindPubSub, Driver: "mem"}); err != nil {
		t.Fatal(err)
	}
	broker := reg.DefaultBrokerFacade()
	var msgCount atomic.Int32
	unsub, err := broker.Subscribe(ctx, "events:live", func(_ context.Context, _ []byte) {
		msgCount.Add(1)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	roles.PubSub = "pubsub-b"
	preview, err := reg.PreviewBindings(ctx, roles, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Allowed || preview.RequiresRestart {
		t.Fatalf("expected KindPubSub switch without restart, got preview=%+v", preview)
	}
	applied, err := reg.ApplyBindings(ctx, roles, nil)
	if err != nil {
		t.Fatalf("live PubSub switch failed: %v", err)
	}
	if !applied.HotSwapped || applied.RequiresRestart {
		t.Fatalf("expected HotSwapped=true RequiresRestart=false, got %+v", applied)
	}
	// Publish during bridge window: dual-published on new + old, deduplicated to exactly 1 delivery!
	if err := broker.Publish(ctx, "events:live", []byte(`{"id":"evt-1"}`)); err != nil {
		t.Fatal(err)
	}
	if got := msgCount.Load(); got != 1 {
		t.Fatalf("expected deduplicated single delivery during PubSub bridge, got %d", got)
	}
}
