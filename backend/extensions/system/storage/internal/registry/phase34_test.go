package registry

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type fakeTopoStore struct {
	mu  sync.Mutex
	doc storage.TopologyDocument
}

func (f *fakeTopoStore) ConfigPath(context.Context) (string, error)    { return "topology.json", nil }
func (f *fakeTopoStore) DataDir(context.Context) (string, error)       { return "", nil }
func (f *fakeTopoStore) Exists(context.Context) (bool, error)          { return true, nil }
func (f *fakeTopoStore) EnvOverrides(context.Context) []string         { return nil }
func (f *fakeTopoStore) Rollback(context.Context) error                { return nil }
func (f *fakeTopoStore) DefaultTopology(context.Context) (storage.TopologyDocument, error) {
	return f.doc.Clone(), nil
}
func (f *fakeTopoStore) Load(context.Context) (*storage.TopologyDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.doc.Clone()
	return &c, nil
}
func (f *fakeTopoStore) Save(_ context.Context, doc storage.TopologyDocument) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.doc = doc.Clone()
	return nil
}

func TestDeleteStoreBlocksUnboundGroupMembers(t *testing.T) {
	doc := storage.TopologyDocument{
		Version: storage.TopologyVersion,
		Stores: map[string]storage.StoreSpec{
			"ds_main":     {Kind: storage.KindDatastore, Driver: "mem"},
			"ds_rep":      {Kind: storage.KindDatastore, Driver: "mem"},
			"ds_standby":  {Kind: storage.KindDatastore, Driver: "mem"},
			"blob_main":   {Kind: storage.KindBlob, Driver: "mem"},
			"blob_stand":  {Kind: storage.KindBlob, Driver: "mem"},
			"cache_main":  {Kind: storage.KindCache, Driver: "mem"},
			"pubsub_main": {Kind: storage.KindPubSub, Driver: "mem"},
		},
		Roles: storage.RoleBindings{
			Config: "ds_main",
			Data:   "ds_main",
			Audit:  "ds_main",
			Cache:  "cache_main",
			Blob:   "blob_main",
			PubSub: "pubsub_main",
		},
		// Unbound groups: neither group ID is referenced by Roles or Bindings.
		BlobGroups: map[string]storage.BlobGroupSpec{
			"grp_blob_unbound": {
				Mode:            "active_standby",
				PrimaryStoreID:  "blob_main",
				ReplicaStoreIDs: []string{"blob_stand"},
			},
		},
		DatastoreGroups: map[string]storage.DatastoreGroupSpec{
			"grp_ds_unbound": {
				PrimaryStoreID:      "ds_main",
				ReadReplicaStoreIDs: []string{"ds_rep"},
				StandbyStoreID:      "ds_standby",
				ReadPreference:      "prefer_replica",
			},
		},
	}
	reg := NewWithCatalog(&fakeTopoStore{doc: doc}, nil, NewDriverCatalog(&DriverCollection{}), &DescriptorCollection{})
	reg.doc = doc.Clone()

	for _, id := range []string{"blob_stand", "ds_rep", "ds_standby"} {
		err := reg.DeleteStore(context.Background(), id)
		if !errors.Is(err, ErrStoreInUse) {
			t.Fatalf("DeleteStore(%q) expected ErrStoreInUse, got %v", id, err)
		}
	}
}

type fakePresignBlob struct {
	id         string
	presignURL string
	presignErr error
	deleted    []string
}

