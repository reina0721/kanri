package store_test

import (
	"bytes"
	"context"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

type staticDSHandle struct{ ds datastore.Store }

func (h staticDSHandle) OwnerID() string                   { return store.OwnerID }
func (h staticDSHandle) StoreID() string                   { return h.ds.ID() }
func (h staticDSHandle) Store() (datastore.Store, error)   { return h.ds, nil }
func (h staticDSHandle) OnSwitch(func()) func()            { return func() {} }

type memObjItem struct {
	data    []byte
	modTime time.Time
}

type memTestObjStore struct {
	mu   sync.Mutex
	objs map[string]memObjItem
}

func newMemTestObjStore() *memTestObjStore {
	return &memTestObjStore{objs: map[string]memObjItem{}}
}

func (m *memTestObjStore) DriverName() string { return "mem" }
func (m *memTestObjStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	now := time.Now().UTC()
	m.mu.Lock()
	m.objs[in.Key] = memObjItem{data: b, modTime: now}
	m.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b)), LastModified: now}, nil
}
func (m *memTestObjStore) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	m.mu.Lock()
	it, ok := m.objs[in.Key]
	m.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{
		Body:          io.NopCloser(bytes.NewReader(it.data)),
		Info:          objectstore.ObjectInfo{Key: in.Key, Size: int64(len(it.data)), LastModified: it.modTime},
		ContentLength: int64(len(it.data)),
	}, nil
}
func (m *memTestObjStore) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	m.mu.Lock()
	it, ok := m.objs[key]
	m.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(it.data)), LastModified: it.modTime}, nil
}
func (m *memTestObjStore) DeleteObject(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.objs, key)
	m.mu.Unlock()
	return nil
}
func (m *memTestObjStore) DeleteObjects(_ context.Context, keys []string) (int, error) {
	m.mu.Lock()
	n := 0
	for _, k := range keys {
		if _, ok := m.objs[k]; ok {
			delete(m.objs, k)
			n++
		}
	}
	m.mu.Unlock()
	return n, nil
}
func (m *memTestObjStore) ListPrefix(_ context.Context, prefix string, _ int, _ string) (objectstore.ListOutput, error) {
	m.mu.Lock()
	keys := make([]string, 0, len(m.objs))
	for k := range m.objs {
		if prefix == "" || strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]objectstore.ObjectInfo, 0, len(keys))
	for _, k := range keys {
		it := m.objs[k]
		out = append(out, objectstore.ObjectInfo{Key: k, Size: int64(len(it.data)), LastModified: it.modTime})
	}
	m.mu.Unlock()
	return objectstore.ListOutput{Objects: out}, nil
}
func (m *memTestObjStore) PresignPut(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memTestObjStore) PresignGet(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memTestObjStore) InitMultipart(_ context.Context, key, _ string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{Key: key, UploadID: "u1"}, nil
}
func (m *memTestObjStore) PresignUploadPart(context.Context, string, string, int32, time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memTestObjStore) CompleteMultipart(_ context.Context, key, _ string, _ []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{Key: key}, nil
}
func (m *memTestObjStore) AbortMultipart(context.Context, string, string) error { return nil }

type multiPoolTestRouter struct {
	primaryID string
	stores    map[string]objectstore.Store
}

func (r *multiPoolTestRouter) For(string) (objectstore.Store, error) {
	if s, ok := r.stores[r.primaryID]; ok {
		return s, nil
	}
	return nil, objectstore.ErrUnavailable
}
func (r *multiPoolTestRouter) LocalTokensFor(string) objectstore.LocalTokenHandler { return nil }
func (r *multiPoolTestRouter) StoreByID(id string) (objectstore.Store, bool) {
	s, ok := r.stores[id]
	return s, ok
}
func (r *multiPoolTestRouter) PrimaryStoreIDFor(string) string                    { return r.primaryID }
func (r *multiPoolTestRouter) LocalTokensByID(string) objectstore.LocalTokenHandler { return nil }

