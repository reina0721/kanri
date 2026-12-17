// Package backup coordinates consistent multi-store snapshots (config, data, audit, jobs)
// and optional blob inventory manifests with SHA-256 verification and retention pruning.
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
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

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/repairrunner"
)

type ServiceDeps struct {
	Handle     datastore.Handle
	Topology   storage.TopologyManager
	BlobRouter objectstore.Router
	Clock      clock.Source
}

type Service struct {
	handle     datastore.Handle
	topology   storage.TopologyManager
	coord      storage.MobilityCoordinator
	blobRouter objectstore.Router
	clk        clock.Source
}

var _ maintenance.BackupService = (*Service)(nil)

func NewService(deps ServiceDeps) *Service {
	s := &Service{
		handle:     deps.Handle,
		topology:   deps.Topology,
		blobRouter: deps.BlobRouter,
		clk:        deps.Clock,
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

func (s *Service) CreateBackup(ctx context.Context, opts maintenance.CreateBackupOptions) (maintenance.BackupRecord, error) {
	metaDS, err := s.metaStore()
	if err != nil {
		return maintenance.BackupRecord{}, err
	}
	if s.coord == nil {
		return maintenance.BackupRecord{}, errors.New("backup requires storage mobility coordinator")
	}
	targetID, targetBlob, releaseBlob, err := s.resolveTargetBlobStore(ctx, opts.TargetBlobStoreID)
	if err != nil {
		return maintenance.BackupRecord{}, err
	}
	defer releaseBlob()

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

	doc := s.coord.TopologyDocumentCopy()
	descs := s.coord.Descriptors()

	// Collect distinct active datastores covering config, data, audit, and jobs roles.
	rolesByStore := map[string][]string{}
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs} {
		sid := doc.Roles.Get(role)
		if sid != "" && !slices.Contains(rolesByStore[sid], string(role)) {
			rolesByStore[sid] = append(rolesByStore[sid], string(role))
		}
	}
	colsByStore := map[string][]string{}
	for _, d := range descs {
		if !slices.Contains(d.Needs, storage.KindDatastore) {
			continue
		}
		sid, _, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, storage.KindDatastore)
		if sid == "" {
			continue
		}
		for _, c := range d.Collections {
			if c != "" && !slices.Contains(colsByStore[sid], c) {
				colsByStore[sid] = append(colsByStore[sid], c)
			}
		}
	}
	storeIDs := make([]string, 0, len(rolesByStore))
	for sid := range rolesByStore {
		storeIDs = append(storeIDs, sid)
	}
	sort.Strings(storeIDs)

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
		art, snapErr := snapshotDatastore(ctx, opened.Datastore, sid, rolesByStore[sid], cols, targetBlob, prefix)
		rel()
		if snapErr != nil {
			rec.Status = "failed"
			rec.ErrorMessage = fmt.Sprintf("snapshot datastore %q: %v", sid, snapErr)
			break
		}
		rec.Artifacts = append(rec.Artifacts, art)
		rec.TotalBytes += art.SizeBytes
	}

	// Optional blob CAS inventory manifest.
	if rec.Status == "completed" && opts.IncludeBlobs {
		if dataStoreID := doc.Roles.Get(storage.RoleData); dataStoreID != "" {
			if opened, rel, oErr := s.coord.OpenStoreTransient(ctx, dataStoreID); oErr == nil && opened.Datastore != nil {
				art, bErr := writeBlobInventoryManifest(ctx, opened.Datastore, targetBlob, prefix)
				rel()
				if bErr == nil {
					rec.Artifacts = append(rec.Artifacts, art)
					rec.TotalBytes += art.SizeBytes
				}
			}
		}
	}

	// Write canonical backup manifest JSON + SHA-256 digest.
	if rec.Status == "completed" {
		doneAt := clock.Now(s.clk).UTC()
		rec.CompletedAt = &doneAt
		manifestBytes, _ := json.MarshalIndent(map[string]any{
			"backupId":          rec.BackupID,
			"createdAt":         rec.CreatedAt,
			"completedAt":       doneAt,
			"targetBlobStoreId": rec.TargetBlobStoreID,
			"includeBlobs":      rec.IncludeBlobs,
			"artifacts":         rec.Artifacts,
			"totalBytes":        rec.TotalBytes,
		}, "", "  ")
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

	if err := metaDS.Collection(repairrunner.BackupsCollection).Insert(ctx, rec); err != nil {
		return rec, err
	}

	if rec.Status == "completed" && opts.RetentionCount > 0 {
		// Best-effort retention pruning after new backup is durable.
		_ = s.pruneOldBackups(ctx, metaDS, targetBlob, opts.RetentionCount)
	}
	if rec.Status == "failed" {
		return rec, errors.New(rec.ErrorMessage)
	}
	return rec, nil
}

