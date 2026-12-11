package mobility_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/mobility"
)

type staticHandle struct{ ds datastore.Store }

func (h staticHandle) OwnerID() string                 { return mobility.OwnerID }
func (h staticHandle) StoreID() string                 { return h.ds.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

type memBlob struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func newMemBlob() *memBlob { return &memBlob{objs: map[string][]byte{}} }
func (m *memBlob) DriverName() string { return "mem" }
func (m *memBlob) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	m.mu.Lock()
	m.objs[in.Key] = b
	m.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))}, nil
}
func (m *memBlob) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	m.mu.Lock()
	b, ok := m.objs[in.Key]
	m.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Info: objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))}}, nil
}
func (m *memBlob) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	m.mu.Lock()
	b, ok := m.objs[key]
	m.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(b))}, nil
}
func (m *memBlob) DeleteObject(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.objs, key)
	m.mu.Unlock()
	return nil
}
func (m *memBlob) ListPrefix(context.Context, string, int, string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (m *memBlob) PresignPut(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memBlob) PresignGet(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memBlob) InitMultipart(context.Context, string, string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{}, nil
}
func (m *memBlob) PresignUploadPart(context.Context, string, string, int32, time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memBlob) CompleteMultipart(context.Context, string, string, []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (m *memBlob) AbortMultipart(context.Context, string, string) error { return nil }

type fakeInventory struct {
	mu     sync.Mutex
	blobs  []mobility.BlobInfo
	placed map[string]map[string]struct{}
	leases map[string]string
}

func newFakeInventory() *fakeInventory {
	return &fakeInventory{placed: map[string]map[string]struct{}{}, leases: map[string]string{}}
}
func (f *fakeInventory) ScanStoreInventory(context.Context, string, objectstore.Store, int64) (storage.BlobCompositionStats, error) {
	return storage.BlobCompositionStats{}, nil
}
func (f *fakeInventory) GetStoreInventorySnapshot(context.Context, string) (storage.BlobCompositionStats, int64, bool, error) {
	return storage.BlobCompositionStats{}, 0, false, nil
}
func (f *fakeInventory) CleanupStoreOrphans(context.Context, string, objectstore.Store, time.Duration, int64) (mobility.OrphanCleanupResult, error) {
	return mobility.OrphanCleanupResult{}, nil
}
func (f *fakeInventory) ListKnownBlobs(_ context.Context, after string, limit int) ([]mobility.BlobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sorted := append([]mobility.BlobInfo(nil), f.blobs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].SHA256 < sorted[j].SHA256 })
	var out []mobility.BlobInfo
	for _, b := range sorted {
		if after == "" || b.SHA256 > after {
			out = append(out, b)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (f *fakeInventory) ListPlacedHashes(_ context.Context, storeID string) (map[string]struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]struct{}{}
	for h := range f.placed[storeID] {
		out[h] = struct{}{}
	}
	return out, nil
}
func (f *fakeInventory) RecordPlacement(_ context.Context, sha256, storeID string, _ int64, _ int64) error {
	f.mu.Lock()
	if f.placed[storeID] == nil {
		f.placed[storeID] = map[string]struct{}{}
	}
	f.placed[storeID][sha256] = struct{}{}
	f.mu.Unlock()
	return nil
}
func (f *fakeInventory) DeletePlacement(_ context.Context, sha256, storeID string) error {
	f.mu.Lock()
	delete(f.placed[storeID], sha256)
	f.mu.Unlock()
	return nil
}
func (f *fakeInventory) AcquireMobilityLease(_ context.Context, leaseID, storeID string, _ time.Duration, _ int64) error {
	f.mu.Lock()
	f.leases[leaseID] = storeID
	f.mu.Unlock()
	return nil
}
func (f *fakeInventory) ReleaseMobilityLease(_ context.Context, leaseID string) error {
	f.mu.Lock()
	delete(f.leases, leaseID)
	f.mu.Unlock()
	return nil
}

type fakeCoordManager struct {
	mu      sync.Mutex
	doc     storage.TopologyDocument
	descs   []storage.DomainDescriptor
	opened  map[string]storage.OpenedStore
	applied int
}

func (m *fakeCoordManager) Snapshot(context.Context) (storage.TopologySnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return storage.TopologySnapshot{Version: 2, Roles: m.doc.Roles, BlobGroups: m.doc.BlobGroups}, nil
}
func (m *fakeCoordManager) Drivers() []storage.DriverMeta { return nil }
func (m *fakeCoordManager) ProbeStore(context.Context, string, storage.StoreSpec) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok"}
}
func (m *fakeCoordManager) UpsertStore(context.Context, string, storage.StoreSpec) (storage.RedactedStoreSpec, error) {
	return storage.RedactedStoreSpec{}, nil
}
func (m *fakeCoordManager) DeleteStore(context.Context, string) error { return nil }
func (m *fakeCoordManager) PreviewBindings(context.Context, storage.RoleBindings, map[string]storage.DomainBinding) (storage.BindingPreviewResult, error) {
	return storage.BindingPreviewResult{Allowed: true}, nil
}
func (m *fakeCoordManager) ApplyBindings(_ context.Context, roles storage.RoleBindings, bindings map[string]storage.DomainBinding) (storage.BindingApplyResult, error) {
	m.mu.Lock()
	m.doc.Roles = roles
	m.doc.Bindings = bindings
	m.applied++
	m.mu.Unlock()
	return storage.BindingApplyResult{Applied: true, HotSwapped: true}, nil
}
func (m *fakeCoordManager) UpsertBlobGroup(_ context.Context, gid string, spec storage.BlobGroupSpec) (storage.TopologySnapshot, error) {
	m.mu.Lock()
	if m.doc.BlobGroups == nil {
		m.doc.BlobGroups = map[string]storage.BlobGroupSpec{}
	}
	m.doc.BlobGroups[gid] = spec
	m.mu.Unlock()
	return m.Snapshot(context.Background())
}
func (m *fakeCoordManager) DeleteBlobGroup(_ context.Context, gid string) (storage.TopologySnapshot, error) {
	m.mu.Lock()
	delete(m.doc.BlobGroups, gid)
	m.mu.Unlock()
	return m.Snapshot(context.Background())
}
func (m *fakeCoordManager) InspectStoreTelemetry(context.Context, string) (storage.StoreTelemetry, error) {
	return storage.StoreTelemetry{}, nil
}
func (m *fakeCoordManager) OpenStoreTransient(_ context.Context, id string) (storage.OpenedStore, func(), error) {
	m.mu.Lock()
	st := m.opened[id]
	m.mu.Unlock()
	return st, func() {}, nil
}
func (m *fakeCoordManager) SetStoreLifecycle(string, storage.LifecycleState) {}
func (m *fakeCoordManager) CurrentRuntimeSettings(context.Context) storage.RuntimeSettings {
	return storage.DefaultRuntimeSettings()
}
func (m *fakeCoordManager) TopologyDocumentCopy() storage.TopologyDocument {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.doc.Clone()
}
func (m *fakeCoordManager) Descriptors() []storage.DomainDescriptor { return m.descs }
func (m *fakeCoordManager) ReloadFromTopologyStore(context.Context) error { return nil }

func TestMobilityBlobCloneBitrotHealAndDatastorePIIRedactionAndRollback(t *testing.T) {
	ctx := context.Background()
	jobsDS := memstore.New("jobs-db")
	for _, sc := range mobility.Schemas() {
		if err := jobsDS.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}

	srcDS := memstore.New("data-a")
	dstDS := memstore.New("data-b")
	_ = srcDS.Collection("accounts").Insert(ctx, map[string]any{
		"_id": "u1", "email": "alice@corp.io", "passwordHash": "argon2id$secret", "name": "Alice", "updatedAt": int64(100),
	})
	_ = srcDS.Collection("sessions").Insert(ctx, map[string]any{
		"_id": "s1", "tokenHash": "tok-secret",
	})

	blobA := newMemBlob()
	blobB := newMemBlob()
	payload := []byte("immutable-cas-payload")
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	key := "blobs/" + hash[:2] + "/" + hash[2:4] + "/" + hash
	_, _ = blobA.PutObject(ctx, objectstore.PutInput{Key: key, Body: bytes.NewReader(payload), Size: int64(len(payload))})

	inv := newFakeInventory()
	inv.blobs = append(inv.blobs, mobility.BlobInfo{SHA256: hash, ObjectKey: key, SizeBytes: int64(len(payload)), MIMEType: "text/plain", CreatedAt: 100})
	_ = inv.RecordPlacement(ctx, hash, "blob-a", int64(len(payload)), 100)

	coord := &fakeCoordManager{
		doc: storage.TopologyDocument{
			Version: 2,
			Stores: map[string]storage.StoreSpec{
				"data-a": {Kind: storage.KindDatastore, Driver: "mem"},
				"data-b": {Kind: storage.KindDatastore, Driver: "mem"},
				"blob-a": {Kind: storage.KindBlob, Driver: "mem"},
				"blob-b": {Kind: storage.KindBlob, Driver: "mem"},
			},
			BlobGroups: map[string]storage.BlobGroupSpec{
				"grp-dr": {Mode: "active_standby", PrimaryStoreID: "blob-a", ReplicaStoreIDs: []string{"blob-b"}},
			},
			Roles: storage.RoleBindings{Config: "data-a", Data: "data-a", Audit: "data-a", Blob: "blob-a"},
		},
		descs: []storage.DomainDescriptor{
			{
				OwnerID: "domains.accounts", DefaultRole: storage.RoleData,
				Needs: []storage.StoreKind{storage.KindDatastore}, Collections: []string{"accounts", "sessions"},
				TxPartners: []string{"domains.profiles"},
			},
			{
				OwnerID: "domains.profiles", DefaultRole: storage.RoleData,
				Needs: []storage.StoreKind{storage.KindDatastore}, Collections: []string{"profiles"},
				TxPartners: []string{"domains.accounts"},
			},
		},
		opened: map[string]storage.OpenedStore{
			"data-a": {ID: "data-a", Kind: storage.KindDatastore, Driver: "mem", Datastore: srcDS},
			"data-b": {ID: "data-b", Kind: storage.KindDatastore, Driver: "mem", Datastore: dstDS},
			"blob-a": {ID: "blob-a", Kind: storage.KindBlob, Driver: "mem", Blob: blobA},
			"blob-b": {ID: "blob-b", Kind: storage.KindBlob, Driver: "mem", Blob: blobB},
		},
	}

	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:    staticHandle{ds: jobsDS},
		Manager:   coord,
		Inventory: inv,
	})

	// 1. Blob Delta Clone copies & verifies SHA-256 + updates placement ledger.
	cloneJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobDeltaClone,
		SourceStoreID: "blob-a",
		TargetStoreID: "blob-b",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob blob_delta_clone: %v", err)
	}
	if err := eng.ExecuteJob(ctx, cloneJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob blob_delta_clone: %v", err)
	}
	doneClone, _, _ := eng.GetJob(ctx, cloneJob.JobID)
	if doneClone.Status != mobility.StatusCompleted || doneClone.Progress.VerifiedItems != 1 {
		t.Fatalf("expected completed blob clone with 1 verified item, got %+v", doneClone)
	}

	// 2. Corrupt blob-a bytes and run Bit-Rot Scrub -> must auto-heal from healthy replica blob-b!
	_, _ = blobA.PutObject(ctx, objectstore.PutInput{Key: key, Body: bytes.NewReader([]byte("CORRUPTED-BITROT")), Size: 16})
	scrubJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobBitrotScrub,
		SourceStoreID: "blob-a",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob bitrot_scrub: %v", err)
	}
	if err := eng.ExecuteJob(ctx, scrubJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob bitrot_scrub: %v", err)
	}
	doneScrub, _, _ := eng.GetJob(ctx, scrubJob.JobID)
	if doneScrub.Progress.HealedItems != 1 {
		t.Fatalf("expected bit-rot scrub to self-heal 1 corrupt blob from replica, got %+v", doneScrub.Progress)
	}
	healedOut, _ := blobA.GetObject(ctx, objectstore.GetInput{Key: key})
	healedRaw, _ := io.ReadAll(healedOut.Body)
	if string(healedRaw) != string(payload) {
		t.Fatalf("expected healed payload %q, got %q", string(payload), string(healedRaw))
	}

	// 3. Datastore Domain-Slice Preview blocks splitting TxPartners unless explicitly acknowledged.
	prevBlocked, err := eng.Preview(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "data-a",
		TargetStoreID: "data-b",
		Options:       mobility.JobOptions{Owners: []string{"domains.accounts"}},
	})
	if err != nil || prevBlocked.Allowed || len(prevBlocked.TxPartnerWarnings) == 0 {
		t.Fatalf("expected TxPartners block warning, got %+v err=%v", prevBlocked, err)
	}

	// 4. Datastore Snapshot Clone with PII Redaction skips sessions and redacts email/passwordHash!
	dsClone, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "data-a",
		TargetStoreID: "data-b",
		Options:       mobility.JobOptions{RedactPII: true},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob datastore_snapshot_clone: %v", err)
	}
	if err := eng.ExecuteJob(ctx, dsClone.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob datastore_snapshot_clone: %v", err)
	}
	sessCount, _ := dstDS.Collection("sessions").Count(ctx, datastore.All())
	if sessCount != 0 {
		t.Fatalf("expected PII redaction to skip sessions collection, got count=%d", sessCount)
	}
	var clonedAcct map[string]any
	found, _ := dstDS.Collection("accounts").FindOne(ctx, datastore.Eq("_id", "u1"), &clonedAcct)
	if !found || clonedAcct["passwordHash"] != "[REDACTED]" || !strings.HasSuffix(clonedAcct["email"].(string), "@example.invalid") {
		t.Fatalf("expected redacted passwordHash and email, got %+v", clonedAcct)
	}

	// 5. Datastore Online Migration -> Cutover -> Rollback!
	dstDS2 := memstore.New("data-c")
	coord.doc.Stores["data-c"] = storage.StoreSpec{Kind: storage.KindDatastore, Driver: "mem"}
	coord.opened["data-c"] = storage.OpenedStore{ID: "data-c", Kind: storage.KindDatastore, Driver: "mem", Datastore: dstDS2}
	migJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreOnlineMigrate,
		SourceStoreID: "data-a",
		TargetStoreID: "data-c",
		Options:       mobility.JobOptions{AutoCutover: false},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob online_migrate: %v", err)
	}
	if err := eng.ExecuteJob(ctx, migJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob online_migrate: %v", err)
	}
	awaiting, _, _ := eng.GetJob(ctx, migJob.JobID)
	if awaiting.Status != mobility.StatusVerifying {
		t.Fatalf("expected awaiting_cutover in verifying status, got %q", awaiting.Status)
	}
	if _, err := eng.CutoverJob(ctx, migJob.JobID); err != nil {
		t.Fatalf("CutoverJob: %v", err)
	}
	if coord.doc.Roles.Data != "data-c" {
		t.Fatalf("expected Roles.Data switched to data-c, got %q", coord.doc.Roles.Data)
	}
	if _, err := eng.RollbackJob(ctx, migJob.JobID); err != nil {
		t.Fatalf("RollbackJob: %v", err)
	}
	if coord.doc.Roles.Data != "data-a" {
		t.Fatalf("expected RollbackJob to restore Roles.Data=data-a, got %q", coord.doc.Roles.Data)
	}
}
