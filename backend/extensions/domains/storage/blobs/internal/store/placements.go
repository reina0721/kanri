package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

const (
	PlacementsCollection         = "blob_placements"
	InventorySnapshotsCollection = "store_inventory_snapshots"
	MobilityLeasesCollection     = "blob_mobility_leases"

	maxOrphanSamples = 20
)

type placementDoc struct {
	SHA256     string `json:"sha256"`
	StoreID    string `json:"storeId"`
	Status     string `json:"status"` // present | copying | deleting
	SizeBytes  int64  `json:"sizeBytes"`
	VerifiedAt int64  `json:"verifiedAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type inventorySnapshotDoc struct {
	StoreID              string   `json:"storeId"`
	CASBytes             int64    `json:"casBytes"`
	CASCount             int64    `json:"casCount"`
	StagingBytes         int64    `json:"stagingBytes"`
	StagingCount         int64    `json:"stagingCount"`
	AvatarBytes          int64    `json:"avatarBytes"`
	AvatarCount          int64    `json:"avatarCount"`
	PreviewBytes         int64    `json:"previewBytes"`
	PreviewCount         int64    `json:"previewCount"`
	OrphanBytes          int64    `json:"orphanBytes"`
	OrphanCount          int64    `json:"orphanCount"`
	IncompleteMultiparts int64    `json:"incompleteMultiparts"`
	OrphanSampleKeys     []string `json:"orphanSampleKeys,omitempty"`
	ScannedAt            int64    `json:"scannedAt"`
}

type mobilityLeaseDoc struct {
	LeaseID   string `json:"leaseId"`
	StoreID   string `json:"storeId"`
	ExpiresAt int64  `json:"expiresAt"`
}

var _ api.InventoryManager = (*Store)(nil)

func (s *Store) primaryStoreID() string {
	if s == nil || s.blobRouter == nil {
		return ""
	}
	if mpr, ok := s.blobRouter.(objectstore.MultiPoolRouter); ok {
		return strings.TrimSpace(mpr.PrimaryStoreIDFor(OwnerID))
	}
	return ""
}

func (s *Store) RecordPlacement(ctx context.Context, hash, storeID string, sizeBytes int64, now int64) error {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return nil
	}
	norm, ok := blobs.NormalizeSHA256(hash)
	if !ok {
		return api.ErrInvalidHash
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	col := st.Collection(PlacementsCollection)
	upd := datastore.NewUpdate().
		Set("status", "present").
		Set("sizeBytes", sizeBytes).
		Set("verifiedAt", now).
		Set("updatedAt", now).
		SetOnInsert("sha256", norm).
		SetOnInsert("storeId", storeID)
	var out placementDoc
	_, err = col.FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("sha256", norm), datastore.Eq("storeId", storeID)),
		upd,
		&out,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if errors.Is(err, datastore.ErrDuplicateKey) {
		_, err = col.UpdateOne(
			ctx,
			datastore.And(datastore.Eq("sha256", norm), datastore.Eq("storeId", storeID)),
			datastore.NewUpdate().Set("status", "present").Set("sizeBytes", sizeBytes).Set("verifiedAt", now).Set("updatedAt", now),
		)
	}
	return err
}

func (s *Store) DeletePlacement(ctx context.Context, hash, storeID string) error {
	storeID = strings.TrimSpace(storeID)
	norm, ok := blobs.NormalizeSHA256(hash)
	if !ok || storeID == "" {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(PlacementsCollection).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("sha256", norm), datastore.Eq("storeId", storeID)),
	)
	return err
}

func (s *Store) ListPlacedHashes(ctx context.Context, storeID string) (map[string]struct{}, error) {
	storeID = strings.TrimSpace(storeID)
	out := make(map[string]struct{})
	if storeID == "" {
		return out, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[placementDoc](
		ctx,
		st.Collection(PlacementsCollection),
		datastore.And(datastore.Eq("storeId", storeID), datastore.In("status", "present", "ready")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		out[d.SHA256] = struct{}{}
	}
	return out, nil
}

// ResolvePlacementStoreIDs returns all distinct pool store IDs currently recorded as
// holding a ready/present copy of the given SHA-256 blob in blob_placements.
func (s *Store) ResolvePlacementStoreIDs(ctx context.Context, hash string) []string {
	norm, ok := blobs.NormalizeSHA256(hash)
	if !ok {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return nil
	}
	docs, err := datastore.FindAll[placementDoc](
		ctx,
		st.Collection(PlacementsCollection),
		datastore.And(datastore.Eq("sha256", norm), datastore.In("status", "present", "ready")),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(docs) == 0 {
		return nil
	}
	out := make([]string, 0, len(docs))
	seen := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		id := strings.TrimSpace(d.StoreID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (s *Store) ListKnownBlobs(ctx context.Context, afterSHA256 string, limit int) ([]api.BlobInfo, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	filter := datastore.Ne("status", "gc_deleting")
	if strings.TrimSpace(afterSHA256) != "" {
		filter = datastore.And(filter, datastore.Gt("sha256", strings.TrimSpace(afterSHA256)))
	}
	docs, err := datastore.FindAll[blobDoc](
		ctx,
		st.Collection(BlobsCollection),
		filter,
		datastore.WithSort(datastore.Asc("sha256")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.BlobInfo, 0, len(docs))
	for _, d := range docs {
		out = append(out, toBlobInfo(d))
	}
	return out, nil
}

func (s *Store) AcquireMobilityLease(ctx context.Context, leaseID, storeID string, ttl time.Duration, now int64) error {
	leaseID = strings.TrimSpace(leaseID)
	storeID = strings.TrimSpace(storeID)
	if leaseID == "" || storeID == "" {
		return api.ErrInvalidInput
	}
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	expiresAt := now + ttl.Milliseconds()
	var out mobilityLeaseDoc
	_, err = st.Collection(MobilityLeasesCollection).FindOneAndUpdate(
		ctx,
		datastore.Eq("leaseId", leaseID),
		datastore.NewUpdate().Set("storeId", storeID).Set("expiresAt", expiresAt).SetOnInsert("leaseId", leaseID),
		&out,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	return err
}

func (s *Store) ReleaseMobilityLease(ctx context.Context, leaseID string) error {
	leaseID = strings.TrimSpace(leaseID)
	if leaseID == "" {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(MobilityLeasesCollection).DeleteOne(ctx, datastore.Eq("leaseId", leaseID))
	return err
}

func (s *Store) activeLeasedStores(ctx context.Context, now int64) map[string]bool {
	out := map[string]bool{}
	st, err := s.store()
	if err != nil {
		return out
	}
	docs, err := datastore.FindAll[mobilityLeaseDoc](
		ctx,
		st.Collection(MobilityLeasesCollection),
		datastore.Gt("expiresAt", now),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return out
	}
	for _, d := range docs {
		if d.StoreID != "" {
			out[d.StoreID] = true
		}
	}
	return out
}

func extractCASHashFromKey(key string) (string, bool) {
	// Canonical key format: "blobs/<2>/<2>/<64-hex>"
	if !strings.HasPrefix(key, "blobs/") {
		return "", false
	}
	parts := strings.Split(key, "/")
	if len(parts) != 4 {
		return "", false
	}
	return blobs.NormalizeSHA256(parts[3])
}

// ScanStoreInventory walks one physical object store in paginated batches, classifies every
// object by prefix (CAS / Staging / Avatar / Preview / Orphan), reconciles CAS keys against
// storage_blobs, counts incomplete multipart uploads, and persists the snapshot.
func (s *Store) ScanStoreInventory(ctx context.Context, storeID string, objStore objectstore.Store, now int64) (storage.BlobCompositionStats, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" || objStore == nil {
		return storage.BlobCompositionStats{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return storage.BlobCompositionStats{}, err
	}

	var stats storage.BlobCompositionStats
	type casEntry struct {
		key  string
		hash string
		size int64
	}
	var casBatch []casEntry
	flushCAS := func() error {
		if len(casBatch) == 0 {
			return nil
		}
		hashes := make([]string, 0, len(casBatch))
		for _, e := range casBatch {
			hashes = append(hashes, e.hash)
		}
		knownDocs, qErr := datastore.FindAll[blobDoc](ctx, st.Collection(BlobsCollection), datastore.In("sha256", hashes...), datastore.WithPrimaryRead())
		if qErr != nil {
			return qErr
		}
		known := make(map[string]bool, len(knownDocs))
		for _, d := range knownDocs {
			known[d.SHA256] = true
		}
		for _, e := range casBatch {
			if known[e.hash] {
				stats.CASCount++
				stats.CASBytes += e.size
			} else {
				stats.OrphanCount++
				stats.OrphanBytes += e.size
				if len(stats.OrphanSampleKeys) < maxOrphanSamples {
					stats.OrphanSampleKeys = append(stats.OrphanSampleKeys, e.key)
				}
			}
		}
		casBatch = casBatch[:0]
		return nil
	}

	token := ""
	// rtt-guard:bounded paginated objectstore listing with 500-hash batch datastore checks
	for {
		if ctx.Err() != nil {
			return storage.BlobCompositionStats{}, ctx.Err()
		}
		page, listErr := objStore.ListPrefix(ctx, "", 1000, token)
		if listErr != nil {
			return storage.BlobCompositionStats{}, listErr
		}
		for _, obj := range page.Objects {
			switch {
			case strings.HasPrefix(obj.Key, "blobs/"):
				if hash, ok := extractCASHashFromKey(obj.Key); ok {
					casBatch = append(casBatch, casEntry{key: obj.Key, hash: hash, size: obj.Size})
					if len(casBatch) >= 500 {
						if err := flushCAS(); err != nil {
							return storage.BlobCompositionStats{}, err
						}
					}
				} else {
					stats.OrphanCount++
					stats.OrphanBytes += obj.Size
					if len(stats.OrphanSampleKeys) < maxOrphanSamples {
						stats.OrphanSampleKeys = append(stats.OrphanSampleKeys, obj.Key)
					}
				}
			case strings.HasPrefix(obj.Key, "staging/"):
				stats.StagingCount++
				stats.StagingBytes += obj.Size
			case strings.HasPrefix(obj.Key, "avatars/"):
				stats.AvatarCount++
				stats.AvatarBytes += obj.Size
			case strings.HasPrefix(obj.Key, "previews/"):
				stats.PreviewCount++
				stats.PreviewBytes += obj.Size
			case strings.HasPrefix(obj.Key, "backups/"):
				// Coordinated system backups are managed by maintenance retention, never counted as orphans.
				continue
			default:
				stats.OrphanCount++
				stats.OrphanBytes += obj.Size
				if len(stats.OrphanSampleKeys) < maxOrphanSamples {
					stats.OrphanSampleKeys = append(stats.OrphanSampleKeys, obj.Key)
				}
			}
		}
		if !page.Truncated || page.NextContinuationToken == "" {
			break
		}
		token = page.NextContinuationToken
	}
	if err := flushCAS(); err != nil {
		return storage.BlobCompositionStats{}, err
	}

	if ml, ok := objectstore.AsMultipartLister(objStore); ok {
		if parts, mpErr := ml.ListIncompleteMultiparts(ctx, "staging/", 1000); mpErr == nil {
			stats.IncompleteMultiparts = int64(len(parts))
		}
	}

	snapDoc := inventorySnapshotDoc{
		StoreID:              storeID,
		CASBytes:             stats.CASBytes,
		CASCount:             stats.CASCount,
		StagingBytes:         stats.StagingBytes,
		StagingCount:         stats.StagingCount,
		AvatarBytes:          stats.AvatarBytes,
		AvatarCount:          stats.AvatarCount,
		PreviewBytes:         stats.PreviewBytes,
		PreviewCount:         stats.PreviewCount,
		OrphanBytes:          stats.OrphanBytes,
		OrphanCount:          stats.OrphanCount,
		IncompleteMultiparts: stats.IncompleteMultiparts,
		OrphanSampleKeys:     stats.OrphanSampleKeys,
		ScannedAt:            now,
	}
	_, err = st.Collection(InventorySnapshotsCollection).Replace(
		ctx,
		datastore.Eq("storeId", storeID),
		snapDoc,
		datastore.WithUpsert(true),
	)
	if err != nil {
		return storage.BlobCompositionStats{}, err
	}
	return stats, nil
}

// GetStoreInventorySnapshot loads the most recent persisted composition snapshot for storeID.
func (s *Store) GetStoreInventorySnapshot(ctx context.Context, storeID string) (storage.BlobCompositionStats, int64, bool, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return storage.BlobCompositionStats{}, 0, false, nil
	}
	st, err := s.store()
	if err != nil {
		return storage.BlobCompositionStats{}, 0, false, err
	}
	var doc inventorySnapshotDoc
	found, err := st.Collection(InventorySnapshotsCollection).FindOne(ctx, datastore.Eq("storeId", storeID), &doc)
	if err != nil || !found {
		return storage.BlobCompositionStats{}, 0, false, err
	}
	return storage.BlobCompositionStats{
		CASBytes:             doc.CASBytes,
		CASCount:             doc.CASCount,
		StagingBytes:         doc.StagingBytes,
		StagingCount:         doc.StagingCount,
		AvatarBytes:          doc.AvatarBytes,
		AvatarCount:          doc.AvatarCount,
		PreviewBytes:         doc.PreviewBytes,
		PreviewCount:         doc.PreviewCount,
		OrphanBytes:          doc.OrphanBytes,
		OrphanCount:          doc.OrphanCount,
		IncompleteMultiparts: doc.IncompleteMultiparts,
		OrphanSampleKeys:     doc.OrphanSampleKeys,
	}, doc.ScannedAt, true, nil
}

// CleanupStoreOrphans reclaims expired staging objects, unreferenced CAS orphan files older than
// grace, and stale incomplete multipart uploads on a single blob pool, then refreshes its snapshot.
func (s *Store) CleanupStoreOrphans(ctx context.Context, storeID string, objStore objectstore.Store, grace time.Duration, now int64) (api.OrphanCleanupResult, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" || objStore == nil {
		return api.OrphanCleanupResult{}, api.ErrInvalidInput
	}
	if grace <= 0 {
		grace = 24 * time.Hour
	}
	if leased := s.activeLeasedStores(ctx, now); leased[storeID] {
		return api.OrphanCleanupResult{}, errors.New("blobs: store is protected by an active data mobility lease")
	}
	st, err := s.store()
	if err != nil {
		return api.OrphanCleanupResult{}, err
	}
	cutoffTime := time.UnixMilli(now).Add(-grace)
	var res api.OrphanCleanupResult
	var toDelete []objectstore.ObjectInfo

	token := ""
	type casCheck struct {
		obj  objectstore.ObjectInfo
		hash string
	}
	var casBatch []casCheck
	flushCAS := func() error {
		if len(casBatch) == 0 {
			return nil
		}
		hashes := make([]string, 0, len(casBatch))
		for _, c := range casBatch {
			hashes = append(hashes, c.hash)
		}
		knownDocs, qErr := datastore.FindAll[blobDoc](ctx, st.Collection(BlobsCollection), datastore.In("sha256", hashes...), datastore.WithPrimaryRead())
		if qErr != nil {
			return qErr
		}
		known := make(map[string]bool, len(knownDocs))
		for _, d := range knownDocs {
			known[d.SHA256] = true
		}
		for _, c := range casBatch {
			if !known[c.hash] && (c.obj.LastModified.IsZero() || c.obj.LastModified.Before(cutoffTime)) {
				toDelete = append(toDelete, c.obj)
			}
		}
		casBatch = casBatch[:0]
		return nil
	}

	// rtt-guard:bounded paginated orphan sweep with batched metadata checks
	for {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		page, listErr := objStore.ListPrefix(ctx, "", 1000, token)
		if listErr != nil {
			return res, listErr
		}
		for _, obj := range page.Objects {
			switch {
			case strings.HasPrefix(obj.Key, "staging/"):
				if obj.LastModified.IsZero() || obj.LastModified.Before(cutoffTime) {
					toDelete = append(toDelete, obj)
				}
			case strings.HasPrefix(obj.Key, "blobs/"):
				if hash, ok := extractCASHashFromKey(obj.Key); ok {
					casBatch = append(casBatch, casCheck{obj: obj, hash: hash})
					if len(casBatch) >= 500 {
						if err := flushCAS(); err != nil {
							return res, err
						}
					}
				} else if obj.LastModified.IsZero() || obj.LastModified.Before(cutoffTime) {
					toDelete = append(toDelete, obj)
				}
			case strings.HasPrefix(obj.Key, "avatars/"), strings.HasPrefix(obj.Key, "previews/"), strings.HasPrefix(obj.Key, "backups/"):
				continue
			default:
				if obj.LastModified.IsZero() || obj.LastModified.Before(cutoffTime) {
					toDelete = append(toDelete, obj)
				}
			}
		}
		if !page.Truncated || page.NextContinuationToken == "" {
			break
		}
		token = page.NextContinuationToken
	}
	if err := flushCAS(); err != nil {
		return res, err
	}

	if len(toDelete) > 0 {
		if bd, ok := objectstore.AsBatchDeleter(objStore); ok {
			const batchLimit = 500
			for start := 0; start < len(toDelete); start += batchLimit {
				end := min(start+batchLimit, len(toDelete))
				keys := make([]string, 0, end-start)
				var bytesSum int64
				for _, o := range toDelete[start:end] {
					keys = append(keys, o.Key)
					bytesSum += o.Size
				}
				n, delErr := bd.DeleteObjects(ctx, keys)
				if delErr == nil {
					res.DeletedObjects += int64(n)
					res.ReclaimedBytes += bytesSum
				}
			}
		} else {
			for _, o := range toDelete {
				if delErr := objStore.DeleteObject(ctx, o.Key); delErr == nil || errors.Is(delErr, objectstore.ErrNotFound) {
					res.DeletedObjects++
					res.ReclaimedBytes += o.Size
				}
			}
		}
	}

	if ml, ok := objectstore.AsMultipartLister(objStore); ok {
		if parts, mpErr := ml.ListIncompleteMultiparts(ctx, "staging/", 500); mpErr == nil {
			for _, mp := range parts {
				if mp.InitiatedAt.IsZero() || mp.InitiatedAt.Before(cutoffTime) {
					if abortErr := objStore.AbortMultipart(ctx, mp.Key, mp.UploadID); abortErr == nil {
						res.AbortedMultiparts++
					}
				}
			}
		}
	}

	// Best-effort refresh of the persisted inventory snapshot after cleanup.
	_, _ = s.ScanStoreInventory(ctx, storeID, objStore, now)
	return res, nil
}
