// Package backup coordinates consistent multi-store snapshots (config, data, audit, jobs,
// plus per-domain override datastores) and optional blob inventory manifests with SHA-256
// verification, optional envelope encryption, and per-store retention pruning.
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/repairrunner"
)

const backupEncMagic = "KBAK1"

type ServiceDeps struct {
	Handle           datastore.Handle
	Topology         storage.TopologyManager
	BlobRouter       objectstore.Router
	Clock            clock.Source
	Cipher           secrets.EnvelopeCipher
	EncryptionKeyRef string
}

type Service struct {
	handle           datastore.Handle
	topology         storage.TopologyManager
	coord            storage.MobilityCoordinator
	blobRouter       objectstore.Router
	clk              clock.Source
	cipher           secrets.EnvelopeCipher
	encryptionKeyRef string
}

var _ maintenance.BackupService = (*Service)(nil)

func NewService(deps ServiceDeps) *Service {
	s := &Service{
		handle:           deps.Handle,
		topology:         deps.Topology,
		blobRouter:       deps.BlobRouter,
		clk:              deps.Clock,
		cipher:           deps.Cipher,
		encryptionKeyRef: strings.TrimSpace(deps.EncryptionKeyRef),
	}
	if deps.Topology != nil {
		if c, ok := deps.Topology.(storage.MobilityCoordinator); ok {
			s.coord = c
		}
	}
	return s
}

func (s *Service) metaStore() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

func (s *Service) resolveTargetBlobStore(ctx context.Context, requestedID string) (string, objectstore.Store, func(), error) {
	requestedID = strings.TrimSpace(requestedID)
	if requestedID != "" && s.coord != nil {
		opened, rel, err := s.coord.OpenStoreTransient(ctx, requestedID)
		if err != nil {
			return "", nil, nil, err
		}
		if opened.Blob == nil {
			rel()
			return "", nil, nil, fmt.Errorf("backup target store %q is not an object store", requestedID)
		}
		return requestedID, opened.Blob, rel, nil
	}
	if s.blobRouter != nil {
		st, err := s.blobRouter.For("")
		if err != nil {
			return "", nil, nil, err
		}
		id := "default"
		if mpr, ok := s.blobRouter.(objectstore.MultiPoolRouter); ok {
			if pid := strings.TrimSpace(mpr.PrimaryStoreIDFor("")); pid != "" {
				id = pid
			}
		}
		return id, st, func() {}, nil
	}
	return "", nil, nil, objectstore.ErrUnavailable
}

func (s *Service) resolveEnvelopeCipher(encryptionKeyRef string) (secrets.EnvelopeCipher, string, error) {
	ref := strings.TrimSpace(encryptionKeyRef)
	if ref == "" {
		ref = s.encryptionKeyRef
	}
	if ref == "" {
		return nil, "", nil
	}
	if s.cipher != nil && s.cipher.Enabled() {
		return s.cipher, ref, nil
	}
	return nil, "", fmt.Errorf("backup encryptionKeyRef %q configured but system envelope keyring is not enabled", ref)
}