func TestBlobPlacementsInventoryScanOrphanCleanupAndMobilityLease(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("test")
	for _, sc := range store.Schemas() {
		if err := ds.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	poolA := newMemTestObjStore()
	poolB := newMemTestObjStore()
	router := &multiPoolTestRouter{
		primaryID: "pool-a",
		stores:    map[string]objectstore.Store{"pool-a": poolA, "pool-b": poolB},
	}
	signer, err := blobs.NewTokenSigner("signing-secret-0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(staticDSHandle{ds: ds}, router, signer, nil, 0)
	now := time.Now().UTC().UnixMilli()

	// 1. PutBytes writes object to pool-a and records placement in blob_placements.
	info, err := st.PutBytes(ctx, []byte("hello placement ledger"), "text/plain", "acct-1", now)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	placed, err := st.ListPlacedHashes(ctx, "pool-a")
	if err != nil {
		t.Fatalf("ListPlacedHashes: %v", err)
	}
	if _, ok := placed[info.SHA256]; !ok {
		t.Fatalf("expected sha256 %s placed on pool-a", info.SHA256)
	}

	// 2. Minted download grant embeds zero-RTT StoreID hint ("pool-a").
	grant, err := st.IssueDownloadGrant(ctx, api.StreamGrantInput{
		SHA256:    info.SHA256,
		Filename:  "hello.txt",
		MIMEType:  "text/plain",
		AccountID: "acct-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, storeIDHint, err := st.VerifyStreamTokenHinted(grant.Token, api.StreamActionDownload, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if storeIDHint != "pool-a" {
		t.Fatalf("expected token StoreID hint pool-a, got %q", storeIDHint)
	}

	// 3. Seed an orphan object, staging object, avatar, and backup on pool-a; verify ScanStoreInventory.
	orphanHash := blobs.DigestBytes([]byte("orphan-bytes"))
	orphanKey := blobs.ObjectKeyForHash(orphanHash)
	_, _ = poolA.PutObject(ctx, objectstore.PutInput{Key: orphanKey, Body: bytes.NewReader([]byte("orphan-bytes")), Size: 12})
	_, _ = poolA.PutObject(ctx, objectstore.PutInput{Key: "staging/stale-1", Body: bytes.NewReader([]byte("12345")), Size: 5})
	_, _ = poolA.PutObject(ctx, objectstore.PutInput{Key: "avatars/u1/a.png", Body: bytes.NewReader([]byte("img")), Size: 3})
	_, _ = poolA.PutObject(ctx, objectstore.PutInput{Key: "backups/snap1.tar", Body: bytes.NewReader([]byte("backup")), Size: 6})

	comp, err := st.ScanStoreInventory(ctx, "pool-a", poolA, now)
	if err != nil {
		t.Fatalf("ScanStoreInventory: %v", err)
	}
	if comp.CASCount != 1 || comp.OrphanCount != 1 || comp.StagingCount != 1 || comp.AvatarCount != 1 {
		t.Fatalf("unexpected inventory composition: %+v", comp)
	}
	snapComp, scannedAt, found, err := st.GetStoreInventorySnapshot(ctx, "pool-a")
	if err != nil || !found || scannedAt != now || snapComp.OrphanCount != 1 {
		t.Fatalf("GetStoreInventorySnapshot mismatch: found=%v scannedAt=%d comp=%+v err=%v", found, scannedAt, snapComp, err)
	}

	// 4. Mobility lease protects pool-a from orphan cleanup AND GC deletion!
	if err := st.AcquireMobilityLease(ctx, "job-1", "pool-a", 6*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CleanupStoreOrphans(ctx, "pool-a", poolA, time.Millisecond, now+10_000); err == nil {
		t.Fatalf("expected CleanupStoreOrphans blocked while mobility lease active")
	}
	past := now - int64((48 * time.Hour).Milliseconds())
	info2, err := st.PutBytes(ctx, []byte("unreferenced-leased"), "text/plain", "acct-1", past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RunGCSweep(ctx, map[string]struct{}{info.SHA256: {}}, time.Hour, now); err != nil {
		t.Fatal(err)
	}
	gcRes, err := st.RunGCSweep(ctx, map[string]struct{}{info.SHA256: {}}, time.Hour, now+int64((2*time.Hour).Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	if gcRes.Deleted != 0 {
		t.Fatalf("expected GC to skip leased store, got deleted=%d", gcRes.Deleted)
	}

	// Release lease -> CleanupStoreOrphans reclaims orphan + stale staging (never touching backups/ or avatars/).
	if err := st.ReleaseMobilityLease(ctx, "job-1"); err != nil {
		t.Fatal(err)
	}
	cleanRes, err := st.CleanupStoreOrphans(ctx, "pool-a", poolA, time.Millisecond, now+int64((3*time.Hour).Milliseconds()))
	if err != nil {
		t.Fatalf("CleanupStoreOrphans: %v", err)
	}
	if cleanRes.DeletedObjects != 2 {
		t.Fatalf("expected 2 cleaned objects (1 orphan + 1 staging), got %+v", cleanRes)
	}
	if _, err := poolA.HeadObject(ctx, "backups/snap1.tar"); err != nil {
		t.Fatalf("backups object should never be deleted by orphan cleanup: %v", err)
	}
	// Now GC deletes info2 cleanly after lease release!
	gcRes2, err := st.RunGCSweep(ctx, map[string]struct{}{info.SHA256: {}}, time.Hour, now+int64((4*time.Hour).Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	if gcRes2.Deleted != 1 {
		t.Fatalf("expected GC to delete info2 after lease release, got %+v", gcRes2)
	}
	if _, ok, _ := st.GetBlob(ctx, info2.SHA256); ok {
		t.Fatalf("expected info2 deleted from storage_blobs")
	}
}