func snapshotDatastore(ctx context.Context, ds datastore.Store, storeID string, roles, cols []string, targetBlob objectstore.Store, prefix string) (maintenance.BackupStoreArtifact, error) {
	// Fast path: SQLite consistent online snapshot via VACUUM INTO.
	if sc, ok := datastore.AsSnapshotCopier(ds); ok {
		tmpDir, err := os.MkdirTemp("", "kanri-backup-*")
		if err == nil {
			defer func() {
				// Best-effort cleanup of temp snapshot directory after upload finishes.
				_ = os.RemoveAll(tmpDir)
			}()
			snapPath := filepath.Join(tmpDir, storeID+".sqlite")
			if snapErr := sc.CopySnapshotTo(ctx, snapPath); snapErr == nil {
				f, openErr := os.Open(snapPath)
				if openErr == nil {
					defer func() {
						// Best-effort close of temporary snapshot file.
						_ = f.Close()
					}()
					hasher := sha256.New()
					snapSize, hashErr := io.Copy(hasher, f)
					if hashErr == nil {
						if _, seekErr := f.Seek(0, io.SeekStart); seekErr == nil {
							key := prefix + storeID + ".sqlite"
							if _, putErr := targetBlob.PutObject(ctx, objectstore.PutInput{
								Key:         key,
								Body:        f,
								Size:        snapSize,
								ContentType: "application/x-sqlite3",
							}); putErr != nil {
								return maintenance.BackupStoreArtifact{}, putErr
							}
							return maintenance.BackupStoreArtifact{
								Roles:       roles,
								StoreID:     storeID,
								Driver:      ds.Driver(),
								Format:      "sqlite-snapshot",
								Key:         key,
								SizeBytes:   snapSize,
								SHA256:      hex.EncodeToString(hasher.Sum(nil)),
								Collections: cols,
							}, nil
						}
					}
				}
			}
		}
	}

	// Vendor-neutral fallback (PostgreSQL / MongoDB / memstore): gzipped canonical NDJSON spooled
	// to a temporary file so multi-GB backups never OOM Go heap.
	spool, err := os.CreateTemp("", "kanri-backup-ndjson-*.gz")
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	defer func() {
		// Best-effort temp spool close; uploaded backup artifact is already persisted or error returned.
		_ = spool.Close()
		// Best-effort temp spool removal; orphaned temp files do not corrupt backup state.
		_ = os.Remove(spool.Name())
	}()
	hasher := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(spool, hasher))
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
				// Best-effort close of partial gzip stream on datastore read failure.
				_ = gz.Close()
				return maintenance.BackupStoreArtifact{}, fmt.Errorf("dump %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			for _, d := range docs {
				if err := enc.Encode(map[string]any{"collection": colName, "doc": d}); err != nil {
					// Best-effort close of partial gzip stream on JSON encode failure.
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
	stat, err := spool.Stat()
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	key := prefix + storeID + ".ndjson.gz"
	if _, err := targetBlob.PutObject(ctx, objectstore.PutInput{
		Key:         key,
		Body:        spool,
		Size:        stat.Size(),
		ContentType: "application/gzip",
	}); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	return maintenance.BackupStoreArtifact{
		Roles:       roles,
		StoreID:     storeID,
		Driver:      ds.Driver(),
		Format:      "ndjson-gzip",
		Key:         key,
		SizeBytes:   stat.Size(),
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		Collections: cols,
		DocCount:    docCount,
	}, nil
}

func writeBlobInventoryManifest(ctx context.Context, dataDS datastore.Store, targetBlob objectstore.Store, prefix string) (maintenance.BackupStoreArtifact, error) {
	type blobRow struct {
		SHA256    string `json:"sha256"`
		ObjectKey string `json:"objectKey"`
		SizeBytes int64  `json:"sizeBytes"`
	}
	rows, err := datastore.FindAll[blobRow](ctx, dataDS.Collection("storage_blobs"), datastore.Ne("status", "gc_deleting"), datastore.WithPrimaryRead())
	if err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(raw)
	key := prefix + "blobs-manifest.json"
	if _, err := targetBlob.PutObject(ctx, objectstore.PutInput{
		Key:         key,
		Body:        bytes.NewReader(raw),
		Size:        int64(len(raw)),
		ContentType: "application/json",
	}); err != nil {
		return maintenance.BackupStoreArtifact{}, err
	}
	return maintenance.BackupStoreArtifact{
		Roles:     []string{"blob"},
		StoreID:   "cas-manifest",
		Driver:    "manifest",
		Format:    "blob-manifest",
		Key:       key,
		SizeBytes: int64(len(raw)),
		SHA256:    hex.EncodeToString(sum[:]),
		DocCount:  int64(len(rows)),
	}, nil
}

func (s *Service) pruneOldBackups(ctx context.Context, metaDS datastore.Store, targetBlob objectstore.Store, retentionCount int) error {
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
	for _, b := range stale {
		staleIDs = append(staleIDs, b.BackupID)
		for _, a := range b.Artifacts {
			// Best-effort delete of expired backup artifact object.
			_ = targetBlob.DeleteObject(ctx, a.Key)
		}
		if b.ManifestKey != "" {
			// Best-effort delete of expired backup manifest object.
			_ = targetBlob.DeleteObject(ctx, b.ManifestKey)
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
		// Best-effort close of verified backup stream after digest check completes.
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