// encryptFileEnvelope streams plaintext from srcPath into a chunked AES-256-GCM envelope file
// whose 32-byte DEK is wrapped by cipher.WrapDEK, returning the encrypted temp file path.
func encryptFileEnvelope(srcPath string, envCipher secrets.EnvelopeCipher, aad string) (string, error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer func() {
		// Best-effort close of read-only plaintext source after encryption finishes or aborts.
		_ = in.Close()
	}()

	var dek [32]byte
	if _, err := io.ReadFull(rand.Reader, dek[:]); err != nil {
		return "", err
	}
	wrappedDEK, _, err := envCipher.WrapDEK(dek[:], []byte(aad))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(dek[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	out, err := os.CreateTemp("", "kanri-backup-enc-*")
	if err != nil {
		return "", err
	}
	outPath := out.Name()
	cleanup := true
	defer func() {
		// Best-effort close and cleanup of temporary encrypted output when returning early on error.
		_ = out.Close()
		if cleanup {
			// Best-effort removal of incomplete encrypted temp file on error.
			_ = os.Remove(outPath)
		}
	}()

	// Header: magic (5B) + uint16 wrappedDEKLen + wrappedDEK bytes
	if _, err := out.Write([]byte(backupEncMagic)); err != nil {
		return "", err
	}
	if len(wrappedDEK) > 0xFFFF {
		return "", errors.New("wrapped DEK exceeds header limit")
	}
	var hdrLen [2]byte
	binary.BigEndian.PutUint16(hdrLen[:], uint16(len(wrappedDEK)))
	if _, err := out.Write(hdrLen[:]); err != nil {
		return "", err
	}
	if _, err := out.Write([]byte(wrappedDEK)); err != nil {
		return "", err
	}

	const chunkSize = 64 * 1024
	buf := make([]byte, chunkSize)
	var chunkIdx uint64
	for {
		n, rErr := io.ReadFull(in, buf)
		if n > 0 {
			nonce, nErr := secrets.DeriveChunkNonce(dek[:], aad, chunkIdx)
			if nErr != nil {
				return "", nErr
			}
			ct := gcm.Seal(nil, nonce[:], buf[:n], []byte(aad))
			var clen [4]byte
			binary.BigEndian.PutUint32(clen[:], uint32(len(ct)))
			if _, wErr := out.Write(clen[:]); wErr != nil {
				return "", wErr
			}
			if _, wErr := out.Write(ct); wErr != nil {
				return "", wErr
			}
			chunkIdx++
		}
		if errors.Is(rErr, io.EOF) || errors.Is(rErr, io.ErrUnexpectedEOF) {
			break
		}
		if rErr != nil {
			return "", rErr
		}
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return outPath, nil
}

// DecryptEnvelopeStream decrypts a KBAK1 chunked envelope stream created by encryptFileEnvelope.
func DecryptEnvelopeStream(r io.Reader, w io.Writer, envCipher secrets.EnvelopeCipher, aad string) error {
	if envCipher == nil || !envCipher.Enabled() {
		return secrets.ErrCipherDisabled
	}
	var magic [5]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return err
	}
	if string(magic[:]) != backupEncMagic {
		return secrets.ErrInvalidEnvelope
	}
	var hdrLen [2]byte
	if _, err := io.ReadFull(r, hdrLen[:]); err != nil {
		return err
	}
	wrapped := make([]byte, binary.BigEndian.Uint16(hdrLen[:]))
	if _, err := io.ReadFull(r, wrapped); err != nil {
		return err
	}
	dek, err := envCipher.UnwrapDEK(string(wrapped), []byte(aad))
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	var chunkIdx uint64
	var clen [4]byte
	for {
		_, rErr := io.ReadFull(r, clen[:])
		if errors.Is(rErr, io.EOF) {
			return nil
		}
		if rErr != nil {
			return rErr
		}
		sz := binary.BigEndian.Uint32(clen[:])
		if sz > 16*1024*1024 {
			return secrets.ErrInvalidEnvelope
		}
		ct := make([]byte, sz)
		if _, err := io.ReadFull(r, ct); err != nil {
			return err
		}
		nonce, err := secrets.DeriveChunkNonce(dek, aad, chunkIdx)
		if err != nil {
			return err
		}
		plain, err := gcm.Open(nil, nonce[:], ct, []byte(aad))
		if err != nil {
			return secrets.ErrDecryptFailed
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		chunkIdx++
	}
}

// ExtendedBackupOptions extends maintenance.CreateBackupOptions with 3-2-1 multi-target
// fan-out, envelope encryption key reference, optional write fencing, and post-backup verification.
type ExtendedBackupOptions struct {
	maintenance.CreateBackupOptions
	TargetBlobStoreIDs    []string
	EncryptionKeyRef      string
	AutoVerifyAfterBackup bool
	UseWriteFenceOnBackup bool
}

func (s *Service) expandTargetBlobStoreIDs(doc storage.TopologyDocument, primary string, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if grp, ok := doc.ResolveBlobGroup(id); ok {
			for _, mid := range append([]string{grp.PrimaryStoreID}, append(append([]string(nil), grp.ReplicaStoreIDs...), grp.FallbackStoreIDs...)...) {
				mid = strings.TrimSpace(mid)
				if mid != "" && !seen[mid] {
					seen[mid] = true
					out = append(out, mid)
				}
			}
			return
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(primary)
	for _, id := range extra {
		add(id)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func (s *Service) CreateBackup(ctx context.Context, opts maintenance.CreateBackupOptions) (maintenance.BackupRecord, error) {
	return s.CreateBackupExtended(ctx, ExtendedBackupOptions{
		CreateBackupOptions: opts,
	})
}

func (s *Service) CreateBackupWithEncryption(ctx context.Context, opts maintenance.CreateBackupOptions, encryptionKeyRef string) (maintenance.BackupRecord, error) {
	return s.CreateBackupExtended(ctx, ExtendedBackupOptions{
		CreateBackupOptions: opts,
		EncryptionKeyRef:    encryptionKeyRef,
	})
}

// CreateBackupWithOptions exposes multi-target 3-2-1 backup fan-out, write fencing, and
// post-backup verification over contract types without requiring a cross-package option struct.
func (s *Service) CreateBackupWithOptions(ctx context.Context, opts maintenance.CreateBackupOptions, targetBlobStoreIDs []string, encryptionKeyRef string, autoVerifyAfterBackup, useWriteFenceOnBackup bool) (maintenance.BackupRecord, error) {
	return s.CreateBackupExtended(ctx, ExtendedBackupOptions{
		CreateBackupOptions:   opts,
		TargetBlobStoreIDs:    targetBlobStoreIDs,
		EncryptionKeyRef:      encryptionKeyRef,
		AutoVerifyAfterBackup: autoVerifyAfterBackup,
		UseWriteFenceOnBackup: useWriteFenceOnBackup,
	})
}

func (s *Service) CreateBackupExtended(ctx context.Context, opts ExtendedBackupOptions) (maintenance.BackupRecord, error) {
	metaDS, err := s.metaStore()
	if err != nil {
		return maintenance.BackupRecord{}, err
	}
	if s.coord == nil {
		return maintenance.BackupRecord{}, errors.New("backup requires storage mobility coordinator")
	}
	envCipher, activeKeyRef, err := s.resolveEnvelopeCipher(opts.EncryptionKeyRef)
	if err != nil {
		return maintenance.BackupRecord{}, err
	}

	doc := s.coord.TopologyDocumentCopy()
	descs := s.coord.Descriptors()
	expandedTargets := s.expandTargetBlobStoreIDs(doc, opts.TargetBlobStoreID, opts.TargetBlobStoreIDs)

	type resolvedTarget struct {
		id      string
		store   objectstore.Store
		release func()
	}
	targets := make([]resolvedTarget, 0, len(expandedTargets))
	defer func() {
		for _, t := range targets {
			if t.release != nil {
				t.release()
			}
		}
	}()
	for _, reqID := range expandedTargets {
		tid, st, rel, rErr := s.resolveTargetBlobStore(ctx, reqID)
		if rErr != nil {
			return maintenance.BackupRecord{}, rErr
		}
		targets = append(targets, resolvedTarget{id: tid, store: st, release: rel})
	}
	targetID := targets[0].id
	targetBlob := targets[0].store

	backupID, err := entropy.UUIDv7(nil)
	if err != nil {
		return maintenance.BackupRecord{}, err
	}
	now := clock.Now(s.clk).UTC()
	rec := maintenance.BackupRecord{
		BackupID:          backupID,
		Status:            "completed",
		TargetBlobStoreID: targetID,
		IncludeBlobs:      opts.IncludeBlobs,
		Artifacts:         []maintenance.BackupStoreArtifact{},
		ActorAccountID:    strings.TrimSpace(opts.ActorAccountID),
		CreatedAt:         now,
	}

	// Collect distinct active datastores covering global roles AND per-domain override bindings!
	rolesByStore := map[string][]string{}
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs} {
		sid := doc.ResolvePrimaryDatastoreStoreID(doc.Roles.Get(role))
		if sid != "" && !slices.Contains(rolesByStore[sid], string(role)) {
			rolesByStore[sid] = append(rolesByStore[sid], string(role))
		}
	}
	for owner, binding := range doc.Bindings {
		sid := doc.ResolvePrimaryDatastoreStoreID(strings.TrimSpace(binding.Datastore))
		if sid == "" {
			continue
		}
		tag := "binding:" + owner
		if !slices.Contains(rolesByStore[sid], tag) {
			rolesByStore[sid] = append(rolesByStore[sid], tag)
		}
	}
	colsByStore := map[string][]string{}
	for _, d := range descs {
		if !slices.Contains(d.Needs, storage.KindDatastore) {
			continue
		}
		sidRef, _, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, storage.KindDatastore)
		sid := doc.ResolvePrimaryDatastoreStoreID(sidRef)
		if sid == "" {
			continue
		}
		if _, known := rolesByStore[sid]; !known {
			rolesByStore[sid] = []string{"binding:" + d.OwnerID}
		}
		for _, c := range d.Collections {
			if c != "" && !slices.Contains(colsByStore[sid], c) {
				colsByStore[sid] = append(colsByStore[sid], c)
			}
		}
	}
	storeIDs := make([]string, 0, len(rolesByStore))
	for sid := range rolesByStore {
		sort.Strings(rolesByStore[sid])
		storeIDs = append(storeIDs, sid)
	}
	sort.Strings(storeIDs)

	// Optional write-fence coordination when DatastoreCaptureCoordinator is available.
	var fenceCleanups []func()
	if opts.UseWriteFenceOnBackup {
		if capCoord, ok := s.topology.(storage.DatastoreCaptureCoordinator); ok && capCoord != nil {
			fenceTimeout := 5 * time.Second
			if ms := s.coord.CurrentRuntimeSettings(ctx).Mobility.SourceDBRTTBackoffMs; ms > 0 {
				if d := time.Duration(ms) * 20 * time.Millisecond; d > fenceTimeout {
					fenceTimeout = d
				}
			}
			for _, sid := range storeIDs {
				sess, sErr := capCoord.BeginDatastoreCapture(sid)
				if sErr != nil || sess == nil {
					continue
				}
				relFence, fErr := sess.AcquireWriteFence(ctx, fenceTimeout)
				if fErr != nil {
					sess.Close()
					continue
				}
				s := sess
				r := relFence
				fenceCleanups = append(fenceCleanups, func() {
					r()
					s.Close()
				})
			}
		}
	}
	releaseFences := func() {
		for i := len(fenceCleanups) - 1; i >= 0; i-- {
			fenceCleanups[i]()
		}
		fenceCleanups = nil
	}
	defer releaseFences()

	prefix := "backups/" + backupID + "/"
	for _, sid := range storeIDs {
		opened, rel, openErr := s.coord.OpenStoreTransient(ctx, sid)
		if openErr != nil || opened.Datastore == nil {
			if rel != nil {
				rel()
			}
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("open datastore %q: %v", sid, openErr)
			break
		}
		cols := append([]string(nil), colsByStore[sid]...)
		sort.Strings(cols)
		art, snapErr := snapshotDatastore(ctx, opened.Datastore, sid, rolesByStore[sid], cols, targetBlob, prefix, envCipher)
		rel()
		if snapErr != nil {
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("snapshot datastore %q: %v", sid, snapErr)
			break
		}
		rec.Artifacts = append(rec.Artifacts, art)
		rec.TotalBytes += art.SizeBytes
	}

	// Optional blob CAS inventory manifest (paginated, errors surfaced cleanly).
	if rec.Status == "completed" && opts.IncludeBlobs {
		dataStoreID := doc.ResolvePrimaryDatastoreStoreID(doc.Roles.Get(storage.RoleData))
		if dataStoreID == "" {
			rec.Status = "failed"
			rec.ErrorMessage = "blob inventory manifest requires configured data datastore"
		} else {
			opened, rel, oErr := s.coord.OpenStoreTransient(ctx, dataStoreID)
			if oErr != nil || opened.Datastore == nil {
				if rel != nil {
					rel()
				}
				rec.Status = "failed"
				rec.ErrorMessage = fmt.Sprintf("open data store for blob manifest: %v", oErr)
			} else {
				art, bErr := writeBlobInventoryManifest(ctx, opened.Datastore, targetBlob, prefix, envCipher)
				rel()
				if bErr != nil {
					rec.Status = "failed"
					rec.ErrorMessage = fmt.Sprintf("write blob inventory manifest: %v", bErr)
				} else {
					rec.Artifacts = append(rec.Artifacts, art)
					rec.TotalBytes += art.SizeBytes
				}
			}
		}
	}

	// Release write fences as soon as snapshots complete, before manifest upload / fan-out.
	releaseFences()

	// Write canonical backup manifest JSON + SHA-256 digest.
	var manifestBytes []byte
	if rec.Status == "completed" {
		doneAt := clock.Now(s.clk).UTC()
		rec.CompletedAt = &doneAt
		targetIDs := make([]string, len(targets))
		for i, t := range targets {
			targetIDs[i] = t.id
		}
		manifestDoc := map[string]any{
			"backupId":           rec.BackupID,
			"createdAt":          rec.CreatedAt,
			"completedAt":        doneAt,
			"targetBlobStoreId":  rec.TargetBlobStoreID,
			"targetBlobStoreIds": targetIDs,
			"includeBlobs":       rec.IncludeBlobs,
			"artifacts":          rec.Artifacts,
			"totalBytes":         rec.TotalBytes,
		}
		if envCipher != nil && activeKeyRef != "" {
			manifestDoc["encrypted"] = true
			manifestDoc["encryptionKeyRef"] = activeKeyRef
		}
		manifestBytes, _ = json.MarshalIndent(manifestDoc, "", "  ")
		sum := sha256.Sum256(manifestBytes)
		rec.ManifestKey = prefix + "manifest.json"
		rec.ManifestSHA256 = hex.EncodeToString(sum[:])
		if _, putErr := targetBlob.PutObject(ctx, objectstore.PutInput{
			Key:         rec.ManifestKey,
			Body:        bytes.NewReader(manifestBytes),
			Size:        int64(len(manifestBytes)),
			ContentType: "application/json",
		}); putErr != nil {
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("upload backup manifest: %v", putErr)
		}
	}

	// 3-2-1 fan-out: replicate all uploaded artifacts and manifest to secondary target pools.
	if rec.Status == "completed" && len(targets) > 1 {
		for _, sec := range targets[1:] {
			for _, art := range rec.Artifacts {
				getOut, gErr := targetBlob.GetObject(ctx, objectstore.GetInput{Key: art.Key})
				if gErr != nil {
					rec.Status = "failed"
					rec.ErrorMessage = fmt.Sprintf("fan-out read artifact %q: %v", art.Key, gErr)
					break
				}
				ct := getOut.Info.ContentType
				if ct == "" {
					ct = "application/octet-stream"
				}
				_, putErr := sec.store.PutObject(ctx, objectstore.PutInput{
					Key:         art.Key,
					Body:        getOut.Body,
					Size:        getOut.ContentLength,
					ContentType: ct,
				})
				// Best-effort close of primary backup stream after fan-out copy completes.
				_ = getOut.Body.Close()
				if putErr != nil {
					rec.Status = "failed"
					rec.ErrorMessage = fmt.Sprintf("fan-out artifact %q to %q: %v", art.Key, sec.id, putErr)
					break
				}
			}
			if rec.Status != "completed" {
				break
			}
			if _, putErr := sec.store.PutObject(ctx, objectstore.PutInput{
				Key:         rec.ManifestKey,
				Body:        bytes.NewReader(manifestBytes),
				Size:        int64(len(manifestBytes)),
				ContentType: "application/json",
			}); putErr != nil {
				rec.Status = "failed"
				rec.ErrorMessage = fmt.Sprintf("fan-out manifest to %q: %v", sec.id, putErr)
				break
			}
		}
	}

	if err := metaDS.Collection(repairrunner.BackupsCollection).Insert(ctx, rec); err != nil {
		return rec, err
	}

	if rec.Status == "completed" && opts.AutoVerifyAfterBackup {
		vRes, vErr := s.VerifyRestore(ctx, rec.BackupID)
		if vErr != nil {
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("post-backup verify error: %v", vErr)
		} else if !vRes.Valid {
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("post-backup verify failed: missing=%d corrupted=%d", len(vRes.MissingArtifacts), len(vRes.CorruptedArtifacts))
		}
	}

	if rec.Status == "completed" && opts.RetentionCount > 0 {
		// Best-effort retention pruning after new backup is durable.
		_ = s.pruneOldBackups(ctx, metaDS, targetID, targetBlob, opts.RetentionCount)
	}
	if rec.Status == "failed" {
		return rec, errors.New(rec.ErrorMessage)
	}
	return rec, nil
}

func uploadFileArtifact(ctx context.Context, path, key, contentType string, targetBlob objectstore.Store, envCipher secrets.EnvelopeCipher) (finalKey string, size int64, digest string, encrypted bool, err error) {
	uploadPath := path
	finalKey = key
	if envCipher != nil && envCipher.Enabled() {
		finalKey = key + ".enc"
		encPath, encErr := encryptFileEnvelope(path, envCipher, finalKey)
		if encErr != nil {
			return "", 0, "", false, encErr
		}
		defer func() {
			// Best-effort removal of temporary encrypted backup artifact after upload.
			_ = os.Remove(encPath)
		}()
		uploadPath = encPath
		contentType = "application/octet-stream"
		encrypted = true
	}
	f, err := os.Open(uploadPath)
	if err != nil {
		return "", 0, "", encrypted, err
	}
	defer func() {
		// Best-effort close of read-only backup artifact file after upload finishes.
		_ = f.Close()
	}()
	hasher := sha256.New()
	sz, err := io.Copy(hasher, f)
	if err != nil {
		return "", 0, "", encrypted, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, "", encrypted, err
	}
	if _, err := targetBlob.PutObject(ctx, objectstore.PutInput{
		Key:         finalKey,
		Body:        f,
		Size:        sz,
		ContentType: contentType,
	}); err != nil {
		return "", 0, "", encrypted, err
	}
	return finalKey, sz, hex.EncodeToString(hasher.Sum(nil)), encrypted, nil
}

func snapshotDatastore(ctx context.Context, ds datastore.Store, storeID string, roles, cols []string, targetBlob objectstore.Store, prefix string, envCipher secrets.EnvelopeCipher) (maintenance.BackupStoreArtifact, error) {
	// Fast path: SQLite consistent online snapshot via VACUUM INTO.
	if sc, ok := datastore.AsSnapshotCopier(ds); ok {
		tmpDir, err := os.MkdirTemp("", "kanri-backup-*")
		if err == nil {
			defer func() {
				// Best-effort cleanup of temporary SQLite snapshot directory after upload.
				_ = os.RemoveAll(tmpDir)
			}()
			snapPath := filepath.Join(tmpDir, storeID+".sqlite")
			if snapErr := sc.CopySnapshotTo(ctx, snapPath); snapErr == nil {
				finalKey, snapSize, digest, enc, upErr := uploadFileArtifact(ctx, snapPath, prefix+storeID+".sqlite", "application/x-sqlite3", targetBlob, envCipher)
				if upErr != nil {
					return maintenance.BackupStoreArtifact{}, upErr
				}
				format := "sqlite-snapshot"
				if enc {
					format = "sqlite-snapshot+enc"
				}
				return maintenance.BackupStoreArtifact{
					Roles:       roles,
					StoreID:     storeID,
					Driver:      ds.Driver(),
					Format:      format,
					Key:         finalKey,
					SizeBytes:   snapSize,
					SHA256:      digest,
					Collections: cols,
				}, nil
			}
		}
	}

	// Vendor-neutral fallback (PostgreSQL / MongoDB / memstore): gzipped canonical NDJSON spooled
	// to a temporary file so multi-GB backups never OOM Go heap.
	spool, err := os.CreateTemp("", "kanri-backup-ndjson-*.gz")
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	spoolPath := spool.Name()
	defer func() {
		// Best-effort close of temporary backup spool file after upload or error.
		_ = spool.Close()
		// Best-effort cleanup of temporary backup spool file after upload or error.
		_ = os.Remove(spoolPath)
	}()
	gz := gzip.NewWriter(spool)
	enc := json.NewEncoder(gz)
	var docCount int64
	const pageSize = int64(250)
	// rtt-guard:bounded per-collection backup dump over declared store collections
	for _, colName := range cols {
		col := ds.Collection(colName)
		var (
			skip      int64
			lastID    any
			useKeyset = true
		)
		// rtt-guard:bounded paginated collection snapshot stream
		for {
			var (
				docs []map[string]any
				err  error
			)
			if useKeyset && lastID != nil {
				docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else if useKeyset {
				docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else {
				docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.All(), datastore.WithSkip(skip), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			}
			if err != nil {
				// Best-effort close of gzip writer before returning primary datastore read error.
				_ = gz.Close()
				return maintenance.BackupStoreArtifact{}, fmt.Errorf("dump %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			for _, d := range docs {
				if err := enc.Encode(map[string]any{"collection": colName, "doc": d}); err != nil {
					// Best-effort close of gzip writer before returning primary JSON encode error.
					_ = gz.Close()
					return maintenance.BackupStoreArtifact{}, err
				}
				docCount++
			}
			skip += int64(len(docs))
			if idVal, hasID := docs[len(docs)-1]["_id"]; hasID && idVal != nil {
				lastID = idVal
			} else {
				useKeyset = false
			}
			if int64(len(docs)) < pageSize {
				break
			}
		}
	}
	if err := gz.Close(); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	if err := spool.Close(); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	finalKey, sz, digest, encrypted, err := uploadFileArtifact(ctx, spoolPath, prefix+storeID+".ndjson.gz", "application/gzip", targetBlob, envCipher)
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	format := "ndjson-gzip"
	if encrypted {
		format = "ndjson-gzip+enc"
	}
	return maintenance.BackupStoreArtifact{
		Roles:       roles,
		StoreID:     storeID,
		Driver:      ds.Driver(),
		Format:      format,
		Key:         finalKey,
		SizeBytes:   sz,
		SHA256:      digest,
		Collections: cols,
		DocCount:    docCount,
	}, nil
}

func writeBlobInventoryManifest(ctx context.Context, dataDS datastore.Store, targetBlob objectstore.Store, prefix string, envCipher secrets.EnvelopeCipher) (maintenance.BackupStoreArtifact, error) {
	type blobRow struct {
		ID        any    `ds:"_id" json:"-"`
		SHA256    string `ds:"sha256" json:"sha256"`
		ObjectKey string `ds:"objectKey" json:"objectKey"`
		SizeBytes int64  `ds:"sizeBytes" json:"sizeBytes"`
	}
	spool, err := os.CreateTemp("", "kanri-backup-blobs-*.json")
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	spoolPath := spool.Name()
	defer func() {
		// Best-effort close of temporary backup spool file after upload or error.
		_ = spool.Close()
		// Best-effort cleanup of temporary backup spool file after upload or error.
		_ = os.Remove(spoolPath)
	}()

	if _, err := spool.WriteString("["); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}

	col := dataDS.Collection("storage_blobs")
	const pageSize = int64(500)
	var (
		lastID   any
		docCount int64
	)
	// rtt-guard:bounded paginated blob inventory manifest stream
	for {
		filter := datastore.Ne("status", "gc_deleting")
		if lastID != nil {
			filter = datastore.And(filter, datastore.Gt("_id", lastID))
		}
		page, err := datastore.FindAll[blobRow](
			ctx,
			col,
			filter,
			datastore.WithSort(datastore.Asc("_id")),
			datastore.WithLimit(pageSize),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return maintenance.BackupStoreArtifact{}, err
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if docCount > 0 {
				if _, wErr := spool.WriteString(","); wErr != nil {
					return maintenance.BackupStoreArtifact{}, wErr
				}
			}
			raw, mErr := json.Marshal(row)
			if mErr != nil {
				return maintenance.BackupStoreArtifact{}, mErr
			}
			if _, wErr := spool.Write(raw); wErr != nil {
				return maintenance.BackupStoreArtifact{}, wErr
			}
			docCount++
			lastID = row.ID
		}
		if int64(len(page)) < pageSize || lastID == nil {
			break
		}
	}
	if _, err := spool.WriteString("]"); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	if err := spool.Close(); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}

	finalKey, sz, digest, encrypted, err := uploadFileArtifact(ctx, spoolPath, prefix+"blobs-manifest.json", "application/json", targetBlob, envCipher)
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	format := "blob-manifest"
	if encrypted {
		format = "blob-manifest+enc"
	}
	return maintenance.BackupStoreArtifact{
		Roles:     []string{"blob"},
		StoreID:   "cas-manifest",
		Driver:    "manifest",
		Format:    format,
		Key:       finalKey,
		SizeBytes: sz,
		SHA256:    digest,
		DocCount:  docCount,
	}, nil
}

func (s *Service) pruneOldBackups(ctx context.Context, metaDS datastore.Store, currentTargetID string, currentTargetBlob objectstore.Store, retentionCount int) error {
	all, err := datastore.FindAll[maintenance.BackupRecord](
		ctx,
		metaDS.Collection(repairrunner.BackupsCollection),
		datastore.Eq("status", "completed"),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(all) <= retentionCount {
		return err
	}
	stale := all[retentionCount:]
	staleIDs := make([]string, 0, len(stale))

	// Resolve each record's own TargetBlobStoreID so backups written to earlier pools are properly pruned.
	type openedPool struct {
		store   objectstore.Store
		release func()
	}
	pools := map[string]openedPool{
		currentTargetID: {store: currentTargetBlob, release: func() {}},
	}
	defer func() {
		for _, p := range pools {
			if p.release != nil {
				p.release()
			}
		}
	}()

	getBlobPool := func(storeID string) objectstore.Store {
		sid := strings.TrimSpace(storeID)
		if sid == "" || sid == currentTargetID {
			return currentTargetBlob
		}
		if p, ok := pools[sid]; ok {
			return p.store
		}
		lookupID := sid
		if lookupID == "default" {
			lookupID = ""
		}
		_, st, rel, rErr := s.resolveTargetBlobStore(ctx, lookupID)
		if rErr != nil || st == nil {
			if rel != nil {
				rel()
			}
			return currentTargetBlob
		}
		pools[sid] = openedPool{store: st, release: rel}
		return st
	}

	for _, b := range stale {
		staleIDs = append(staleIDs, b.BackupID)
		pool := getBlobPool(b.TargetBlobStoreID)
		if pool == nil {
			continue
		}
		for _, a := range b.Artifacts {
			// Best-effort delete of expired backup artifact object on its owning blob store.
			_ = pool.DeleteObject(ctx, a.Key)
		}
		if b.ManifestKey != "" {
			// Best-effort delete of expired backup manifest object on its owning blob store.
			_ = pool.DeleteObject(ctx, b.ManifestKey)
		}
	}
	_, err = metaDS.Collection(repairrunner.BackupsCollection).DeleteMany(ctx, datastore.In("backupId", staleIDs...))
	return err
}

func (s *Service) ListBackups(ctx context.Context, page, pageSize int) ([]maintenance.BackupRecord, int64, error) {
	metaDS, err := s.metaStore()
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	col := metaDS.Collection(repairrunner.BackupsCollection)
	total, err := col.Count(ctx, datastore.All())
	if err != nil {
		return nil, 0, err
	}
	items, err := datastore.FindAll[maintenance.BackupRecord](
		ctx,
		col,
		datastore.All(),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []maintenance.BackupRecord{}
	}
	return items, total, nil
}

func (s *Service) VerifyRestore(ctx context.Context, backupID string) (maintenance.BackupVerifyResult, error) {
	metaDS, err := s.metaStore()
	if err != nil {
		return maintenance.BackupVerifyResult{}, err
	}
	var rec maintenance.BackupRecord
	found, err := metaDS.Collection(repairrunner.BackupsCollection).FindOne(ctx, datastore.Eq("backupId", strings.TrimSpace(backupID)), &rec, datastore.WithOnePrimaryRead())
	if err != nil {
		return maintenance.BackupVerifyResult{}, err
	}
	if !found {
		return maintenance.BackupVerifyResult{}, maintenance.ErrBackupNotFound
	}
	targetID := rec.TargetBlobStoreID
	if targetID == "default" {
		targetID = ""
	}
	_, targetBlob, rel, err := s.resolveTargetBlobStore(ctx, targetID)
	if err != nil {
		return maintenance.BackupVerifyResult{}, err
	}
	defer rel()

	res := maintenance.BackupVerifyResult{
		BackupID:  rec.BackupID,
		Valid:     true,
		CheckedAt: clock.Now(s.clk).UTC(),
	}
	checkKey := func(key, expectedSHA string) {
		out, gErr := targetBlob.GetObject(ctx, objectstore.GetInput{Key: key})
		if gErr != nil {
			res.Valid = false
			res.MissingArtifacts = append(res.MissingArtifacts, key)
			return
		}
		h := sha256.New()
		_, cErr := io.Copy(h, out.Body)
		// Best-effort close of object stream after streaming SHA-256 verification completes.
		_ = out.Body.Close()
		if cErr != nil || hex.EncodeToString(h.Sum(nil)) != expectedSHA {
			res.Valid = false
			res.CorruptedArtifacts = append(res.CorruptedArtifacts, key)
			return
		}
		res.VerifiedArtifacts++
	}

	if rec.ManifestKey != "" {
		checkKey(rec.ManifestKey, rec.ManifestSHA256)
	}
	for _, a := range rec.Artifacts {
		checkKey(a.Key, a.SHA256)
	}
	return res, nil
}
