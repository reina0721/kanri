package restore

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

type backupManifestFile struct {
	BackupID          string                            `json:"backupId"`
	CreatedAt         time.Time                         `json:"createdAt"`
	CompletedAt       *time.Time                        `json:"completedAt,omitempty"`
	TargetBlobStoreID string                            `json:"targetBlobStoreId"`
	IncludeBlobs      bool                              `json:"includeBlobs"`
	Encrypted         bool                              `json:"encrypted,omitempty"`
	EncryptionKeyRef  string                            `json:"encryptionKeyRef,omitempty"`
	Artifacts         []maintenance.BackupStoreArtifact `json:"artifacts"`
	TotalBytes        int64                             `json:"totalBytes"`
}

type restoredArtifactAudit struct {
	StoreID    string `json:"storeId"`
	Format     string `json:"format"`
	SourceKey  string `json:"sourceKey"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"sizeBytes"`
	TargetPath string `json:"targetPath"`
	DocCount   int64  `json:"docCount,omitempty"`
}

type offlineRestoreAudit struct {
	Action            string                  `json:"action"`
	Status            string                  `json:"status"`
	BackupID          string                  `json:"backupId"`
	ManifestPath      string                  `json:"manifestPath"`
	ManifestSHA256    string                  `json:"manifestSha256"`
	VerifiedArtifacts int                     `json:"verifiedArtifacts"`
	RestoredArtifacts []restoredArtifactAudit `json:"restoredArtifacts"`
	Error             string                  `json:"error,omitempty"`
	CompletedAt       string                  `json:"completedAt"`
}

// Run executes the offline backup verification and restore CLI subcommand.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(stderr)

	backupID := fs.String("backup-id", "", "Expected backup ID from manifest")
	manifestPath := fs.String("manifest", "", "Path to backup manifest.json")
	backupDir := fs.String("backup-dir", "", "Root directory containing backup artifacts (defaults to manifest directory)")
	targetDir := fs.String("target-dir", "", "Target directory where restored snapshots/manifests are written")
	targetMapRaw := fs.String("target-map", "", "Comma-separated storeId=filePath overrides for restored database files")
	confirmOffline := fs.Bool("confirm-offline", false, "Required acknowledgement that all Kanri server/worker processes are stopped")

	if err := fs.Parse(args); err != nil {
		return err
	}

	auditOut := offlineRestoreAudit{
		Action:            "offline_restore",
		Status:            "failed",
		BackupID:          strings.TrimSpace(*backupID),
		RestoredArtifacts: []restoredArtifactAudit{},
	}
	emitAudit := func(err error) error {
		auditOut.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		if err != nil {
			auditOut.Status = "failed"
			auditOut.Error = err.Error()
		} else {
			auditOut.Status = "completed"
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		// Best-effort audit summary serialization to stdout; primary restore error takes precedence.
		_ = enc.Encode(auditOut)
		if err != nil {
			fmt.Fprintf(stderr, "offline restore failed: %v\n", err)
		}
		return err
	}

	if !*confirmOffline {
		return emitAudit(errors.New("--confirm-offline is required; stop all running Kanri instances before restoring snapshots"))
	}
	if ctx.Err() != nil {
		return emitAudit(ctx.Err())
	}

	mPath := strings.TrimSpace(*manifestPath)
	bDir := strings.TrimSpace(*backupDir)
	if mPath == "" && bDir != "" && auditOut.BackupID != "" {
		mPath = filepath.Join(bDir, "backups", auditOut.BackupID, "manifest.json")
	}
	if mPath == "" {
		return emitAudit(errors.New("--manifest (or --backup-dir with --backup-id) is required"))
	}
	auditOut.ManifestPath = mPath

	manifestBytes, err := os.ReadFile(mPath)
	if err != nil {
		return emitAudit(fmt.Errorf("read manifest %q: %w", mPath, err))
	}
	mSum := sha256.Sum256(manifestBytes)
	auditOut.ManifestSHA256 = hex.EncodeToString(mSum[:])

	var manifest backupManifestFile
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return emitAudit(fmt.Errorf("parse manifest %q: %w", mPath, err))
	}
	if auditOut.BackupID != "" && manifest.BackupID != "" && auditOut.BackupID != manifest.BackupID {
		return emitAudit(fmt.Errorf("backup-id mismatch: flag=%q manifest=%q", auditOut.BackupID, manifest.BackupID))
	}
	if auditOut.BackupID == "" {
		auditOut.BackupID = manifest.BackupID
	}
	if len(manifest.Artifacts) == 0 {
		return emitAudit(errors.New("manifest contains zero backup artifacts"))
	}

	manifestDir := filepath.Dir(mPath)
	targetMap, err := parseTargetMap(*targetMapRaw)
	if err != nil {
		return emitAudit(err)
	}

	// Phase 1: Locate and verify SHA-256 digests of 100% of artifacts BEFORE modifying any target path.
	type verifiedItem struct {
		artifact maintenance.BackupStoreArtifact
		srcPath  string
		size     int64
	}
	verified := make([]verifiedItem, 0, len(manifest.Artifacts))
	for _, art := range manifest.Artifacts {
		if ctx.Err() != nil {
			return emitAudit(ctx.Err())
		}
		srcPath, locErr := locateBackupArtifact(bDir, manifestDir, art.Key)
		if locErr != nil {
			return emitAudit(fmt.Errorf("locate artifact %q: %w", art.Key, locErr))
		}
		gotSHA, sz, hashErr := sha256File(srcPath)
		if hashErr != nil {
			return emitAudit(fmt.Errorf("hash artifact %q: %w", art.Key, hashErr))
		}
		if !strings.EqualFold(gotSHA, strings.TrimSpace(art.SHA256)) {
			return emitAudit(fmt.Errorf("sha256 mismatch on %q: expected %s got %s", art.Key, art.SHA256, gotSHA))
		}
		verified = append(verified, verifiedItem{artifact: art, srcPath: srcPath, size: sz})
		auditOut.VerifiedArtifacts++
	}

	// Phase 2: Restore verified artifacts cleanly into target paths.
	outDir := strings.TrimSpace(*targetDir)
	if outDir == "" && len(targetMap) == 0 {
		return emitAudit(errors.New("--target-dir or --target-map is required to write restored artifacts"))
	}
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return emitAudit(fmt.Errorf("create target-dir %q: %w", outDir, err))
		}
	}

	for _, item := range verified {
		if ctx.Err() != nil {
			return emitAudit(ctx.Err())
		}
		art := item.artifact
		dstPath := targetMap[art.StoreID]
		if dstPath == "" {
			if outDir == "" {
				continue
			}
			dstPath = filepath.Join(outDir, filepath.Base(art.Key))
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return emitAudit(fmt.Errorf("prepare target dir for %s: %w", art.StoreID, err))
		}

		var restoredDocs int64
		switch art.Format {
		case "sqlite-snapshot":
			if err := atomicCopyFileWithBackup(item.srcPath, dstPath); err != nil {
				return emitAudit(fmt.Errorf("restore sqlite snapshot %s: %w", art.StoreID, err))
			}
		case "ndjson-gzip":
			docs, err := verifyAndCopyNDJSONGzip(item.srcPath, dstPath)
			if err != nil {
				return emitAudit(fmt.Errorf("restore ndjson-gzip %s: %w", art.StoreID, err))
			}
			restoredDocs = docs
			if art.DocCount > 0 && docs != art.DocCount {
				return emitAudit(fmt.Errorf("ndjson doc count mismatch on %s: expected %d got %d", art.StoreID, art.DocCount, docs))
			}
		default:
			if err := atomicCopyFileWithBackup(item.srcPath, dstPath); err != nil {
				return emitAudit(fmt.Errorf("restore artifact %s: %w", art.StoreID, err))
			}
		}

		auditOut.RestoredArtifacts = append(auditOut.RestoredArtifacts, restoredArtifactAudit{
			StoreID:    art.StoreID,
			Format:     art.Format,
			SourceKey:  art.Key,
			SHA256:     art.SHA256,
			SizeBytes:  item.size,
			TargetPath: dstPath,
			DocCount:   restoredDocs,
		})
	}

	return emitAudit(nil)
}

