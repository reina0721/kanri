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
func (m *memBlob) ListPrefix(_ context.Context, prefix string, limit int, token string) (objectstore.ListOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for k := range m.objs {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var objs []objectstore.ObjectInfo
	for _, k := range keys {
		if token != "" && k <= token {
			continue
		}
		objs = append(objs, objectstore.ObjectInfo{Key: k, Size: int64(len(m.objs[k]))})
		if limit > 0 && len(objs) >= limit {
			return objectstore.ListOutput{Objects: objs, NextContinuationToken: k, Truncated: true}, nil
		}
	}
	return objectstore.ListOutput{Objects: objs}, nil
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

type fakeCaptureSession struct {
	mu          sync.Mutex
	events      []storage.DatastoreChangeEvent
	fenced      int
	closed      bool
	onFenceHook func()
}

func (s *fakeCaptureSession) Push(ev storage.DatastoreChangeEvent) {
	s.mu.Lock()
	s.events = append(s.events, ev)
	s.mu.Unlock()
}

func (s *fakeCaptureSession) Drain() []storage.DatastoreChangeEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.events
	s.events = nil
	return out
}

func (s *fakeCaptureSession) AcquireWriteFence(_ context.Context, _ time.Duration) (func(), error) {
	s.mu.Lock()
	s.fenced++
	hook := s.onFenceHook
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return func() {}, nil
}

func (s *fakeCaptureSession) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

type capturingFakeCoord struct {
	*fakeCoordManager
	session *fakeCaptureSession
}

func (c *capturingFakeCoord) BeginDatastoreCapture(_ string) (storage.DatastoreCaptureSession, error) {
	if c.session == nil {
		c.session = &fakeCaptureSession{}
	}
	return c.session, nil
}

func TestMobilityFB0006SeededUniqueIndexResumeCtxCancelScrubAndReplicaSync(t *testing.T) {
	ctx := context.Background()
	jobsDS := memstore.New("jobs-db")
	for _, sc := range mobility.Schemas() {
		if err := jobsDS.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Seeded unique-indexed collection (rbac-api-lists style) MUST migrate cleanly with ZERO duplicate-key crash!
	srcDS := memstore.New("data-sqlite")
	dstDS := memstore.New("gates-data-pg")
	seedCalls := 0
	rbacDesc := storage.DomainDescriptor{
		OwnerID:     "domains.rbac",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"rbac-api-lists", "items"},
	}.WithSchemas([]datastore.SchemaSpec{
		{
			Collection: "rbac-api-lists",
			Indexes:    []datastore.IndexSpec{{Name: "apiPath_1", Keys: []datastore.IndexKey{{Field: "apiPath"}}, Unique: true}},
		},
		{Collection: "items"},
	}, func(ctx context.Context, ds datastore.Store) error {
		seedCalls++
		// Simulates a startup seeder inserting a fresh random _id for the same unique apiPath!
		return ds.Collection("rbac-api-lists").Insert(ctx, map[string]any{
			"_id": "fresh-random-seed-id", "apiPath": "/api/v1/spaces", "method": "GET",
		})
	})
	if err := rbacDesc.Prepare(ctx, srcDS); err != nil {
		t.Fatal(err)
	}
	// Replace source doc with a different _id (as happens in real deployments).
	_, _ = srcDS.Collection("rbac-api-lists").DeleteMany(ctx, datastore.All())
	if err := srcDS.Collection("rbac-api-lists").Insert(ctx, map[string]any{
		"_id": "orig-sqlite-id-1", "apiPath": "/api/v1/spaces", "method": "GET",
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		_ = srcDS.Collection("items").Insert(ctx, map[string]any{
			"_id": "item-" + string(rune('a'+i)), "title": "doc", "nested": []any{map[string]any{"email": "secret@corp.io"}},
		})
	}
	// Also put a job record in srcDS to verify storage_mobility_jobs is excluded even when RoleData == RoleJobs!
	_ = srcDS.Collection(mobility.JobsCollection).Insert(ctx, map[string]any{"_id": "self-job", "jobId": "self-job"})

	capSess := &fakeCaptureSession{}
	baseCoord := &fakeCoordManager{
		doc: storage.TopologyDocument{
			Version: 2,
			Stores: map[string]storage.StoreSpec{
				"data-sqlite":   {Kind: storage.KindDatastore, Driver: "mem"},
				"gates-data-pg": {Kind: storage.KindDatastore, Driver: "mem"},
				"blob-primary":  {Kind: storage.KindBlob, Driver: "mem"},
				"blob-rep1":     {Kind: storage.KindBlob, Driver: "mem"},
				"blob-rep2":     {Kind: storage.KindBlob, Driver: "mem"},
				"cache-a":       {Kind: storage.KindCache, Driver: "memory"},
				"cache-b":       {Kind: storage.KindCache, Driver: "memory"},
			},
			BlobGroups: map[string]storage.BlobGroupSpec{
				"grp-multi": {Mode: "active_standby", PrimaryStoreID: "blob-primary", ReplicaStoreIDs: []string{"blob-rep1", "blob-rep2"}},
			},
			Roles: storage.RoleBindings{
				Config: "data-sqlite", Data: "data-sqlite", Audit: "data-sqlite", Jobs: "data-sqlite",
				Blob: "blob-primary", Cache: "cache-a", PubSub: "cache-a",
			},
		},
		descs: []storage.DomainDescriptor{
			rbacDesc,
			mobility.Descriptor(), // shares data-sqlite via RoleJobs fallback -> must be excluded from copied collections!
		},
		opened: map[string]storage.OpenedStore{
			"data-sqlite":   {ID: "data-sqlite", Kind: storage.KindDatastore, Driver: "mem", Datastore: srcDS},
			"gates-data-pg": {ID: "gates-data-pg", Kind: storage.KindDatastore, Driver: "mem", Datastore: dstDS},
		},
	}
	coord := &capturingFakeCoord{fakeCoordManager: baseCoord, session: capSess}

	// Setup 4 blobs + avatars/ + previews/ for scrub & multi-replica sync tests.
	blobPrimary := newMemBlob()
	blobRep1 := newMemBlob()
	blobRep2 := newMemBlob()
	baseCoord.opened["blob-primary"] = storage.OpenedStore{ID: "blob-primary", Kind: storage.KindBlob, Driver: "mem", Blob: blobPrimary}
	baseCoord.opened["blob-rep1"] = storage.OpenedStore{ID: "blob-rep1", Kind: storage.KindBlob, Driver: "mem", Blob: blobRep1}
	baseCoord.opened["blob-rep2"] = storage.OpenedStore{ID: "blob-rep2", Kind: storage.KindBlob, Driver: "mem", Blob: blobRep2}

	inv := newFakeInventory()
	for i := range 4 {
		data := []byte("blob-content-" + string(rune('1'+i)))
		sum := sha256.Sum256(data)
		h := hex.EncodeToString(sum[:])
		k := "blobs/" + h[:2] + "/" + h[2:4] + "/" + h
		_, _ = blobPrimary.PutObject(ctx, objectstore.PutInput{Key: k, Body: bytes.NewReader(data), Size: int64(len(data))})
		inv.blobs = append(inv.blobs, mobility.BlobInfo{SHA256: h, ObjectKey: k, SizeBytes: int64(len(data)), MIMEType: "application/octet-stream", CreatedAt: 100})
		_ = inv.RecordPlacement(ctx, h, "blob-primary", int64(len(data)), 100)
	}
	_, _ = blobPrimary.PutObject(ctx, objectstore.PutInput{Key: "avatars/u1.png", Body: bytes.NewReader([]byte("avatar-bytes")), Size: 12})
	_, _ = blobPrimary.PutObject(ctx, objectstore.PutInput{Key: "previews/d1.webp", Body: bytes.NewReader([]byte("preview-bytes")), Size: 13})

	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:    staticHandle{ds: jobsDS},
		Manager:   coord,
		Inventory: inv,
	})

	// Test A: Online migrate seeded unique-indexed collection + live delete propagation + ProcessedBytes > 0!
	seedCallsBefore := seedCalls
	migJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreOnlineMigrate,
		SourceStoreID: "data-sqlite",
		TargetStoreID: "gates-data-pg",
		Options:       mobility.JobOptions{AutoCutover: false},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob online_migrate: %v", err)
	}
	if err := eng.ExecuteJob(ctx, migJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob online_migrate must not fail on seeded unique index: %v", err)
	}
	if seedCalls != seedCallsBefore {
		t.Fatalf("seeder MUST NOT run on target during migration, seedCalls increased from %d to %d", seedCallsBefore, seedCalls)
	}
	afterMig, _, _ := eng.GetJob(ctx, migJob.JobID)
	if afterMig.Progress.ProcessedBytes <= 0 || afterMig.Progress.ProcessedItems != 6 {
		t.Fatalf("expected ProcessedItems=6 and ProcessedBytes>0, got items=%d bytes=%d", afterMig.Progress.ProcessedItems, afterMig.Progress.ProcessedBytes)
	}
	if !afterMig.Capabilities().CanCutover || afterMig.Capabilities().CanRollback {
		t.Fatalf("expected CanCutover=true, CanRollback=false while awaiting cutover, got %+v", afterMig.Capabilities())
	}
	// Simulate live delete of item-e on source before cutover -> cutover fence must delete item-e on target!
	_, _ = srcDS.Collection("items").DeleteOne(ctx, datastore.Eq("_id", "item-e"))
	capSess.Push(storage.DatastoreChangeEvent{Collection: "items", DocID: "item-e", Deleted: true})

	cutRec, err := eng.CutoverJob(ctx, migJob.JobID)
	if err != nil {
		t.Fatalf("CutoverJob: %v", err)
	}
	if capSess.fenced == 0 || !capSess.closed {
		t.Fatalf("expected cutover to acquire write fence and close capture session, fenced=%d closed=%v", capSess.fenced, capSess.closed)
	}
	var deletedCheck map[string]any
	stillThere, _ := dstDS.Collection("items").FindOne(ctx, datastore.Eq("_id", "item-e"), &deletedCheck)
	if stillThere {
		t.Fatal("deleted document resurrected on target after online migration cutover")
	}
	if !cutRec.Capabilities().CanRollback {
		t.Fatalf("expected CanRollback=true on completed online migrate, got %+v", cutRec.Capabilities())
	}
	// Restore Roles.Data back for subsequent tests.
	_, _ = eng.RollbackJob(ctx, migJob.JobID)

	// Test B: Resume from saved LastCursor does NOT double-count ProcessedItems (<= 100%).
	dstDSResume := memstore.New("data-resume")
	baseCoord.doc.Stores["data-resume"] = storage.StoreSpec{Kind: storage.KindDatastore, Driver: "mem"}
	baseCoord.opened["data-resume"] = storage.OpenedStore{ID: "data-resume", Kind: storage.KindDatastore, Driver: "mem", Datastore: dstDSResume}
	resumeJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "data-sqlite",
		TargetStoreID: "data-resume",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob snapshot_clone: %v", err)
	}
	// Pre-populate target with rbac-api-lists already completed and set cursor accordingly.
	_ = dstDSResume.Collection("rbac-api-lists").Insert(ctx, map[string]any{"_id": "orig-sqlite-id-1", "apiPath": "/api/v1/spaces", "method": "GET"})
	_, _ = jobsDS.Collection(mobility.JobsCollection).UpdateOne(ctx, datastore.Eq("jobId", resumeJob.JobID),
		datastore.NewUpdate().
			Set("progress.processedItems", int64(1)).
			Set("progress.lastCursor", `{"completedCols":["rbac-api-lists"]}`),
	)
	if err := eng.ExecuteJob(ctx, resumeJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob resumed clone: %v", err)
	}
	resumedDone, _, _ := eng.GetJob(ctx, resumeJob.JobID)
	// Source now has 1 rbac-api-lists + 4 items = 5 total docs; ProcessedItems must be 5 (never 6 or >100%!).
	if resumedDone.Progress.ProcessedItems != 5 {
		t.Fatalf("expected exact ProcessedItems=5 without double-counting, got %d (total=%d)", resumedDone.Progress.ProcessedItems, resumedDone.Progress.TotalItems)
	}

	// Test C: Worker context cancellation (ctx.Err()) MUST NOT mark job completed!
	cancelJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "data-sqlite",
		TargetStoreID: "data-resume",
		Options:       mobility.JobOptions{OverwriteTarget: true},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob cancel test: %v", err)
	}
	canceledCtx, cancelFn := context.WithCancel(ctx)
	cancelFn()
	if err := eng.ExecuteJob(canceledCtx, cancelJob.JobID, jobs.JobContext{}); err == nil {
		t.Fatal("expected ExecuteJob to return context.Canceled on worker shutdown")
	}
	afterCancel, _, _ := eng.GetJob(ctx, cancelJob.JobID)
	if afterCancel.Status == mobility.StatusCompleted || afterCancel.Status == mobility.StatusFailed {
		t.Fatalf("worker ctx cancel MUST NOT mark job completed or failed, got %q", afterCancel.Status)
	}

	// Test D: blob_bitrot_scrub computes TotalItems (4 CAS + 1 avatar + 1 preview = 6) and sets canRollback=false!
	scrubJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobBitrotScrub,
		SourceStoreID: "blob-primary",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob bitrot_scrub: %v", err)
	}
	if err := eng.ExecuteJob(ctx, scrubJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob bitrot_scrub: %v", err)
	}
	doneScrub, _, _ := eng.GetJob(ctx, scrubJob.JobID)
	if doneScrub.Progress.TotalItems != 6 || doneScrub.Progress.ProcessedItems != 6 {
		t.Fatalf("expected bitrot_scrub TotalItems=6 ProcessedItems=6, got %+v", doneScrub.Progress)
	}
	if doneScrub.Capabilities().CanRollback {
		t.Fatalf("expected canRollback=false on bitrot_scrub, got %+v", doneScrub.Capabilities())
	}

	// Test E: blob_replica_sync syncs ALL replicas (replica-1 AND replica-2) including avatars/ & previews/!
	repJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobReplicaSync,
		SourceStoreID: "blob-primary",
		Options:       mobility.JobOptions{GroupID: "grp-multi"},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob blob_replica_sync: %v", err)
	}
	if err := eng.ExecuteJob(ctx, repJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob blob_replica_sync: %v", err)
	}
	if len(blobRep1.objs) != 6 || len(blobRep2.objs) != 6 {
		t.Fatalf("expected BOTH replicas to have all 6 objects (4 CAS + avatar + preview), got rep1=%d rep2=%d", len(blobRep1.objs), len(blobRep2.objs))
	}

	// Test F: cache_switch preserves draining_grace_active and sets TotalItems=1, ProcessedItems=1.
	cacheJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindCacheSwitch,
		SourceStoreID: "cache-a",
		TargetStoreID: "cache-b",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob cache_switch: %v", err)
	}
	if err := eng.ExecuteJob(ctx, cacheJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob cache_switch: %v", err)
	}
	doneCache, _, _ := eng.GetJob(ctx, cacheJob.JobID)
	if doneCache.Progress.TotalItems != 1 || doneCache.Progress.ProcessedItems != 1 || doneCache.Progress.CurrentPhase != "draining_grace_active" {
		t.Fatalf("unexpected cache_switch progress: %+v", doneCache.Progress)
	}

	// Test G: blob_online_migrate honors AutoCutover=false, preserves original RollbackRoles, and deletes source on DeleteSourceAfter=true.
	blobMigTarget := newMemBlob()
	baseCoord.doc.Stores["blob-mig-dst"] = storage.StoreSpec{Kind: storage.KindBlob, Driver: "mem"}
	baseCoord.opened["blob-mig-dst"] = storage.OpenedStore{ID: "blob-mig-dst", Kind: storage.KindBlob, Driver: "mem", Blob: blobMigTarget}
	blobMigJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobOnlineMigrate,
		SourceStoreID: "blob-primary",
		TargetStoreID: "blob-mig-dst",
		Options:       mobility.JobOptions{AutoCutover: false, DeleteSourceAfter: true},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob blob_online_migrate: %v", err)
	}
	if err := eng.ExecuteJob(ctx, blobMigJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob blob_online_migrate: %v", err)
	}
	awaitBlob, _, _ := eng.GetJob(ctx, blobMigJob.JobID)
	if awaitBlob.Status != mobility.StatusVerifying || awaitBlob.Progress.CurrentPhase != "awaiting_cutover" {
		t.Fatalf("expected blob_online_migrate to pause in verifying/awaiting_cutover, got status=%q phase=%q", awaitBlob.Status, awaitBlob.Progress.CurrentPhase)
	}
	if awaitBlob.RollbackRoles == nil || awaitBlob.RollbackRoles.Blob != "blob-primary" {
		t.Fatalf("expected preserved RollbackRoles.Blob=blob-primary, got %+v", awaitBlob.RollbackRoles)
	}
	if _, err := eng.CutoverJob(ctx, blobMigJob.JobID); err != nil {
		t.Fatalf("CutoverJob blob_online_migrate: %v", err)
	}
	if baseCoord.doc.Roles.Blob != "blob-mig-dst" {
		t.Fatalf("expected Roles.Blob switched to blob-mig-dst, got %q", baseCoord.doc.Roles.Blob)
	}
	if len(blobMigTarget.objs) != 6 || len(blobPrimary.objs) != 0 {
		t.Fatalf("expected target to hold all 6 objects and source cleaned up (DeleteSourceAfter=true), dst=%d src=%d", len(blobMigTarget.objs), len(blobPrimary.objs))
	}

	// Test H: unhealable bitrot corruption marks job StatusFailed instead of silent completed.
	blobCorrupt := newMemBlob()
	baseCoord.doc.Stores["blob-corrupt"] = storage.StoreSpec{Kind: storage.KindBlob, Driver: "mem"}
	baseCoord.opened["blob-corrupt"] = storage.OpenedStore{ID: "blob-corrupt", Kind: storage.KindBlob, Driver: "mem", Blob: blobCorrupt}
	_, _ = blobCorrupt.PutObject(ctx, objectstore.PutInput{Key: inv.blobs[0].ObjectKey, Body: bytes.NewReader([]byte("BITROT-UNHEALABLE")), Size: 17})
	badScrubJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobBitrotScrub,
		SourceStoreID: "blob-corrupt",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob bad bitrot_scrub: %v", err)
	}
	if err := eng.ExecuteJob(ctx, badScrubJob.JobID, jobs.JobContext{}); err == nil {
		t.Fatal("expected unhealable bitrot scrub to return error")
	}
	badScrubDone, _, _ := eng.GetJob(ctx, badScrubJob.JobID)
	if badScrubDone.Status != mobility.StatusFailed || len(badScrubDone.Progress.CorruptKeys) == 0 {
		t.Fatalf("expected failed status and recorded corruptKeys, got %+v", badScrubDone)
	}
}

