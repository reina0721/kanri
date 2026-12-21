package restore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

func TestOfflineRestoreRequiresConfirmVerifiesSHA256AndRestores(t *testing.T) {
	tmp := t.TempDir()
	backupID := "bk-2026-test"
	bkDir := filepath.Join(tmp, "backups", backupID)
	if err := os.MkdirAll(bkDir, 0o755); err != nil {
		t.Fatal(err)
	}

	snapContent := []byte("SQLite format 3\x00verified-snapshot-payload")
	snapSum := sha256.Sum256(snapContent)
	snapHex := hex.EncodeToString(snapSum[:])
	snapPath := filepath.Join(bkDir, "data-sqlite.sqlite")
	if err := os.WriteFile(snapPath, snapContent, 0o600); err != nil {
		t.Fatal(err)
	}

	manifest := backupManifestFile{
		BackupID:          backupID,
		CreatedAt:         time.Now().UTC(),
		TargetBlobStoreID: "local-blobs",
		Artifacts: []maintenance.BackupStoreArtifact{
			{
				Roles:     []string{"data"},
				StoreID:   "data-sqlite",
				Driver:    "sqlite",
				Format:    "sqlite-snapshot",
				Key:       "backups/" + backupID + "/data-sqlite.sqlite",
				SizeBytes: int64(len(snapContent)),
				SHA256:    snapHex,
			},
		},
		TotalBytes: int64(len(snapContent)),
	}
	mRaw, _ := json.MarshalIndent(manifest, "", "  ")
	manifestPath := filepath.Join(bkDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	targetDir := filepath.Join(tmp, "restored")

	// 1. Without --confirm-offline must refuse cleanly.
	var out1, err1 bytes.Buffer
	if err := Run(context.Background(), []string{
		"--backup-id", backupID,
		"--manifest", manifestPath,
		"--target-dir", targetDir,
	}, &out1, &err1); err == nil {
		t.Fatal("expected offline restore to refuse without --confirm-offline")
	}

	// 2. With --confirm-offline restores verified snapshot and emits structured audit JSON.
	var out2, err2 bytes.Buffer
	if err := Run(context.Background(), []string{
		"--backup-id", backupID,
		"--manifest", manifestPath,
		"--target-dir", targetDir,
		"--confirm-offline",
	}, &out2, &err2); err != nil {
		t.Fatalf("Run failed: %v stderr=%s", err, err2.String())
	}
	var audit offlineRestoreAudit
	if err := json.Unmarshal(out2.Bytes(), &audit); err != nil {
		t.Fatalf("parse audit JSON: %v raw=%s", err, out2.String())
	}
	if audit.Status != "completed" || audit.VerifiedArtifacts != 1 || len(audit.RestoredArtifacts) != 1 {
		t.Fatalf("unexpected audit output: %+v", audit)
	}
	gotBytes, err := os.ReadFile(filepath.Join(targetDir, "data-sqlite.sqlite"))
	if err != nil || !bytes.Equal(gotBytes, snapContent) {
		t.Fatalf("restored snapshot content mismatch: err=%v", err)
	}

	// 3. Tampered artifact must fail SHA-256 verification before touching target!
	if err := os.WriteFile(snapPath, []byte("TAMPERED"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out3, err3 bytes.Buffer
	err = Run(context.Background(), []string{
		"--backup-id", backupID,
		"--manifest", manifestPath,
		"--target-dir", targetDir,
		"--confirm-offline",
	}, &out3, &err3)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error on tampered snapshot, got %v", err)
	}
	// Existing restored file must remain intact!
	stillGood, _ := os.ReadFile(filepath.Join(targetDir, "data-sqlite.sqlite"))
	if !bytes.Equal(stillGood, snapContent) {
		t.Fatal("tampered restore corrupted existing target file")
	}
}
