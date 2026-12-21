package backup_test

import (
	"context"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/backup"
)

func TestMultiTargetEncryptedBackupFanOutAndVerify(t *testing.T) {
	ctx := context.Background()
	metaDS := memstore.New("meta")
	_ = metaDS.Collection("notes").Insert(ctx, map[string]any{"_id": "n1", "title": "hello"})

	blob1 := &memObj{objs: map[string][]byte{}}
	blob2 := &memObj{objs: map[string][]byte{}}

	doc := storage.TopologyDocument{
		Version: storage.TopologyVersion,
		Stores: map[string]storage.StoreSpec{
			"meta":  {Kind: storage.KindDatastore, Driver: "mem"},
			"blob1": {Kind: storage.KindBlob, Driver: "mem"},
			"blob2": {Kind: storage.KindBlob, Driver: "mem"},
		},
		BlobGroups: map[string]storage.BlobGroupSpec{
			"backup_pool": {
				Mode:            "active_standby",
				PrimaryStoreID:  "blob1",
				ReplicaStoreIDs: []string{"blob2"},
			},
		},
		Roles: storage.RoleBindings{
			Config: "meta",
			Data:   "meta",
			Audit:  "meta",
			Blob:   "blob1",
		},
	}
	topo := &stubTopo{
		doc: doc,
		descs: []storage.DomainDescriptor{
			{OwnerID: "notes", Needs: []storage.StoreKind{storage.KindDatastore}, Collections: []string{"notes"}},
		},
		opened: map[string]storage.OpenedStore{
			"meta":  {ID: "meta", Kind: storage.KindDatastore, Datastore: metaDS},
			"blob1": {ID: "blob1", Kind: storage.KindBlob, Blob: blob1},
			"blob2": {ID: "blob2", Kind: storage.KindBlob, Blob: blob2},
		},
	}

	keyEntry, err := secrets.ParseKeyEntry("k1:test-backup-master-secret", "k1")
	if err != nil {
		t.Fatal(err)
	}
	envCipher := secrets.NewKeyringCipher(&keyEntry, nil, "test-keyring", nil)

	svc := backup.NewService(backup.ServiceDeps{
		Handle:   staticHandle{ds: metaDS},
		Topology: topo,
		Cipher:   envCipher,
	})

	rec, err := svc.CreateBackupWithOptions(
		ctx,
		maintenance.CreateBackupOptions{
			TargetBlobStoreID: "backup_pool",
			IncludeBlobs:      false,
			RetentionCount:    5,
			ActorAccountID:    "admin",
		},
		nil,
		"k1",
		true,
		false,
	)
	if err != nil {
		t.Fatalf("CreateBackupWithOptions failed: %v", err)
	}
	if rec.Status != "completed" {
		t.Fatalf("expected completed status, got %q (%s)", rec.Status, rec.ErrorMessage)
	}
	if len(rec.Artifacts) == 0 {
		t.Fatal("expected at least one backup artifact")
	}
	if !strings.HasSuffix(rec.Artifacts[0].Key, ".enc") {
		t.Fatalf("expected encrypted artifact key, got %q", rec.Artifacts[0].Key)
	}

	// Verify both primary and fan-out replica pools received the encrypted artifact and manifest.
	for name, pool := range map[string]*memObj{"blob1": blob1, "blob2": blob2} {
		if _, ok := pool.objs[rec.ManifestKey]; !ok {
			t.Fatalf("%s missing manifest %q", name, rec.ManifestKey)
		}
		for _, art := range rec.Artifacts {
			if _, ok := pool.objs[art.Key]; !ok {
				t.Fatalf("%s missing artifact %q", name, art.Key)
			}
		}
	}
}