type staleSnapshotInventory struct {
	*fakeInventory
	snap storage.BlobCompositionStats
}

func (s *staleSnapshotInventory) GetStoreInventorySnapshot(context.Context, string) (storage.BlobCompositionStats, int64, bool, error) {
	return s.snap, 1000, true, nil
}

func TestPhase2_DirtyTargetOverwriteAndUniqueKeyCollision(t *testing.T) {
	ctx := context.Background()
	meta := memstore.New("meta")
	src := memstore.New("src")
	dst := memstore.New("dst")
	defer func() {
		_ = meta.Close(ctx)
		_ = src.Close(ctx)
		_ = dst.Close(ctx)
	}()

	_ = datastore.EnsureSchemas(ctx, meta, mobility.Schemas())

	// Configure unique index on apiPath to simulate rbac-api-lists secondary unique key collisions.
	rbacSpec := datastore.SchemaSpec{
		Collection: "rbac-api-lists",
		Indexes: []datastore.IndexSpec{
			{Name: "apiPath_1", Keys: []datastore.IndexKey{{Field: "apiPath"}}, Unique: true},
		},
	}
	if err := datastore.EnsureSchemas(ctx, src, []datastore.SchemaSpec{rbacSpec}); err != nil {
		t.Fatalf("ensure src schema: %v", err)
	}
	if err := datastore.EnsureSchemas(ctx, dst, []datastore.SchemaSpec{rbacSpec}); err != nil {
		t.Fatalf("ensure dst schema: %v", err)
	}

	// Source rows.
	if err := src.Collection("rbac-api-lists").Insert(ctx, map[string]any{"_id": "src-1", "apiPath": "/api/v1/users"}); err != nil {
		t.Fatal(err)
	}
	if err := src.Collection("rbac-api-lists").Insert(ctx, map[string]any{"_id": "src-2", "apiPath": "/api/v1/boards"}); err != nil {
		t.Fatal(err)
	}

	// Dirty target row: DIFFERENT _id, SAME apiPath unique key!
	if err := dst.Collection("rbac-api-lists").Insert(ctx, map[string]any{"_id": "dirty-99", "apiPath": "/api/v1/users"}); err != nil {
		t.Fatal(err)
	}

	rbacDesc := storage.DomainDescriptor{
		OwnerID:     "domains.rbac",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{"rbac-api-lists"},
	}.WithSchemas([]datastore.SchemaSpec{rbacSpec}, nil)

	coord := &fakeCoordManager{
		doc: storage.TopologyDocument{
			Version: storage.TopologyVersion,
			Stores: map[string]storage.StoreSpec{
				"src": {Kind: storage.KindDatastore, Driver: "mem"},
				"dst": {Kind: storage.KindDatastore, Driver: "mem"},
			},
			Roles: storage.RoleBindings{Data: "src", Config: "meta", Jobs: "meta", Audit: "meta"},
		},
		descs: []storage.DomainDescriptor{rbacDesc},
		opened: map[string]storage.OpenedStore{
			"src": {ID: "src", Kind: storage.KindDatastore, Driver: "mem", Datastore: src},
			"dst": {ID: "dst", Kind: storage.KindDatastore, Driver: "mem", Datastore: dst},
		},
	}
	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:  staticHandle{ds: meta},
		Manager: coord,
	})

	// 1. Preview detects dirty target.
	prev, err := eng.Preview(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "src",
		TargetStoreID: "dst",
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if !prev.TargetHasData || prev.TargetDocCount != 1 {
		t.Fatalf("expected TargetHasData=true TargetDocCount=1, got %+v", prev)
	}

	// 2. CreateJob without OverwriteTarget returns ErrTargetNotEmpty.
	if _, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "src",
		TargetStoreID: "dst",
	}, "admin-1"); err == nil || !strings.Contains(err.Error(), mobility.ErrTargetNotEmpty.Error()) {
		t.Fatalf("expected ErrTargetNotEmpty without OverwriteTarget, got %v", err)
	}

	// 3. CreateJob with OverwriteTarget=true truncates target, avoids unique-key collision, and matches canonical hashes.
	jobRec, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindDatastoreSnapshotClone,
		SourceStoreID: "src",
		TargetStoreID: "dst",
		Options:       mobility.JobOptions{OverwriteTarget: true},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob with OverwriteTarget=true: %v", err)
	}
	if err := eng.ExecuteJob(ctx, jobRec.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob with OverwriteTarget=true: %v", err)
	}
	done, _, _ := eng.GetJob(ctx, jobRec.JobID)
	if done.Status != mobility.StatusCompleted {
		t.Fatalf("expected completed status, got %+v", done)
	}
	if done.Progress.SourceHashes["rbac-api-lists"] == "" || done.Progress.SourceHashes["rbac-api-lists"] != done.Progress.TargetHashes["rbac-api-lists"] {
		t.Fatalf("expected 100%% matching canonical hashes, src=%q dst=%q", done.Progress.SourceHashes["rbac-api-lists"], done.Progress.TargetHashes["rbac-api-lists"])
	}
	dstCount, _ := dst.Collection("rbac-api-lists").Count(ctx, datastore.All())
	if dstCount != 2 {
		t.Fatalf("expected exactly 2 rows in target after overwrite, got %d", dstCount)
	}
}