func parseTargetMap(raw string) (map[string]string, error) {
	out := map[string]string{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out, nil
	}
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("invalid --target-map entry %q (expected storeId=path)", part)
		}
		out[k] = v
	}
	return out, nil
}

func locateBackupArtifact(backupDir, manifestDir, key string) (string, error) {
	cleanRel := filepath.FromSlash(strings.TrimPrefix(strings.TrimSpace(key), "/"))
	candidates := []string{}
	if backupDir != "" {
		candidates = append(candidates,
			filepath.Join(backupDir, cleanRel),
			filepath.Join(backupDir, filepath.Base(cleanRel)),
		)
	}
	candidates = append(candidates,
		filepath.Join(manifestDir, filepath.Base(cleanRel)),
		filepath.Join(manifestDir, cleanRel),
		filepath.Join(filepath.Dir(filepath.Dir(manifestDir)), cleanRel),
	)
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, nil
		}
	}
	return "", os.ErrNotExist
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() {
		// Best-effort close of read-only artifact file after digest calculation completes.
		_ = f.Close()
	}()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func atomicCopyFileWithBackup(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of read-only source file after copy finishes.
		_ = src.Close()
	}()

	tmpPath := dstPath + ".restore-tmp"
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		// Best-effort close and cleanup of partial temp file before returning copy error.
		_ = tmp.Close()
		// Best-effort removal of incomplete temp file on copy failure.
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		// Best-effort close and cleanup of unsynced temp file before returning sync error.
		_ = tmp.Close()
		// Best-effort removal of unsynced temp file on sync failure.
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		// Best-effort cleanup of temp file after close failure.
		_ = os.Remove(tmpPath)
		return err
	}

	if _, err := os.Stat(dstPath); err == nil {
		bakPath := dstPath + ".pre-restore.bak"
		// Best-effort removal of previous backup file before rotating current target aside.
		_ = os.Remove(bakPath)
		if err := os.Rename(dstPath, bakPath); err != nil {
			// Best-effort cleanup of staged temp file when backup rotation fails.
			_ = os.Remove(tmpPath)
			return err
		}
	}
	// Best-effort removal of stale SQLite WAL sidecar before promoting restored snapshot.
	_ = os.Remove(dstPath + "-wal")
	// Best-effort removal of stale SQLite SHM sidecar before promoting restored snapshot.
	_ = os.Remove(dstPath + "-shm")
	if err := os.Rename(tmpPath, dstPath); err != nil {
		// Best-effort cleanup of staged temp file when final atomic rename fails.
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func verifyAndCopyNDJSONGzip(srcPath, dstPath string) (int64, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer func() {
		// Best-effort close of read-only NDJSON gzip source after validation completes.
		_ = f.Close()
	}()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("invalid gzip stream: %w", err)
	}
	defer func() {
		// Best-effort close of read-only gzip stream after validation completes.
		_ = gz.Close()
	}()

	scanner := bufio.NewScanner(gz)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var docs int64
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !json.Valid([]byte(line)) {
			return 0, fmt.Errorf("corrupt NDJSON line %d", docs+1)
		}
		docs++
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	if err := atomicCopyFileWithBackup(srcPath, dstPath); err != nil {
		return 0, err
	}
	return docs, nil
}
