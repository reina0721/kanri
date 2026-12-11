package backup_test

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/backup"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/repairrunner"
)

type staticHandle struct{ ds datastore.Store }

func (h staticHandle) OwnerID() string                 { return repairrunner.OwnerID }
func (h staticHandle) StoreID() string                 { return h.ds.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

type memObj struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (m *memObj) DriverName() string { return "mem" }
func (m *memObj) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, _ := io.ReadAll(in.Body)
	m.mu.Lock()
	m.objs[in.Key] = b
	m.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))}, nil
}
func (m *memObj) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	m.mu.Lock()
	b, ok := m.objs[in.Key]
	m.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}, nil
}
func (m *memObj) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	m.mu.Lock()
	b, ok := m.objs[key]
	m.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(b))}, nil
}
func (m *memObj) DeleteObject(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.objs, key)
	m.mu.Unlock()
	return nil
}
func (m *memObj) ListPrefix(context.Context, string, int, string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (m *memObj) PresignPut(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObj) PresignGet(context.Context, objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObj) InitMultipart(context.Context, string, string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{}, nil
}
func (m *memObj) PresignUploadPart(context.Context, string, string, int32, time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObj) CompleteMultipart(context.Context, string, string, []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (m *memObj) AbortMultipart(context.Context, string, string) error { return nil }

type stubTopo struct {
	doc    storage.TopologyDocument
	descs  []storage.DomainDescriptor
	opened map[string]storage.OpenedStore
}

func (t *stubTopo) Snapshot(context.Context) (storage.TopologySnapshot, error) {
	return storage.TopologySnapshot{}, nil
}
func (t *stubTopo) Drivers() []storage.DriverMeta { return nil }
func (t *stubTopo) ProbeStore(context.Context, string, storage.StoreSpec) storage.ProbeResult {
	return storage.ProbeResult{OK: true}
}
func (t *stubTopo) UpsertStore(context.Context, string, storage.StoreSpec) (storage.RedactedStoreSpec, error) {
	return storage.RedactedStoreSpec{}, nil
}
func (t *stubTopo) DeleteStore(context.Context, string) error { return nil }
func (t *stubTopo) PreviewBindings(context.Context, storage.RoleBindings, map[string]storage.DomainBinding) (storage.BindingPreviewResult, error) {
	return storage.BindingPreviewResult{}, nil
}
func (t *stubTopo) ApplyBindings(context.Context, storage.RoleBindings, map[string]storage.DomainBinding) (storage.BindingApplyResult, error) {
	return storage.BindingApplyResult{}, nil
}
func (t *stubTopo) InspectStoreTelemetry(context.Context, string) (storage.StoreTelemetry, error) {
	return storage.StoreTelemetry{}, nil
}
func (t *stubTopo) OpenStoreTransient(_ context.Context, id string) (storage.OpenedStore, func(), error) {
	return t.opened[id], func() {}, nil
}
func (t *stubTopo) SetStoreLifecycle(string, storage.LifecycleState) {}
func (t *stubTopo) CurrentRuntimeSettings(context.Context) storage.RuntimeSettings {
	return storage.DefaultRuntimeSettings()
}
func (t *stubTopo) TopologyDocumentCopy() storage.TopologyDocument { return t.doc.Clone() }
func (t *stubTopo) Descriptors() []storage.DomainDescriptor        { return t.descs }
func (t *stubTopo) ReloadFromTopologyStore(context.Context) error  { return nil }

func TestCoordinatedBackupAndVerifyRestore(t *testing.T) {
	ctx := context.Background()
	cfgDS := memstore.New("cfg")
	dataDS := memstore.New("data")
	for _, sc := range repairrunner.Schemas() {
		if err := cfgDS.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	_ = dataDS.Collection("kb_spaces").Insert(ctx, map[string]any{"_id": "s1", "name": "Engineering"})
	_ = dataDS.Collection("storage_blobs").Insert(ctx, map[string]any{"_id": "b1", "sha256": "abc", "objectKey": "blobs/ab/c", "sizeBytes": int64(10), "status": "ready"})
	blob := &memObj{objs: map[string][]byte{}}

	topo := &stubTopo{
		doc: storage.TopologyDocument{
			Version: 2,
			Stores: map[string]storage.StoreSpec{
				"cfg":   {Kind: storage.KindDatastore, Driver: "mem"},
				"data":  {Kind: storage.KindDatastore, Driver: "mem"},
				"blobs": {Kind: storage.KindBlob, Driver: "mem"},
			},
			Roles: storage.RoleBindings{Config: "cfg", Data: "data", Audit: "data", Blob: "blobs"},
		},
		descs: []storage.DomainDescriptor{
			{OwnerID: "domains.spaces", DefaultRole: storage.RoleData, Needs: []storage.StoreKind{storage.KindDatastore}, Collections: []string{"kb_spaces"}},
		},
		opened: map[string]storage.OpenedStore{
			"cfg":   {ID: "cfg", Kind: storage.KindDatastore, Driver: "mem", Datastore: cfgDS},
			"data":  {ID: "data", Kind: storage.KindDatastore, Driver: "mem", Datastore: dataDS},
			"blobs": {ID: "blobs", Kind: storage.KindBlob, Driver: "mem", Blob: blob},
		},
	}

	svc := backup.NewService(backup.ServiceDeps{
		Handle:   staticHandle{ds: cfgDS},
		Topology: topo,
	})

	rec, err := svc.CreateBackup(ctx, maintenance.CreateBackupOptions{
		TargetBlobStoreID: "blobs",
		IncludeBlobs:      true,
		RetentionCount:    2,
		ActorAccountID:    "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	if rec.Status != "completed" || len(rec.Artifacts) != 3 || rec.ManifestSHA256 == "" {
		t.Fatalf("unexpected backup record: %+v", rec)
	}

	ver, err := svc.VerifyRestore(ctx, rec.BackupID)
	if err != nil || !ver.Valid || ver.VerifiedArtifacts != 4 {
		t.Fatalf("expected valid verify with 4 artifacts (manifest + 3), got %+v err=%v", ver, err)
	}

	// Corrupt one artifact and verify that VerifyRestore detects tampering!
	blob.mu.Lock()
	blob.objs[rec.Artifacts[0].Key] = []byte("corrupted")
	blob.mu.Unlock()
	verBad, err := svc.VerifyRestore(ctx, rec.BackupID)
	if err != nil || verBad.Valid || len(verBad.CorruptedArtifacts) != 1 {
		t.Fatalf("expected VerifyRestore to catch corrupted artifact, got %+v err=%v", verBad, err)
	}
}