func TestPhase2_BitrotScrubRecountsLiveTargetsOverStalePreview(t *testing.T) {
	ctx := context.Background()
	meta := memstore.New("meta")
	defer func() { _ = meta.Close(ctx) }()
	_ = datastore.EnsureSchemas(ctx, meta, mobility.Schemas())

	blob := newMemBlob()
	inv := &staleSnapshotInventory{
		fakeInventory: newFakeInventory(),
		snap: storage.BlobCompositionStats{
			CASCount:     50, // Deliberately stale snapshot count!
			AvatarCount:  0,
			PreviewCount: 0,
		},
	}

	// Add 3 CAS blobs + 1 avatar + 1 preview = 5 live objects total.
	for _, payload := range []string{"cas-a", "cas-b", "cas-c"} {
		sum := sha256.Sum256([]byte(payload))
		h := hex.EncodeToString(sum[:])
		key := "cas/" + h[:2] + "/" + h
		_, _ = blob.PutObject(ctx, objectstore.PutInput{Key: key, Body: bytes.NewReader([]byte(payload)), Size: int64(len(payload))})
		inv.blobs = append(inv.blobs, mobility.BlobInfo{SHA256: h, ObjectKey: key, SizeBytes: int64(len(payload))})
	}
	_, _ = blob.PutObject(ctx, objectstore.PutInput{Key: "avatars/u1.png", Body: bytes.NewReader([]byte("av1")), Size: 3})
	_, _ = blob.PutObject(ctx, objectstore.PutInput{Key: "previews/p1.jpg", Body: bytes.NewReader([]byte("pv12")), Size: 4})

	coord := &fakeCoordManager{
		doc: storage.TopologyDocument{
			Version: storage.TopologyVersion,
			Stores: map[string]storage.StoreSpec{
				"blob-primary": {Kind: storage.KindBlob, Driver: "mem"},
			},
			Roles: storage.RoleBindings{Blob: "blob-primary", Config: "meta", Jobs: "meta", Audit: "meta"},
		},
		opened: map[string]storage.OpenedStore{
			"blob-primary": {ID: "blob-primary", Kind: storage.KindBlob, Driver: "mem", Blob: blob},
		},
	}
	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:    staticHandle{ds: meta},
		Manager:   coord,
		Inventory: inv,
	})

	scrubJob, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:          mobility.KindBlobBitrotScrub,
		SourceStoreID: "blob-primary",
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if scrubJob.Progress.TotalItems != 50 {
		t.Fatalf("expected stale preview TotalItems=50 before execution, got %d", scrubJob.Progress.TotalItems)
	}
	if err := eng.ExecuteJob(ctx, scrubJob.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob: %v", err)
	}
	done, _, _ := eng.GetJob(ctx, scrubJob.JobID)
	if done.Progress.TotalItems != 5 || done.Progress.ProcessedItems != 5 || done.Progress.VerifiedItems != 5 {
		t.Fatalf("expected exact live recount TotalItems=5 ProcessedItems=5 VerifiedItems=5, got %+v", done.Progress)
	}
}