func (f *fakePresignBlob) DriverName() string { return "fake" }
func (f *fakePresignBlob) PutObject(context.Context, objectstore.PutInput) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (f *fakePresignBlob) GetObject(context.Context, objectstore.GetInput) (objectstore.GetOutput, error) {
	return objectstore.GetOutput{}, objectstore.ErrNotFound
}
func (f *fakePresignBlob) HeadObject(context.Context, string) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (f *fakePresignBlob) DeleteObject(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}
func (f *fakePresignBlob) ListPrefix(context.Context, string, int, string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (f *fakePresignBlob) PresignPut(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (f *fakePresignBlob) PresignGet(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	if f.presignErr != nil {
		return objectstore.PresignGrant{}, f.presignErr
	}
	return objectstore.PresignGrant{URL: f.presignURL, Method: "GET", ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func (f *fakePresignBlob) InitMultipart(context.Context, string, string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{}, nil
}
func (f *fakePresignBlob) PresignUploadPart(context.Context, string, string, int32, time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (f *fakePresignBlob) CompleteMultipart(context.Context, string, string, []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (f *fakePresignBlob) AbortMultipart(context.Context, string, string) error { return nil }

func TestBlobHandleActiveStandbyFailoverAndDeletePropagation(t *testing.T) {
	primary := &fakePresignBlob{id: "primary", presignErr: errors.New("s3 503")}
	standby := &fakePresignBlob{id: "standby", presignURL: "https://standby.example/obj"}

	h := newBlobHandle("domains.blobs")
	h.swap(&blobRouteSlot{
		mode:          "active_standby",
		primaryID:     "primary",
		primary:       primary,
		readFailover:  true,
		readFallbacks: []blobMember{{storeID: "standby", store: standby}},
		syncReplicas:  []blobMember{{storeID: "standby", store: standby}},
	})

	grant, err := h.PresignGet(context.Background(), objectstore.PresignInput{Key: "blobs/aa/bb/cc", Expires: time.Minute})
	if err != nil {
		t.Fatalf("PresignGet expected failover success, got %v", err)
	}
	if grant.URL != "https://standby.example/obj" {
		t.Fatalf("PresignGet returned %q, want standby URL", grant.URL)
	}

	if err := h.DeleteObject(context.Background(), "blobs/aa/bb/cc"); err != nil {
		t.Fatalf("DeleteObject failed: %v", err)
	}
	if len(primary.deleted) != 1 || primary.deleted[0] != "blobs/aa/bb/cc" {
		t.Fatalf("expected primary delete, got %v", primary.deleted)
	}
	if len(standby.deleted) != 1 || standby.deleted[0] != "blobs/aa/bb/cc" {
		t.Fatalf("expected single deduplicated standby delete, got %v", standby.deleted)
	}
}

type countingDSWrapper struct {
	datastore.Store
	reads  atomic.Int64
	writes atomic.Int64
	fail   atomic.Bool
}

func (w *countingDSWrapper) Collection(name string) datastore.Collection {
	return &countingColWrapper{Collection: w.Store.Collection(name), parent: w}
}

type countingColWrapper struct {
	datastore.Collection
	parent *countingDSWrapper
}

func (c *countingColWrapper) FindOne(ctx context.Context, f datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	c.parent.reads.Add(1)
	if c.parent.fail.Load() {
		return false, errors.New("replica down")
	}
	return c.Collection.FindOne(ctx, f, out, opts...)
}

func (c *countingColWrapper) Insert(ctx context.Context, doc any) error {
	c.parent.writes.Add(1)
	return c.Collection.Insert(ctx, doc)
}

func TestDSHandleReadReplicaRouting(t *testing.T) {
	ctx := context.Background()
	primary := &countingDSWrapper{Store: memstore.New("primary")}
	rep1 := &countingDSWrapper{Store: memstore.New("rep1")}
	rep2 := &countingDSWrapper{Store: memstore.New("rep2")}

	_ = primary.Store.Collection("items").Insert(ctx, map[string]any{"_id": "1", "src": "primary"})
	_ = rep1.Store.Collection("items").Insert(ctx, map[string]any{"_id": "1", "src": "rep1"})
	_ = rep2.Store.Collection("items").Insert(ctx, map[string]any{"_id": "1", "src": "rep2"})

	h := newDSHandle("domains.notes")
	h.swapSlot(&activeDatastoreSlot{
		storeID: "primary",
		primary: primary,
		readReplicas: []replicaSlot{
			{storeID: "rep1", store: rep1},
			{storeID: "rep2", store: rep2},
		},
		readPref: "prefer_replica",
	})

	ds, err := h.Store()
	if err != nil {
		t.Fatal(err)
	}

	// Write must ALWAYS go to primary.
	if err := ds.Collection("items").Insert(ctx, map[string]any{"_id": "2", "src": "new"}); err != nil {
		t.Fatal(err)
	}
	if primary.writes.Load() != 1 || rep1.writes.Load() != 0 || rep2.writes.Load() != 0 {
		t.Fatalf("write routing mismatch: p=%d r1=%d r2=%d", primary.writes.Load(), rep1.writes.Load(), rep2.writes.Load())
	}

	// WithOnePrimaryRead must ALWAYS go to primary.
	var doc map[string]any
	if _, err := ds.Collection("items").FindOne(ctx, datastore.Eq("_id", "1"), &doc, datastore.WithOnePrimaryRead()); err != nil {
		t.Fatal(err)
	}
	if doc["src"] != "primary" {
		t.Fatalf("expected primary read, got %v", doc["src"])
	}

	// Non-primary reads round-robin across rep1 and rep2.
	var seen1, seen2 bool
	for i := 0; i < 4; i++ {
		var rdoc map[string]any
		if _, err := ds.Collection("items").FindOne(ctx, datastore.Eq("_id", "1"), &rdoc); err != nil {
			t.Fatal(err)
		}
		if rdoc["src"] == "rep1" {
			seen1 = true
		}
		if rdoc["src"] == "rep2" {
			seen2 = true
		}
	}
	if !seen1 || !seen2 {
		t.Fatalf("expected round-robin across both replicas: seen1=%v seen2=%v", seen1, seen2)
	}

	// When both replicas fail, reads fall back to primary.
	rep1.fail.Store(true)
	rep2.fail.Store(true)
	var fbDoc map[string]any
	if _, err := ds.Collection("items").FindOne(ctx, datastore.Eq("_id", "1"), &fbDoc); err != nil {
		t.Fatalf("expected fallback to primary on replica failure, got %v", err)
	}
	if fbDoc["src"] != "primary" {
		t.Fatalf("expected fallback primary doc, got %v", fbDoc["src"])
	}
}