func TestPhase4_DatastoreStandbySyncReconcilesDeletes(t *testing.T) {
	ctx := context.Background()
	meta := memstore.New("meta")
	src := memstore.New("src")
	standby := memstore.New("standby")
	defer func() {
		_ = meta.Close(ctx)
		_ = src.Close(ctx)
		_ = standby.Close(ctx)
	}()
	_ = datastore.EnsureSchemas(ctx, meta, mobility.Schemas())

	col := "boards"
	_ = src.Collection(col).Insert(ctx, map[string]any{"_id": "b1", "name": "Alpha-v2"})
	_ = src.Collection(col).Insert(ctx, map[string]any{"_id": "b2", "name": "Beta"})
	// Standby has stale Alpha-v1 and deleted b3.
	_ = standby.Collection(col).Insert(ctx, map[string]any{"_id": "b1", "name": "Alpha-v1"})
	_ = standby.Collection(col).Insert(ctx, map[string]any{"_id": "b3", "name": "DeletedOnSource"})

	desc := storage.DomainDescriptor{
		OwnerID:     "domains.boards",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{col},
	}
	coord := &fakeCoordManager{
		doc: storage.TopologyDocument{
			Version: storage.TopologyVersion,
			Stores: map[string]storage.StoreSpec{
				"src":     {Kind: storage.KindDatastore, Driver: "mem"},
				"standby": {Kind: storage.KindDatastore, Driver: "mem"},
			},
			DatastoreGroups: map[string]storage.DatastoreGroupSpec{
				"dg-main": {
					PrimaryStoreID:          "src",
					StandbyStoreID:          "standby",
					StandbySyncIntervalMins: 15,
				},
			},
			Roles: storage.RoleBindings{Data: "src", Config: "meta", Jobs: "meta", Audit: "meta"},
		},
		descs: []storage.DomainDescriptor{desc},
		opened: map[string]storage.OpenedStore{
			"src":     {ID: "src", Kind: storage.KindDatastore, Driver: "mem", Datastore: src},
			"standby": {ID: "standby", Kind: storage.KindDatastore, Driver: "mem", Datastore: standby},
		},
	}
	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:  staticHandle{ds: meta},
		Manager: coord,
	})

	jobRec, err := eng.CreateJob(ctx, mobility.CreateJobInput{
		Kind:    mobility.KindDatastoreStandbySync,
		Options: mobility.JobOptions{GroupID: "dg-main"},
	}, "admin-1")
	if err != nil {
		t.Fatalf("CreateJob standby_sync: %v", err)
	}
	if err := eng.ExecuteJob(ctx, jobRec.JobID, jobs.JobContext{}); err != nil {
		t.Fatalf("ExecuteJob standby_sync: %v", err)
	}
	done, _, _ := eng.GetJob(ctx, jobRec.JobID)
	if done.Status != mobility.StatusCompleted {
		t.Fatalf("expected completed, got %+v", done)
	}
	if done.Progress.SourceHashes[col] == "" || done.Progress.SourceHashes[col] != done.Progress.TargetHashes[col] {
		t.Fatalf("expected matching hashes after standby sync, src=%q dst=%q", done.Progress.SourceHashes[col], done.Progress.TargetHashes[col])
	}
	var b3 map[string]any
	if found, _ := standby.Collection(col).FindOne(ctx, datastore.Eq("_id", "b3"), &b3); found {
		t.Fatalf("expected deleted doc b3 to be reconciled away from standby, found %+v", b3)
	}
	var b1 map[string]any
	if found, _ := standby.Collection(col).FindOne(ctx, datastore.Eq("_id", "b1"), &b1); !found || b1["name"] != "Alpha-v2" {
		t.Fatalf("expected b1 updated to Alpha-v2 on standby, found=%v doc=%+v", found, b1)
	}
}
