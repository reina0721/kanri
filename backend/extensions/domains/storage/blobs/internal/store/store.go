package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

const (
	OwnerID = "domains.blobs"

	BlobsCollection          = "storage_blobs"
	UploadSessionsCollection = "storage_upload_sessions"

	defaultMaxFileBytes   = int64(2) << 30 // 2 GiB default max file size
	defaultUploadTTL      = 2 * time.Hour
	defaultPartURLTTL     = 30 * time.Minute
	maxRelayPartBytes     = int64(512) << 20 // 512 MiB cap per relayed multipart chunk
	defaultRelayPartBytes = int64(128) << 20
)

type blobDoc struct {
	SHA256     string `json:"sha256"`
	ObjectKey  string `json:"objectKey"`
	SizeBytes  int64  `json:"sizeBytes"`
	MIMEType   string `json:"mimeType"`
	Status           string `json:"status"` // ready | gc_pending | gc_deleting | quarantined
	QuarantineReason string `json:"quarantineReason,omitempty"`
	GCMarkedAt       *int64 `json:"gcMarkedAt,omitempty"`
	CreatedBy  string `json:"createdBy,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type completedPartDoc struct {
	PartNumber int32  `json:"partNumber"`
	ETag       string `json:"etag"`
}

type uploadSessionDoc struct {
	UploadID          string             `json:"uploadId"`
	AccountID         string             `json:"accountId"`
	StoreID           string             `json:"storeId,omitempty"`
	Filename          string             `json:"filename,omitempty"`
	ExpectedSHA256    string             `json:"expectedSha256,omitempty"`
	ExpectedSizeBytes int64              `json:"expectedSizeBytes"`
	VerifiedSHA256    string             `json:"verifiedSha256,omitempty"`
	VerifiedSizeBytes int64              `json:"verifiedSizeBytes,omitempty"`
	MIMEType          string             `json:"mimeType"`
	Mode              string             `json:"mode"`
	ProviderUploadID  string             `json:"providerUploadId,omitempty"`
	StagingKey        string             `json:"stagingKey"`
	Status            string             `json:"status"` // open | completed | aborted
	UploadedParts     []completedPartDoc `json:"uploadedParts,omitempty"`
	CreatedAt         int64              `json:"createdAt"`
	ExpiresAt         int64              `json:"expiresAt"`
}

func toBlobInfo(d blobDoc) api.BlobInfo {
	return api.BlobInfo{
		SHA256:    d.SHA256,
		ObjectKey: d.ObjectKey,
		SizeBytes: d.SizeBytes,
		MIMEType:  d.MIMEType,
		CreatedAt: d.CreatedAt,
	}
}

// Schemas declares all collections and indexes owned exclusively by domains.blobs.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: BlobsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "sha256_1",
					Keys:   []datastore.IndexKey{{Field: "sha256"}},
					Unique: true,
				},
				{
					Name: "status_1_gcMarkedAt_1",
					Keys: []datastore.IndexKey{{Field: "status"}, {Field: "gcMarkedAt"}},
				},
			},
		},
		{
			Collection: UploadSessionsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "uploadId_1",
					Keys:   []datastore.IndexKey{{Field: "uploadId"}},
					Unique: true,
				},
				{
					Name: "accountId_1_status_1",
					Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "status"}},
				},
				{
					Name: "expiresAt_1",
					Keys: []datastore.IndexKey{{Field: "expiresAt"}},
				},
			},
		},
		{
			Collection: PlacementsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "sha256_1_storeId_1",
					Keys:   []datastore.IndexKey{{Field: "sha256"}, {Field: "storeId"}},
					Unique: true,
				},
				{
					Name: "storeId_1_status_1",
					Keys: []datastore.IndexKey{{Field: "storeId"}, {Field: "status"}},
				},
			},
		},
		{
			Collection: InventorySnapshotsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "storeId_1",
					Keys:   []datastore.IndexKey{{Field: "storeId"}},
					Unique: true,
				},
			},
		},
		{
			Collection: MobilityLeasesCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "leaseId_1",
					Keys:   []datastore.IndexKey{{Field: "leaseId"}},
					Unique: true,
				},
				{
					Name: "storeId_1_expiresAt_1",
					Keys: []datastore.IndexKey{{Field: "storeId"}, {Field: "expiresAt"}},
				},
			},
		},
	}
}

// Descriptor returns the multi-store domain descriptor contributed to storage.descriptors@1.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "storage",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore, storage.KindBlob},
		Collections: []string{BlobsCollection, UploadSessionsCollection, PlacementsCollection, InventorySnapshotsCollection, MobilityLeasesCollection},
		Order:       42,
	}.WithSchemas(Schemas(), nil)
}

type Store struct {
	handle       datastore.Handle
	blobRouter   objectstore.Router
	signer       *blobs.TokenSigner
	clock        clock.Source
	maxFileBytes int64
	runtimeCfg   runtimecfg.Reader
	gates        *IngestionGates
	logger       *slog.Logger
	casCache     *blobs.CASReadCache
}

func New(handle datastore.Handle, blobRouter objectstore.Router, signer *blobs.TokenSigner, clk clock.Source, maxFileBytes int64) *Store {
	if maxFileBytes <= 0 {
		maxFileBytes = defaultMaxFileBytes
	}
	return &Store{
		handle:       handle,
		blobRouter:   blobRouter,
		signer:       signer,
		clock:        clk,
		maxFileBytes: maxFileBytes,
		casCache:     blobs.NewCASReadCache(blobs.DefaultCASReadCacheMaxMB, blobs.DefaultCASReadCacheMaxObjectKB),
	}
}

func (s *Store) activeCASCache(ctx context.Context) *blobs.CASReadCache {
	if s == nil || s.casCache == nil {
		return nil
	}
	q := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes)
	s.casCache.Reconfigure(q.CASReadCacheMaxMB, q.CASReadCacheMaxObjectKB)
	if q.CASReadCacheMaxMB <= 0 {
		return nil
	}
	return s.casCache
}

const (
	// Keep 2 attempts (2 * 10s = 20s) strictly below the main HTTP server's 25s WriteTimeout
	// so stale keep-alive resets or brief S3/SeaweedFS stalls retry cleanly instead of triggering 502s.
	smallObjectReadAttemptTimeout  = 10 * time.Second
	smallObjectWriteAttemptTimeout = 10 * time.Second
)

func isTransientBlobWriteError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) ||
		errors.Is(err, objectstore.ErrAccessDenied) ||
		errors.Is(err, objectstore.ErrEntityTooLarge) ||
		errors.Is(err, objectstore.ErrEntityTooSmall) ||
		errors.Is(err, objectstore.ErrStorageFull) ||
		errors.Is(err, objectstore.ErrInvalidKey) ||
		errors.Is(err, api.ErrIngestionBlocked) ||
		errors.Is(err, api.ErrQuarantined) {
		return false
	}
	if errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, objectstore.ErrTimeout) ||
		errors.Is(err, objectstore.ErrUnavailable) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "broken pipe") ||
		strings.Contains(lower, "eof") ||
		strings.Contains(lower, "timeout")
}

func isTransientBlobReadError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, objectstore.ErrNotFound) || errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrContentTooLarge) || errors.Is(err, blobs.ErrCASSkipCache) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, objectstore.ErrUnavailable) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "broken pipe") ||
		strings.Contains(lower, "eof") ||
		strings.Contains(lower, "timeout")
}

// GetCachedObject returns immutable SHA-256 object bytes from the bounded W-TinyLFU cache
// for non-local object stores (e.g. S3/R2/MinIO), coalescing concurrent misses via otter.
// Local filesystem stores bypass this cache to rely directly on the OS page cache.
func (s *Store) GetCachedObject(ctx context.Context, objects objectstore.Store, key string) (blobs.CachedObject, bool, error) {
	if objects == nil || objects.DriverName() == "local" || !strings.HasPrefix(key, "blobs/") {
		return blobs.CachedObject{}, false, nil
	}
	cache := s.activeCASCache(ctx)
	if cache == nil {
		return blobs.CachedObject{}, false, nil
	}
	maxObj := cache.MaxObjectBytes()
	return cache.GetOrLoad(ctx, key, func(loadCtx context.Context) (blobs.CachedObject, error) {
		limit := maxObj
		if limit <= 0 {
			limit = int64(blobs.DefaultCASReadCacheMaxObjectKB) << 10
		}
		var lastErr error
		for attempt := 0; attempt < 2; attempt++ {
			if loadCtx.Err() != nil {
				return blobs.CachedObject{}, loadCtx.Err()
			}
			attemptCtx, cancel := context.WithTimeout(loadCtx, smallObjectReadAttemptTimeout)
			out, err := objects.GetObject(attemptCtx, objectstore.GetInput{Key: key})
			if err != nil {
				cancel()
				lastErr = err
				if attempt == 0 && loadCtx.Err() == nil && isTransientBlobReadError(err) {
					continue
				}
				return blobs.CachedObject{}, err
			}
			if maxObj > 0 && out.ContentLength > maxObj {
				_ = out.Body.Close()
				cancel()
				// Skip caching objects larger than the configured per-object cap.
				return blobs.CachedObject{}, blobs.ErrCASSkipCache
			}
			data, err := io.ReadAll(io.LimitReader(out.Body, limit+1))
			_ = out.Body.Close()
			cancel()
			if err != nil {
				lastErr = err
				if attempt == 0 && loadCtx.Err() == nil && isTransientBlobReadError(err) {
					continue
				}
				return blobs.CachedObject{}, err
			}
			if int64(len(data)) > limit {
				return blobs.CachedObject{}, blobs.ErrCASSkipCache
			}
			return blobs.CachedObject{
				Data:        data,
				ContentType: out.Info.ContentType,
				ETag:        out.Info.ETag,
			}, nil
		}
		return blobs.CachedObject{}, lastErr
	})
}

func (s *Store) SetRuntimeCfg(cfg runtimecfg.Reader) {
	if s != nil {
		s.runtimeCfg = cfg
	}
}

func (s *Store) SetIngestionGates(gates *IngestionGates) {
	if s != nil {
		s.gates = gates
	}
}

func (s *Store) SetLogger(log *slog.Logger) {
	if s != nil {
		s.logger = log
	}
}

func (s *Store) logWarn(ctx context.Context, msg string, attrs ...any) {
	if s != nil && s.logger != nil {
		s.logger.WarnContext(ctx, msg, attrs...)
	}
}

func (s *Store) effectiveMaxFileBytes(ctx context.Context) int64 {
	return blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes).GlobalMaxFileBytes
}

func (s *Store) EffectiveUploadTimeout(ctx context.Context) time.Duration {
	secs := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes).UploadTimeoutSeconds
	if secs < 30 {
		secs = blobs.DefaultUploadTimeoutSeconds
	}
	return time.Duration(secs) * time.Second
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		if errors.Is(err, datastore.ErrUnavailable) {
			return nil, api.ErrUnavailable
		}
		return nil, err
	}
	if st == nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) objectStore() (objectstore.Store, error) {
	if s == nil || s.blobRouter == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.blobRouter.For(OwnerID)
	if err != nil {
		if errors.Is(err, objectstore.ErrUnavailable) {
			return nil, api.ErrUnavailable
		}
		return nil, err
	}
	if st == nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) objectStoreForSession(storeID string) (objectstore.Store, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID != "" && s != nil && s.blobRouter != nil {
		if pinned, ok := s.blobRouter.StoreByID(storeID); ok && pinned != nil {
			return pinned, nil
		}
	}
	return s.objectStore()
}

func (s *Store) effectiveUploadMode(ctx context.Context, objects objectstore.Store) string {
	if p, ok := objectstore.AsUploadModeProvider(objects); ok {
		if m := strings.ToLower(strings.TrimSpace(p.UploadTransportMode())); m == blobs.UploadTransportProxy || m == blobs.UploadTransportAuto || m == blobs.UploadTransportDirect {
			return m
		}
	}
	return blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes).UploadTransportMode
}

func isExternalGrantURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func computeRelayPartMaxBytes(expectedSize, globalMax int64) int64 {
	limit := maxRelayPartBytes
	if globalMax > 0 && globalMax < limit {
		limit = globalMax
	}
	if expectedSize > 0 {
		if expectedSize < limit {
			return expectedSize
		}
		return limit
	}
	if defaultRelayPartBytes < limit {
		return defaultRelayPartBytes
	}
	return limit
}

// EffectiveUploadTransportMode returns the effective upload transport policy ("proxy" | "auto" | "direct")
// for the currently active blob pool.
func (s *Store) EffectiveUploadTransportMode(ctx context.Context) string {
	objects, _ := s.objectStore() // Fall back to runtime config when pool unavailable.
	return s.effectiveUploadMode(ctx, objects)
}

// EffectiveUploadTransportModeForSession returns the upload transport policy for the specific
// pool pinned to an open upload session rather than always assuming the current primary pool.
func (s *Store) EffectiveUploadTransportModeForSession(ctx context.Context, uploadID string) string {
	uploadID = strings.TrimSpace(uploadID)
	if uploadID != "" {
		if st, err := s.store(); err == nil {
			var doc uploadSessionDoc
			if found, qErr := st.Collection(UploadSessionsCollection).FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead()); qErr == nil && found && strings.TrimSpace(doc.StoreID) != "" {
				if objects, oErr := s.objectStoreForSession(doc.StoreID); oErr == nil && objects != nil {
					return s.effectiveUploadMode(ctx, objects)
				}
			}
		}
	}
	return s.EffectiveUploadTransportMode(ctx)
}

// RecordRelayVerifiedDigest stores the inline SHA-256 and byte length computed while streaming a
// single-shot relay PUT to object storage so CompleteUploadSession can avoid re-downloading it.
func (s *Store) RecordRelayVerifiedDigest(ctx context.Context, uploadID, digest string, sizeBytes int64) error {
	uploadID = strings.TrimSpace(uploadID)
	norm, ok := blobs.NormalizeSHA256(digest)
	if uploadID == "" || !ok || sizeBytes < 0 {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(UploadSessionsCollection).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("uploadId", uploadID), datastore.Eq("status", "open")),
		datastore.NewUpdate().Set("verifiedSha256", norm).Set("verifiedSizeBytes", sizeBytes),
	)
	return err
}

// VerifyRelayUploadToken verifies a driver-agnostic HMAC-signed same-origin upload relay token.
func (s *Store) VerifyRelayUploadToken(token string, now time.Time) (api.RelayUploadClaims, error) {
	if s == nil || s.signer == nil {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	return s.signer.VerifyRelayUpload(token, now)
}

// IssueRelayUploadGrant mints a same-origin streaming relay grant for an open upload session
// (partNumber == 0 for single-shot uploads; partNumber >= 1 for multipart chunks).
func (s *Store) IssueRelayUploadGrant(ctx context.Context, accountID, uploadID string, partNumber int32, now int64) (api.PresignedGrant, error) {
	if s == nil || s.signer == nil {
		return api.PresignedGrant{}, api.ErrUnavailable
	}
	st, err := s.store()
	if err != nil {
		return api.PresignedGrant{}, err
	}
	var doc uploadSessionDoc
	found, err := st.Collection(UploadSessionsCollection).FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.PresignedGrant{}, err
	}
	if !found {
		return api.PresignedGrant{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.PresignedGrant{}, api.ErrOwnershipMismatch
	}
	if doc.Status != "open" || doc.ExpiresAt <= now {
		return api.PresignedGrant{}, api.ErrSessionClosed
	}
	nowTime := time.UnixMilli(now).UTC()
	if partNumber > 0 {
		if doc.Mode != api.UploadModeMultipart || partNumber > 10000 {
			return api.PresignedGrant{}, api.ErrInvalidInput
		}
		return s.signer.SignRelayUpload(api.RelayUploadClaims{
			Action:           api.RelayActionPart,
			UploadID:         doc.UploadID,
			StoreID:          doc.StoreID,
			Key:              doc.StagingKey,
			ProviderUploadID: doc.ProviderUploadID,
			PartNumber:       partNumber,
			ContentType:      doc.MIMEType,
			MaxBytes:         computeRelayPartMaxBytes(doc.ExpectedSizeBytes, s.effectiveMaxFileBytes(ctx)),
		}, s.effectivePartURLTTL(ctx), nowTime)
	}
	if doc.Mode != api.UploadModeSingle {
		return api.PresignedGrant{}, api.ErrInvalidInput
	}
	maxBytes := doc.ExpectedSizeBytes
	if maxBytes <= 0 {
		maxBytes = s.effectiveMaxFileBytes(ctx)
	}
	return s.signer.SignRelayUpload(api.RelayUploadClaims{
		Action:      api.RelayActionPut,
		UploadID:    doc.UploadID,
		StoreID:     doc.StoreID,
		Key:         doc.StagingKey,
		ContentType: doc.MIMEType,
		MaxBytes:    maxBytes,
	}, s.effectiveUploadTTL(ctx), nowTime)
}

func (s *Store) effectiveUploadTTL(ctx context.Context) time.Duration {
	q := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes)
	if q.UploadSessionTTLSeconds > 0 {
		return time.Duration(q.UploadSessionTTLSeconds) * time.Second
	}
	return defaultUploadTTL
}

func (s *Store) effectivePartURLTTL(ctx context.Context) time.Duration {
	q := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes)
	if q.PartURLTTLSeconds > 0 {
		return time.Duration(q.PartURLTTLSeconds) * time.Second
	}
	return defaultPartURLTTL
}

func (s *Store) StatBlobs(ctx context.Context, hashes []string) (map[string]api.BlobInfo, error) {
	out := make(map[string]api.BlobInfo, len(hashes))
	uniq := make([]string, 0, len(hashes))
	for _, raw := range hashes {
		h, ok := blobs.NormalizeSHA256(raw)
		if !ok {
			continue
		}
		if !slices.Contains(uniq, h) {
			uniq = append(uniq, h)
		}
	}
	if len(uniq) == 0 {
		return out, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[blobDoc](ctx, st.Collection(BlobsCollection), datastore.In("sha256", uniq...), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	primaryID := s.primaryStoreID()
	var placementsByHash map[string][]string
	if len(docs) > 0 {
		foundHashes := make([]string, 0, len(docs))
		for _, d := range docs {
			if d.Status != "gc_deleting" && d.Status != "quarantined" {
				foundHashes = append(foundHashes, d.SHA256)
			}
		}
		if len(foundHashes) > 0 {
			if pDocs, pErr := datastore.FindAll[placementDoc](ctx, st.Collection(PlacementsCollection), datastore.And(datastore.In("sha256", foundHashes...), datastore.In("status", "present", "ready")), datastore.WithPrimaryRead()); pErr == nil && len(pDocs) > 0 {
				placementsByHash = make(map[string][]string, len(foundHashes))
				for _, pd := range pDocs {
					sid := strings.TrimSpace(pd.StoreID)
					if sid == "" {
						continue
					}
					if !slices.Contains(placementsByHash[pd.SHA256], sid) {
						placementsByHash[pd.SHA256] = append(placementsByHash[pd.SHA256], sid)
					}
				}
			}
		}
	}
	candidates := make([]blobDoc, 0, len(docs))
	for _, d := range docs {
		if d.Status == "gc_deleting" || d.Status == "quarantined" {
			continue
		}
		candidates = append(candidates, d)
	}
	if len(candidates) == 0 {
		return out, nil
	}
	objStore, oErr := s.objectStore()
	if oErr != nil || objStore == nil {
		// If object storage is currently unreachable, avoid claiming false instant-dedup hits.
		return out, nil
	}
	// Verify physical object existence before advertising dedup hits so lost/migrated objects self-heal.
	present := make([]bool, len(candidates))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, d := range candidates {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return nil, ctx.Err()
		}
		wg.Add(1)
		go func(idx int, doc blobDoc) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, hErr := objStore.HeadObject(ctx, doc.ObjectKey); hErr == nil {
				present[idx] = true
				return
			} else {
				// Fall back to alternate pools recorded in blob_placements (e.g. after tier rebalance).
				if s.blobRouter != nil {
					for _, altID := range placementsByHash[doc.SHA256] {
						if altID == primaryID {
							continue
						}
						if alt, ok := s.blobRouter.StoreByID(altID); ok && alt != nil {
							if _, altErr := alt.HeadObject(ctx, doc.ObjectKey); altErr == nil {
								present[idx] = true
								return
							}
						}
					}
				}
				if errors.Is(hErr, objectstore.ErrNotFound) {
					s.logWarn(ctx, "ghost blob detected during batch dedup check; forcing re-upload",
						"sha256", doc.SHA256, "objectKey", doc.ObjectKey, "driver", objStore.DriverName(), "primaryStoreId", primaryID)
				} else {
					s.logWarn(ctx, "dedup physical verification failed on primary and alternate pools",
						"sha256", doc.SHA256, "objectKey", doc.ObjectKey, "err", hErr)
				}
			}
		}(i, d)
	}
	wg.Wait()
	for i, d := range candidates {
		if present[i] {
			out[d.SHA256] = toBlobInfo(d)
		}
	}
	return out, nil
}

func (s *Store) GetBlob(ctx context.Context, hash string) (api.BlobInfo, bool, error) {
	norm, ok := blobs.NormalizeSHA256(hash)
	if !ok {
		return api.BlobInfo{}, false, api.ErrInvalidHash
	}
	st, err := s.store()
	if err != nil {
		return api.BlobInfo{}, false, err
	}
	var d blobDoc
	found, err := st.Collection(BlobsCollection).FindOne(ctx, datastore.Eq("sha256", norm), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.BlobInfo{}, false, err
	}
	if !found || d.Status == "gc_deleting" || d.Status == "quarantined" {
		return api.BlobInfo{}, false, nil
	}
	return toBlobInfo(d), true, nil
}

// resurrectExistingBlob transitions an existing ready/gc_pending blob back to ready
// for deduplication fast paths that skip PutObject. Returns found=false if a concurrent
// GC sweep has already claimed the blob as gc_deleting or removed it.
func (s *Store) resurrectExistingBlob(ctx context.Context, hash string, now int64) (api.BlobInfo, bool, error) {
	st, err := s.store()
	if err != nil {
		return api.BlobInfo{}, false, err
	}
	upd := datastore.NewUpdate().
		Set("status", "ready").
		Set("updatedAt", now).
		Unset("gcMarkedAt")
	var updated blobDoc
	found, err := st.Collection(BlobsCollection).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("sha256", hash), datastore.Ne("status", "gc_deleting"), datastore.Ne("status", "quarantined")),
		upd,
		&updated,
		datastore.WithFAUUpsert(false),
		datastore.WithReturnAfter(true),
	)
	if err != nil || !found {
		return api.BlobInfo{}, false, err
	}
	return toBlobInfo(updated), true, nil
}

func (s *Store) upsertReadyBlob(ctx context.Context, hash, key string, size int64, mimeType, actorID string, now int64) (api.BlobInfo, error) {
	return s.upsertReadyBlobOnStore(ctx, hash, key, size, mimeType, actorID, s.primaryStoreID(), now)
}

func (s *Store) upsertReadyBlobOnStore(ctx context.Context, hash, key string, size int64, mimeType, actorID, storeID string, now int64) (api.BlobInfo, error) {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	st, err := s.store()
	if err != nil {
		return api.BlobInfo{}, err
	}
	upd := datastore.NewUpdate().
		Set("status", "ready").
		Set("updatedAt", now).
		Unset("gcMarkedAt").
		SetOnInsert("sha256", hash).
		SetOnInsert("objectKey", key).
		SetOnInsert("sizeBytes", size).
		SetOnInsert("mimeType", mimeType).
		SetOnInsert("createdBy", actorID).
		SetOnInsert("createdAt", now)
	var updated blobDoc
	_, err = st.Collection(BlobsCollection).FindOneAndUpdate(
		ctx,
		datastore.Eq("sha256", hash),
		upd,
		&updated,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if errors.Is(err, datastore.ErrDuplicateKey) {
		// Concurrent upsert on the same sha256 unique key: retry as an update against the winner.
		_, err = st.Collection(BlobsCollection).FindOneAndUpdate(
			ctx,
			datastore.Eq("sha256", hash),
			datastore.NewUpdate().Set("status", "ready").Set("updatedAt", now).Unset("gcMarkedAt"),
			&updated,
			datastore.WithFAUUpsert(false),
			datastore.WithReturnAfter(true),
		)
	}
	if err != nil {
		return api.BlobInfo{}, err
	}
	pid := strings.TrimSpace(storeID)
	if pid == "" {
		pid = s.primaryStoreID()
	}
	if pid != "" {
		// Best-effort location ledger recording; object bytes and storage_blobs metadata are already durable.
		_ = s.RecordPlacement(ctx, updated.SHA256, pid, updated.SizeBytes, now)
	}
	return toBlobInfo(updated), nil
}

func (s *Store) PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (api.BlobInfo, error) {
	if int64(len(data)) > s.effectiveMaxFileBytes(ctx) {
		return api.BlobInfo{}, api.ErrSizeExceeded
	}
	objects, err := s.objectStore()
	if err != nil {
		return api.BlobInfo{}, err
	}
	hash := blobs.DigestBytes(data)
	key := blobs.ObjectKeyForHash(hash)
	// For large payloads (> 64KB), check deduplication before streaming bytes to object storage.
	// For small inline text edits, skip the speculative miss RTT and write idempotently.
	if len(data) > 64*1024 {
		if existing, found, err := s.resurrectExistingBlob(ctx, hash, now); err == nil && found {
			return existing, nil
		}
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if s.gates != nil && s.gates.HasGates() {
		verdict, gErr := s.gates.Evaluate(ctx, ingestion.Input{
			AccountID: actorID,
			SHA256:    hash,
			SizeBytes: int64(len(data)),
			MIMEType:  mimeType,
			Data:      data,
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(data)), nil
			},
		})
		if gErr != nil || verdict.Action == ingestion.ActionBlock {
			return api.BlobInfo{}, api.ErrIngestionBlocked
		}
		if verdict.Action == ingestion.ActionQuarantine {
			if _, pErr := objects.PutObject(ctx, objectstore.PutInput{
				Key:         key,
				Body:        bytes.NewReader(data),
				Size:        int64(len(data)),
				ContentType: mimeType,
			}); pErr == nil {
				_ = s.upsertQuarantinedBlob(ctx, hash, key, int64(len(data)), mimeType, actorID, verdict.Reason, now)
			}
			return api.BlobInfo{}, api.ErrQuarantined
		}
	}
	var putOut objectstore.ObjectInfo
	var lastPutErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return api.BlobInfo{}, ctx.Err()
		}
		attemptCtx := ctx
		var cancel context.CancelFunc
		if len(data) <= 8<<20 {
			attemptCtx, cancel = context.WithTimeout(ctx, smallObjectWriteAttemptTimeout)
		}
		var pErr error
		putOut, pErr = objects.PutObject(attemptCtx, objectstore.PutInput{
			Key:         key,
			Body:        bytes.NewReader(data),
			Size:        int64(len(data)),
			ContentType: mimeType,
		})
		if cancel != nil {
			cancel()
		}
		if pErr == nil {
			lastPutErr = nil
			break
		}
		lastPutErr = pErr
		if attempt == 0 && ctx.Err() == nil && isTransientBlobWriteError(pErr) {
			continue
		}
		break
	}
	if lastPutErr != nil {
		return api.BlobInfo{}, lastPutErr
	}
	// Warm the bounded CAS read cache on write-through for remote object stores so immediately
	// re-opening or switching back to the freshly saved document serves from memory without an S3 RTT.
	if objects.DriverName() != "local" && strings.HasPrefix(key, "blobs/") {
		if cache := s.activeCASCache(ctx); cache != nil {
			cache.Set(key, blobs.CachedObject{
				Data:        bytes.Clone(data),
				ContentType: mimeType,
				ETag:        putOut.ETag,
			})
		}
	}
	return s.upsertReadyBlob(ctx, hash, key, int64(len(data)), mimeType, actorID, now)
}

func (s *Store) getObjectWithPlacementFallback(ctx context.Context, hash string, in objectstore.GetInput) (objectstore.GetOutput, error) {
	objects, err := s.objectStore()
	if err != nil {
		return objectstore.GetOutput{}, err
	}
	out, err := objects.GetObject(ctx, in)
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, objectstore.ErrNotFound) || s.blobRouter == nil {
		return objectstore.GetOutput{}, err
	}
	primaryID := s.primaryStoreID()
	for _, altID := range s.ResolvePlacementStoreIDs(ctx, hash) {
		if altID == primaryID {
			continue
		}
		alt, ok := s.blobRouter.StoreByID(altID)
		if !ok || alt == nil {
			continue
		}
		altOut, altErr := alt.GetObject(ctx, in)
		if altErr == nil {
			return altOut, nil
		}
		if !errors.Is(altErr, objectstore.ErrNotFound) {
			return objectstore.GetOutput{}, altErr
		}
	}
	return objectstore.GetOutput{}, objectstore.ErrNotFound
}

func (s *Store) headObjectWithPlacementFallback(ctx context.Context, objects objectstore.Store, hash, key string) error {
	_, err := objects.HeadObject(ctx, key)
	if err == nil {
		return nil
	}
	if !errors.Is(err, objectstore.ErrNotFound) || s.blobRouter == nil {
		return err
	}
	primaryID := s.primaryStoreID()
	for _, altID := range s.ResolvePlacementStoreIDs(ctx, hash) {
		if altID == primaryID {
			continue
		}
		alt, ok := s.blobRouter.StoreByID(altID)
		if !ok || alt == nil {
			continue
		}
		if _, altErr := alt.HeadObject(ctx, key); altErr == nil {
			return nil
		}
	}
	return err
}

func (s *Store) ReadBounded(ctx context.Context, hash string, maxBytes int64) ([]byte, api.BlobInfo, error) {
	info, found, err := s.GetBlob(ctx, hash)
	if err != nil {
		return nil, api.BlobInfo{}, err
	}
	if !found {
		return nil, api.BlobInfo{}, api.ErrNotFound
	}
	if maxBytes > 0 && info.SizeBytes > maxBytes {
		return nil, info, api.ErrContentTooLarge
	}
	objects, err := s.objectStore()
	if err != nil {
		return nil, api.BlobInfo{}, err
	}
	if cached, hit, cErr := s.GetCachedObject(ctx, objects, info.ObjectKey); cErr == nil && hit {
		if maxBytes > 0 && int64(len(cached.Data)) > maxBytes {
			return nil, info, api.ErrContentTooLarge
		}
		return cached.Data, info, nil
	} else if cErr != nil && !errors.Is(cErr, objectstore.ErrNotFound) {
		return nil, api.BlobInfo{}, cErr
	}
	limit := maxBytes
	if limit <= 0 {
		limit = 8 << 20
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, api.BlobInfo{}, ctx.Err()
		}
		attemptCtx, cancel := context.WithTimeout(ctx, smallObjectReadAttemptTimeout)
		out, err := s.getObjectWithPlacementFallback(attemptCtx, info.SHA256, objectstore.GetInput{Key: info.ObjectKey})
		if err != nil {
			cancel()
			if errors.Is(err, objectstore.ErrNotFound) {
				return nil, api.BlobInfo{}, api.ErrNotFound
			}
			lastErr = err
			if attempt == 0 && ctx.Err() == nil && isTransientBlobReadError(err) {
				continue
			}
			return nil, api.BlobInfo{}, err
		}
		data, err := io.ReadAll(io.LimitReader(out.Body, limit+1))
		_ = out.Body.Close()
		cancel()
		if err != nil {
			lastErr = err
			if attempt == 0 && ctx.Err() == nil && isTransientBlobReadError(err) {
				continue
			}
			return nil, api.BlobInfo{}, err
		}
		if int64(len(data)) > limit {
			return nil, info, api.ErrContentTooLarge
		}
		return data, info, nil
	}
	return nil, api.BlobInfo{}, lastErr
}

// OpenBlob opens a direct streaming reader over the blob's underlying object storage entry
// with zero full-file memory buffering (implements api.BlobOpener).
func (s *Store) OpenBlob(ctx context.Context, hash string) (io.ReadCloser, api.BlobInfo, error) {
	return s.OpenBlobRange(ctx, hash, 0, 0)
}

// OpenBlobRange opens a direct streaming reader over a byte range [offset, offset+length)
// of the blob's underlying object storage entry (length <= 0 reads to EOF; implements api.BlobRangeOpener).
func (s *Store) OpenBlobRange(ctx context.Context, hash string, offset, length int64) (io.ReadCloser, api.BlobInfo, error) {
	info, found, err := s.GetBlob(ctx, hash)
	if err != nil {
		return nil, api.BlobInfo{}, err
	}
	if !found {
		return nil, api.BlobInfo{}, api.ErrNotFound
	}
	in := objectstore.GetInput{Key: info.ObjectKey}
	if offset > 0 || length > 0 {
		sVal := offset
		in.Start = &sVal
		if length > 0 {
			eVal := offset + length - 1
			in.End = &eVal
		}
	}
	out, err := s.getObjectWithPlacementFallback(ctx, info.SHA256, in)
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return nil, api.BlobInfo{}, api.ErrNotFound
		}
		return nil, api.BlobInfo{}, err
	}
	return out.Body, info, nil
}

func (s *Store) CreateUploadSession(ctx context.Context, in api.CreateUploadInput) (api.UploadSessionOut, error) {
	return s.CreateUploadSessionWithFilename(ctx, in, "")
}

func (s *Store) CreateUploadSessionWithFilename(ctx context.Context, in api.CreateUploadInput, filename string) (api.UploadSessionOut, error) {
	objects, err := s.objectStore()
	if err != nil {
		return api.UploadSessionOut{}, err
	}
	if in.SizeBytes < 0 || in.SizeBytes > s.effectiveMaxFileBytes(ctx) {
		return api.UploadSessionOut{}, api.ErrSizeExceeded
	}
	var expectedHash string
	if strings.TrimSpace(in.ExpectedSHA256) != "" {
		norm, ok := blobs.NormalizeSHA256(in.ExpectedSHA256)
		if !ok {
			return api.UploadSessionOut{}, api.ErrInvalidHash
		}
		expectedHash = norm
		// Instant dedup check guarded against concurrent GC deletion and missing physical objects.
		if existing, found, err := s.resurrectExistingBlob(ctx, expectedHash, in.Now); err == nil && found && existing.SizeBytes == in.SizeBytes {
			if headErr := s.headObjectWithPlacementFallback(ctx, objects, existing.SHA256, existing.ObjectKey); headErr == nil {
				return api.UploadSessionOut{
					AlreadyExists: true,
					Blob:          &existing,
				}, nil
			} else {
				s.logWarn(ctx, "ghost blob detected during upload dedup; opening upload session to self-heal",
					"sha256", existing.SHA256, "objectKey", existing.ObjectKey, "driver", objects.DriverName(), "err", headErr)
			}
		}
	}
	// Zero-byte file fast path: directly commit empty blob without upload roundtrip.
	if in.SizeBytes == 0 {
		info, err := s.PutBytes(ctx, nil, in.MIMEType, in.AccountID, in.Now)
		if err != nil {
			return api.UploadSessionOut{}, err
		}
		return api.UploadSessionOut{
			AlreadyExists: true,
			Blob:          &info,
		}, nil
	}
	st, err := s.store()
	if err != nil {
		return api.UploadSessionOut{}, err
	}
	uploadID, err := blobs.NewUploadID(time.UnixMilli(in.Now))
	if err != nil {
		return api.UploadSessionOut{}, err
	}
	stagingKey := blobs.StagingKeyForUpload(uploadID)
	mimeType := strings.TrimSpace(in.MIMEType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	uploadTTL := s.effectiveUploadTTL(ctx)
	expiresAt := in.Now + uploadTTL.Milliseconds()
	mode := api.UploadModeSingle
	if in.Multipart {
		mode = api.UploadModeMultipart
	}

	pinnedStoreID := s.primaryStoreID()
	uploadMode := s.effectiveUploadMode(ctx, objects)
	var providerUploadID string
	var uploadGrant *api.PresignedGrant
	if in.Multipart {
		initOut, err := objects.InitMultipart(ctx, stagingKey, mimeType)
		if err != nil {
			return api.UploadSessionOut{}, err
		}
		providerUploadID = initOut.UploadID
	} else {
		if uploadMode == blobs.UploadTransportProxy && strings.EqualFold(objects.DriverName(), "s3") && s.signer != nil {
			g, err := s.signer.SignRelayUpload(api.RelayUploadClaims{
				Action:      api.RelayActionPut,
				UploadID:    uploadID,
				StoreID:     pinnedStoreID,
				Key:         stagingKey,
				ContentType: mimeType,
				MaxBytes:    in.SizeBytes,
			}, uploadTTL, time.UnixMilli(in.Now).UTC())
			if err != nil {
				return api.UploadSessionOut{}, err
			}
			uploadGrant = &g
		} else {
			grant, err := objects.PresignPut(ctx, objectstore.PresignInput{
				Key:         stagingKey,
				Expires:     uploadTTL,
				ContentType: mimeType,
				MaxBytes:    in.SizeBytes,
			})
			if err != nil {
				return api.UploadSessionOut{}, err
			}
			if uploadMode == blobs.UploadTransportProxy && isExternalGrantURL(grant.URL) && s.signer != nil {
				g, signErr := s.signer.SignRelayUpload(api.RelayUploadClaims{
					Action:      api.RelayActionPut,
					UploadID:    uploadID,
					StoreID:     pinnedStoreID,
					Key:         stagingKey,
					ContentType: mimeType,
					MaxBytes:    in.SizeBytes,
				}, uploadTTL, time.UnixMilli(in.Now).UTC())
				if signErr != nil {
					return api.UploadSessionOut{}, signErr
				}
				uploadGrant = &g
			} else {
				uploadGrant = &api.PresignedGrant{
					URL:       grant.URL,
					Method:    grant.Method,
					Headers:   grant.Headers,
					ExpiresAt: grant.ExpiresAt.UTC().UnixMilli(),
				}
			}
		}
	}

	doc := uploadSessionDoc{
		UploadID:          uploadID,
		AccountID:         in.AccountID,
		StoreID:           pinnedStoreID,
		Filename:          strings.TrimSpace(filename),
		ExpectedSHA256:    expectedHash,
		ExpectedSizeBytes: in.SizeBytes,
		MIMEType:          mimeType,
		Mode:              mode,
		ProviderUploadID:  providerUploadID,
		StagingKey:        stagingKey,
		Status:            "open",
		CreatedAt:         in.Now,
		ExpiresAt:         expiresAt,
	}
	if err := st.Collection(UploadSessionsCollection).Insert(ctx, doc); err != nil {
		if in.Multipart && providerUploadID != "" {
			_ = objects.AbortMultipart(ctx, stagingKey, providerUploadID)
		}
		return api.UploadSessionOut{}, err
	}
	return api.UploadSessionOut{
		AlreadyExists: false,
		UploadID:      uploadID,
		Mode:          mode,
		UploadGrant:   uploadGrant,
		ExpiresAt:     expiresAt,
	}, nil
}

func (s *Store) PresignUploadPart(ctx context.Context, accountID, uploadID string, partNumber int32, now int64) (api.PresignedGrant, error) {
	if partNumber < 1 || partNumber > 10000 {
		return api.PresignedGrant{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.PresignedGrant{}, err
	}
	var doc uploadSessionDoc
	found, err := st.Collection(UploadSessionsCollection).FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.PresignedGrant{}, err
	}
	if !found {
		return api.PresignedGrant{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.PresignedGrant{}, api.ErrOwnershipMismatch
	}
	if doc.Status != "open" || doc.ExpiresAt <= now || doc.Mode != api.UploadModeMultipart {
		return api.PresignedGrant{}, api.ErrSessionClosed
	}
	objects, err := s.objectStoreForSession(doc.StoreID)
	if err != nil {
		return api.PresignedGrant{}, err
	}
	partTTL := s.effectivePartURLTTL(ctx)
	uploadMode := s.effectiveUploadMode(ctx, objects)
	if uploadMode == blobs.UploadTransportProxy && strings.EqualFold(objects.DriverName(), "s3") && s.signer != nil {
		return s.signer.SignRelayUpload(api.RelayUploadClaims{
			Action:           api.RelayActionPart,
			UploadID:         doc.UploadID,
			StoreID:          doc.StoreID,
			Key:              doc.StagingKey,
			ProviderUploadID: doc.ProviderUploadID,
			PartNumber:       partNumber,
			ContentType:      doc.MIMEType,
			MaxBytes:         computeRelayPartMaxBytes(doc.ExpectedSizeBytes, s.effectiveMaxFileBytes(ctx)),
		}, partTTL, time.UnixMilli(now).UTC())
	}
	grant, err := objects.PresignUploadPart(ctx, doc.StagingKey, doc.ProviderUploadID, partNumber, partTTL)
	if err != nil {
		return api.PresignedGrant{}, err
	}
	if uploadMode == blobs.UploadTransportProxy && isExternalGrantURL(grant.URL) && s.signer != nil {
		return s.signer.SignRelayUpload(api.RelayUploadClaims{
			Action:           api.RelayActionPart,
			UploadID:         doc.UploadID,
			StoreID:          doc.StoreID,
			Key:              doc.StagingKey,
			ProviderUploadID: doc.ProviderUploadID,
			PartNumber:       partNumber,
			ContentType:      doc.MIMEType,
			MaxBytes:         computeRelayPartMaxBytes(doc.ExpectedSizeBytes, s.effectiveMaxFileBytes(ctx)),
		}, partTTL, time.UnixMilli(now).UTC())
	}
	return api.PresignedGrant{
		URL:       grant.URL,
		Method:    grant.Method,
		Headers:   grant.Headers,
		ExpiresAt: grant.ExpiresAt.UTC().UnixMilli(),
	}, nil
}

func (s *Store) GetUploadSession(ctx context.Context, accountID, uploadID string, now int64) (api.UploadSessionStatus, error) {
	st, err := s.store()
	if err != nil {
		return api.UploadSessionStatus{}, err
	}
	var doc uploadSessionDoc
	found, err := st.Collection(UploadSessionsCollection).FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.UploadSessionStatus{}, err
	}
	if !found {
		return api.UploadSessionStatus{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.UploadSessionStatus{}, api.ErrOwnershipMismatch
	}
	status := doc.Status
	if status == "open" && doc.ExpiresAt <= now {
		status = "expired"
	}
	parts := make([]api.CompletedPart, 0, len(doc.UploadedParts))
	for _, p := range doc.UploadedParts {
		parts = append(parts, api.CompletedPart{PartNumber: p.PartNumber, ETag: p.ETag})
	}
	slices.SortFunc(parts, func(a, b api.CompletedPart) int {
		if a.PartNumber < b.PartNumber {
			return -1
		}
		if a.PartNumber > b.PartNumber {
			return 1
		}
		return 0
	})
	return api.UploadSessionStatus{
		UploadID:          doc.UploadID,
		ExpectedSHA256:    doc.ExpectedSHA256,
		ExpectedSizeBytes: doc.ExpectedSizeBytes,
		MIMEType:          doc.MIMEType,
		Mode:              doc.Mode,
		Status:            status,
		UploadedParts:     parts,
		CreatedAt:         doc.CreatedAt,
		ExpiresAt:         doc.ExpiresAt,
	}, nil
}

func (s *Store) AckUploadPart(ctx context.Context, accountID, uploadID string, partNumber int32, etag string, now int64) error {
	etag = strings.TrimSpace(etag)
	if partNumber < 1 || partNumber > 10000 || etag == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		col := st.Collection(UploadSessionsCollection)
		if err := col.LockForUpdate(txCtx, datastore.Eq("uploadId", uploadID)); err != nil {
			return err
		}
		var doc uploadSessionDoc
		found, err := col.FindOne(txCtx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		if doc.AccountID != accountID {
			return api.ErrOwnershipMismatch
		}
		if doc.Status != "open" || doc.ExpiresAt <= now || doc.Mode != api.UploadModeMultipart {
			return api.ErrSessionClosed
		}
		parts := make([]completedPartDoc, 0, len(doc.UploadedParts)+1)
		replaced := false
		for _, p := range doc.UploadedParts {
			if p.PartNumber == partNumber {
				parts = append(parts, completedPartDoc{PartNumber: partNumber, ETag: etag})
				replaced = true
			} else {
				parts = append(parts, p)
			}
		}
		if !replaced {
			parts = append(parts, completedPartDoc{PartNumber: partNumber, ETag: etag})
		}
		_, err = col.UpdateOne(txCtx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("uploadedParts", parts))
		return err
	})
}

func (s *Store) CompleteUploadSession(ctx context.Context, accountID, uploadID string, parts []api.CompletedPart, now int64) (api.BlobInfo, error) {
	st, err := s.store()
	if err != nil {
		return api.BlobInfo{}, err
	}
	sessionsCol := st.Collection(UploadSessionsCollection)
	var doc uploadSessionDoc
	found, err := sessionsCol.FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.BlobInfo{}, err
	}
	if !found {
		return api.BlobInfo{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.BlobInfo{}, api.ErrOwnershipMismatch
	}
	if doc.Status != "open" || doc.ExpiresAt <= now {
		return api.BlobInfo{}, api.ErrSessionClosed
	}
	// Atomically claim the session ("open" -> "completing") so concurrent retries cannot race
	// on CompleteMultipart, MoveObject, or staging cleanup.
	claimed, claimErr := sessionsCol.FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("uploadId", uploadID),
			datastore.Eq("accountId", accountID),
			datastore.Eq("status", "open"),
		),
		datastore.NewUpdate().Set("status", "completing"),
		&doc,
		datastore.WithReturnAfter(true),
	)
	if claimErr != nil {
		return api.BlobInfo{}, claimErr
	}
	if !claimed {
		return api.BlobInfo{}, api.ErrSessionClosed
	}
	reopenOnFailure := true
	defer func() {
		if reopenOnFailure {
			_, _ = sessionsCol.UpdateOne(
				context.WithoutCancel(ctx),
				datastore.And(datastore.Eq("uploadId", uploadID), datastore.Eq("status", "completing")),
				datastore.NewUpdate().Set("status", "open"),
			)
		}
	}()
	objects, err := s.objectStoreForSession(doc.StoreID)
	if err != nil {
		return api.BlobInfo{}, err
	}
	var (
		assembledInfo objectstore.ObjectInfo
		hasAssembled  bool
	)
	if doc.Mode == api.UploadModeMultipart {
		osParts := make([]objectstore.CompletedPart, 0, len(parts))
		for _, p := range parts {
			osParts = append(osParts, objectstore.CompletedPart{PartNumber: p.PartNumber, ETag: p.ETag})
		}
		info, mpErr := objects.CompleteMultipart(ctx, doc.StagingKey, doc.ProviderUploadID, osParts)
		if mpErr != nil {
			s.logWarn(ctx, "multipart upload completion failed",
				"uploadId", uploadID, "driver", objects.DriverName(), "storeId", doc.StoreID,
				"parts", len(osParts), "expectedSize", doc.ExpectedSizeBytes, "err", mpErr)
			return api.BlobInfo{}, mpErr
		}
		assembledInfo = info
		hasAssembled = true
	} else {
		if hi, hErr := objects.HeadObject(ctx, doc.StagingKey); hErr == nil {
			assembledInfo = hi
			hasAssembled = true
		}
	}

	var (
		actualHash string
		n          int64
	)
	// Fast path 1: driver already computed full plaintext SHA-256 during write/assembly (e.g. localdriver).
	// Fast path 2: single-shot relay PUT computed SHA-256 inline via TeeReader and persisted VerifiedSHA256,
	// avoiding re-downloading the entire S3 object on completion.
	if hasAssembled && assembledInfo.SHA256 != "" && assembledInfo.Size >= 0 {
		actualHash = assembledInfo.SHA256
		n = assembledInfo.Size
	} else if doc.Mode == api.UploadModeSingle && doc.VerifiedSHA256 != "" && doc.VerifiedSizeBytes >= 0 && (!hasAssembled || assembledInfo.Size == doc.VerifiedSizeBytes) {
		actualHash = doc.VerifiedSHA256
		n = doc.VerifiedSizeBytes
	} else {
		// Stream the staging object to verify exact size & SHA-256 hash.
		obj, err := objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
		if err != nil {
			if errors.Is(err, objectstore.ErrNotFound) {
				return api.BlobInfo{}, api.ErrNotFound
			}
			s.logWarn(ctx, "failed to read staged upload for SHA-256 verification",
				"uploadId", uploadID, "driver", objects.DriverName(), "storeId", doc.StoreID,
				"stagingKey", doc.StagingKey, "err", err)
			return api.BlobInfo{}, err
		}
		hasher := sha256.New()
		var copyErr error
		n, copyErr = io.Copy(hasher, obj.Body)
		_ = obj.Body.Close() // best-effort release after read completes or aborts
		if copyErr != nil {
			s.logWarn(ctx, "failed while hashing staged upload stream",
				"uploadId", uploadID, "driver", objects.DriverName(), "storeId", doc.StoreID,
				"bytesRead", n, "expectedSize", doc.ExpectedSizeBytes, "err", copyErr)
			return api.BlobInfo{}, copyErr
		}
		actualHash = hex.EncodeToString(hasher.Sum(nil))
	}
	if n > s.effectiveMaxFileBytes(ctx) {
		_ = objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrSizeExceeded
	}
	if (doc.ExpectedSizeBytes > 0 && n != doc.ExpectedSizeBytes) || (doc.ExpectedSHA256 != "" && actualHash != doc.ExpectedSHA256) {
		_ = objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrHashMismatch
	}

	quarantineReason := ""
	if s.gates != nil && s.gates.HasGates() {
		verdict, gErr := s.gates.Evaluate(ctx, ingestion.Input{
			AccountID: doc.AccountID,
			Filename:  doc.Filename,
			SHA256:    actualHash,
			SizeBytes: n,
			MIMEType:  doc.MIMEType,
			Open: func() (io.ReadCloser, error) {
				o, oErr := objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
				if oErr != nil {
					return nil, oErr
				}
				return o.Body, nil
			},
		})
		if gErr != nil || verdict.Action == ingestion.ActionBlock {
			_ = objects.DeleteObject(ctx, doc.StagingKey)
			_, _ = sessionsCol.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("status", "aborted"))
			return api.BlobInfo{}, api.ErrIngestionBlocked
		}
		if verdict.Action == ingestion.ActionQuarantine {
			quarantineReason = verdict.Reason
			if quarantineReason == "" {
				quarantineReason = "quarantined by security scanner"
			}
		}
	}

	finalKey := blobs.ObjectKeyForHash(actualHash)
	movedStaging := false
	// Promote staging object to immutable CAS key if not already present.
	// Prefer O(1) atomic MoveObject (local unencrypted), then intra-store server-side CopyObject.
	if _, headErr := objects.HeadObject(ctx, finalKey); headErr != nil {
		promoted := false
		if mv, ok := objectstore.AsMover(objects); ok {
			if _, mvErr := mv.MoveObject(ctx, doc.StagingKey, finalKey, doc.MIMEType); mvErr == nil {
				promoted = true
				movedStaging = true
			} else if !errors.Is(mvErr, objectstore.ErrMoveUnsupported) {
				s.logWarn(ctx, "atomic MoveObject failed during upload promotion; falling back to copy",
					"uploadId", uploadID, "driver", objects.DriverName(), "stagingKey", doc.StagingKey, "finalKey", finalKey, "err", mvErr)
			}
		}
		if !promoted {
			if cp, ok := objectstore.AsCopier(objects); ok {
				if _, cpErr := cp.CopyObject(ctx, doc.StagingKey, finalKey, doc.MIMEType); cpErr == nil {
					promoted = true
				} else {
					s.logWarn(ctx, "server-side CopyObject failed during upload promotion; falling back to stream put",
						"uploadId", uploadID, "driver", objects.DriverName(), "stagingKey", doc.StagingKey, "finalKey", finalKey, "err", cpErr)
				}
			}
		}
		if !promoted {
			stageRead, readErr := objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
			if readErr != nil {
				s.logWarn(ctx, "failed to open staging object for fallback CAS copy",
					"uploadId", uploadID, "driver", objects.DriverName(), "stagingKey", doc.StagingKey, "err", readErr)
				return api.BlobInfo{}, readErr
			}
			_, putErr := objects.PutObject(ctx, objectstore.PutInput{
				Key:         finalKey,
				Body:        stageRead.Body,
				Size:        n,
				ContentType: doc.MIMEType,
			})
			_ = stageRead.Body.Close() // best-effort release after read completes or aborts
			if putErr != nil {
				s.logWarn(ctx, "failed to write final CAS object during upload completion",
					"uploadId", uploadID, "driver", objects.DriverName(), "finalKey", finalKey, "sizeBytes", n, "err", putErr)
				return api.BlobInfo{}, putErr
			}
		}
	}
	if !movedStaging {
		_ = objects.DeleteObject(ctx, doc.StagingKey)
	}

	if quarantineReason != "" {
		if qErr := s.upsertQuarantinedBlob(ctx, actualHash, finalKey, n, doc.MIMEType, doc.AccountID, quarantineReason, now); qErr != nil {
			return api.BlobInfo{}, qErr
		}
		reopenOnFailure = false
		if _, uErr := sessionsCol.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("status", "completed")); uErr != nil {
			s.logWarn(ctx, "failed to mark quarantined upload session completed", "uploadId", uploadID, "err", uErr)
		}
		return api.BlobInfo{}, api.ErrQuarantined
	}

	info, err := s.upsertReadyBlobOnStore(ctx, actualHash, finalKey, n, doc.MIMEType, doc.AccountID, doc.StoreID, now)
	if err != nil {
		return api.BlobInfo{}, err
	}
	reopenOnFailure = false
	if _, uErr := sessionsCol.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("status", "completed")); uErr != nil {
		s.logWarn(ctx, "failed to mark upload session completed", "uploadId", uploadID, "err", uErr)
	}
	return info, nil
}

func (s *Store) AbortUploadSession(ctx context.Context, accountID, uploadID string, _ int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	sessionsCol := st.Collection(UploadSessionsCollection)
	var doc uploadSessionDoc
	found, err := sessionsCol.FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.ErrOwnershipMismatch
	}
	if objects, objErr := s.objectStoreForSession(doc.StoreID); objErr == nil {
		if doc.Mode == api.UploadModeMultipart && doc.ProviderUploadID != "" {
			_ = objects.AbortMultipart(ctx, doc.StagingKey, doc.ProviderUploadID)
		}
		_ = objects.DeleteObject(ctx, doc.StagingKey)
	}
	_, err = sessionsCol.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("status", "aborted"))
	return err
}

func (s *Store) RunGCSweep(ctx context.Context, referenced map[string]struct{}, grace time.Duration, now int64) (api.GCSweepResult, error) {
	if grace <= 0 {
		grace = 24 * time.Hour
	}
	st, err := s.store()
	if err != nil {
		return api.GCSweepResult{}, err
	}
	blobsCol := st.Collection(BlobsCollection)
	cutoff := now - grace.Milliseconds()
	docs, err := datastore.FindAll[blobDoc](ctx, blobsCol, datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return api.GCSweepResult{}, err
	}

	objects, _ := s.objectStore()
	var res api.GCSweepResult
	var restoreHashes, markHashes []string
	var deleteCandidates []blobDoc
	for _, d := range docs {
		if d.Status == "quarantined" {
			continue
		}
		_, isRef := referenced[d.SHA256]
		if isRef {
			if d.Status == "gc_pending" {
				restoreHashes = append(restoreHashes, d.SHA256)
			}
			continue
		}
		if d.Status == "gc_deleting" {
			// Reclaim stalled gc_deleting rows left over from an earlier crashed sweep.
			deleteCandidates = append(deleteCandidates, d)
			continue
		}
		// Unreferenced blob: two-phase deletion to eliminate write-race false positives.
		if d.Status != "gc_pending" {
			if d.CreatedAt > cutoff {
				continue
			}
			markHashes = append(markHashes, d.SHA256)
			continue
		}
		if d.GCMarkedAt != nil && *d.GCMarkedAt <= cutoff {
			deleteCandidates = append(deleteCandidates, d)
		}
	}

	const chunkSize = 500
	// rtt-guard:bounded chunked 500-item batch update
	for start := 0; start < len(restoreHashes); start += chunkSize {
		chunk := restoreHashes[start:min(start+chunkSize, len(restoreHashes))]
		n, err := blobsCol.UpdateMany(
			ctx,
			datastore.And(datastore.In("sha256", chunk...), datastore.Eq("status", "gc_pending")),
			datastore.NewUpdate().Set("status", "ready").Set("updatedAt", now).Unset("gcMarkedAt"),
		)
		if err != nil {
			return res, err
		}
		res.Restored += n
	}
	// rtt-guard:bounded chunked 500-item batch update
	for start := 0; start < len(markHashes); start += chunkSize {
		chunk := markHashes[start:min(start+chunkSize, len(markHashes))]
		n, err := blobsCol.UpdateMany(
			ctx,
			datastore.And(datastore.In("sha256", chunk...), datastore.Eq("status", "ready")),
			datastore.NewUpdate().Set("status", "gc_pending").Set("gcMarkedAt", now).Set("updatedAt", now),
		)
		if err != nil {
			return res, err
		}
		res.MarkedPending += n
	}
	leasedStores := s.activeLeasedStores(ctx, now)
	placementsCol := st.Collection(PlacementsCollection)
	// rtt-guard:bounded chunked 500-item GC sweep loop
	for start := 0; start < len(deleteCandidates); start += chunkSize {
		chunk := deleteCandidates[start:min(start+chunkSize, len(deleteCandidates))]
		chunkHashes := make([]string, len(chunk))
		for i, c := range chunk {
			chunkHashes[i] = c.SHA256
		}
		// Atomically claim still-eligible gc_pending rows into gc_deleting BEFORE deleting
		// physical object bytes so concurrently resurrected blobs are never deleted.
		if _, err := blobsCol.UpdateMany(
			ctx,
			datastore.And(
				datastore.In("sha256", chunkHashes...),
				datastore.Eq("status", "gc_pending"),
				datastore.Lte("gcMarkedAt", cutoff),
			),
			datastore.NewUpdate().Set("status", "gc_deleting").Set("updatedAt", now),
		); err != nil {
			return res, err
		}
		claimed, err := datastore.FindAll[blobDoc](
			ctx,
			blobsCol,
			datastore.And(datastore.In("sha256", chunkHashes...), datastore.Eq("status", "gc_deleting")),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return res, err
		}
		// Load all placements for this claimed chunk in one query.
		claimedHashes := make([]string, 0, len(claimed))
		for _, c := range claimed {
			claimedHashes = append(claimedHashes, c.SHA256)
		}
		placedByHash := map[string][]string{}
		if len(claimedHashes) > 0 {
			if pDocs, pErr := datastore.FindAll[placementDoc](ctx, placementsCol, datastore.In("sha256", claimedHashes...), datastore.WithPrimaryRead()); pErr == nil {
				for _, pd := range pDocs {
					placedByHash[pd.SHA256] = append(placedByHash[pd.SHA256], pd.StoreID)
				}
			}
		}

		var deletedHashes, failedHashes []string
		var chunkReclaimed int64
		for _, c := range claimed {
			storeIDs := placedByHash[c.SHA256]
			// Skip deleting blobs placed on any store holding an active mobility lease.
			leaseProtected := false
			for _, sid := range storeIDs {
				if leasedStores[sid] {
					leaseProtected = true
					break
				}
			}
			if leaseProtected {
				failedHashes = append(failedHashes, c.SHA256)
				continue
			}
			deleteOK := true
			if len(storeIDs) > 0 && s.blobRouter != nil {
				for _, sid := range storeIDs {
					if targetStore, ok := s.blobRouter.StoreByID(sid); ok && targetStore != nil {
						if delErr := targetStore.DeleteObject(ctx, c.ObjectKey); delErr != nil && !errors.Is(delErr, objectstore.ErrNotFound) {
							deleteOK = false
						}
					}
				}
			} else if objects != nil {
				if delErr := objects.DeleteObject(ctx, c.ObjectKey); delErr != nil && !errors.Is(delErr, objectstore.ErrNotFound) {
					deleteOK = false
				}
			}
			if !deleteOK {
				failedHashes = append(failedHashes, c.SHA256)
				continue
			}
			deletedHashes = append(deletedHashes, c.SHA256)
			chunkReclaimed += c.SizeBytes
		}
		if len(failedHashes) > 0 {
			// Best-effort revert of failed or lease-protected deletes back to gc_pending.
			_, _ = blobsCol.UpdateMany(ctx, datastore.And(datastore.In("sha256", failedHashes...), datastore.Eq("status", "gc_deleting")), datastore.NewUpdate().Set("status", "gc_pending").Set("updatedAt", now))
		}
		if len(deletedHashes) > 0 {
			n, err := blobsCol.DeleteMany(
				ctx,
				datastore.And(datastore.In("sha256", deletedHashes...), datastore.Eq("status", "gc_deleting")),
			)
			if err != nil {
				return res, err
			}
			// Clean up placement rows for reclaimed blobs (best-effort; blobs row is already gone).
			_, _ = placementsCol.DeleteMany(ctx, datastore.In("sha256", deletedHashes...))
			res.Deleted += n
			res.ReclaimedBytes += chunkReclaimed
		}
	}
	return res, nil
}

func (s *Store) GCStats(ctx context.Context) (api.GCStats, error) {
	st, err := s.store()
	if err != nil {
		return api.GCStats{}, err
	}
	buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
		Collection:  BlobsCollection,
		Filter:      datastore.All(),
		GroupFields: []string{"status"},
		SumFields:   []string{"sizeBytes"},
		MinFields:   []string{"gcMarkedAt"},
	})
	if err != nil {
		return api.GCStats{}, err
	}
	q := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes)
	out := api.GCStats{
		GCGraceHours:         q.GCGraceHours,
		GCSweepIntervalHours: q.GCSweepIntervalHours,
	}
	for _, b := range buckets {
		if b.Keys["status"] == "gc_pending" {
			out.PendingGCCount += b.Count
			out.PendingGCBytes += b.Sums["sizeBytes"]
			if m := b.Mins["gcMarkedAt"]; m > 0 && (out.OldestPendingAt == nil || m < *out.OldestPendingAt) {
				v := m
				out.OldestPendingAt = &v
			}
		} else {
			out.ReadyBlobCount += b.Count
			out.ReadyBytes += b.Sums["sizeBytes"]
		}
	}
	return out, nil
}

func (s *Store) GlobalPhysicalStats(ctx context.Context) (api.GlobalPhysicalStats, error) {
	st, err := s.store()
	if err != nil {
		return api.GlobalPhysicalStats{}, err
	}
	buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
		Collection: BlobsCollection,
		Filter:     datastore.Ne("status", "gc_pending"),
		SumFields:  []string{"sizeBytes"},
	})
	if err != nil {
		return api.GlobalPhysicalStats{}, err
	}
	var out api.GlobalPhysicalStats
	for _, b := range buckets {
		out.BlobCount += b.Count
		out.UniquePhysicalBytes += b.Sums["sizeBytes"]
	}
	return out, nil
}

func (s *Store) IssueShareStream(_ context.Context, in api.ShareStreamInput) (api.PresignedGrant, error) {
	return s.signer.SignShareWithStoreHint(in, s.primaryStoreID(), clock.Now(s.clock))
}

func (s *Store) VerifyShareStream(token, action string, now time.Time) (api.ShareStreamClaims, error) {
	return s.signer.VerifyShare(token, action, now)
}

func (s *Store) VerifyShareStreamHinted(token, action string, now time.Time) (api.ShareStreamClaims, string, error) {
	return s.signer.VerifyShareWithHint(token, action, now)
}

func (s *Store) IssuePreviewGrant(ctx context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.SignWithStoreHint(api.StreamActionPreview, in, s.primaryStoreID(), nil, clock.Now(s.clock))
}

// DeriveSigningKey exposes a domain-separated HMAC key derived from the cluster-shared signer secret.
func (s *Store) DeriveSigningKey(purpose string) ([]byte, bool) {
	if s == nil || s.signer == nil {
		return nil, false
	}
	key := s.signer.DeriveKey(purpose)
	if len(key) < 16 {
		return nil, false
	}
	return key, true
}

func (s *Store) IssueDownloadGrant(ctx context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	return s.IssueDownloadGrantWithCIDRs(ctx, in, nil)
}

func (s *Store) IssueDownloadGrantWithCIDRs(ctx context.Context, in api.StreamGrantInput, allowedCIDRs []string) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.SignWithStoreHint(api.StreamActionDownload, in, s.primaryStoreID(), allowedCIDRs, clock.Now(s.clock))
}

func (s *Store) VerifyStreamToken(token string, expectedAction string, now time.Time) (api.StreamClaims, error) {
	return s.signer.Verify(token, expectedAction, now)
}

func (s *Store) VerifyStreamTokenWithCIDRs(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, error) {
	return s.signer.VerifyWithCIDRs(token, expectedAction, now)
}

func (s *Store) VerifyStreamTokenHinted(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, string, error) {
	return s.signer.VerifyWithHint(token, expectedAction, now)
}

func (s *Store) IssuePDFExportGrantWithCIDRs(ctx context.Context, in api.StreamGrantInput, allowedCIDRs []string) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.SignPDFExportWithStoreHint(in, s.primaryStoreID(), allowedCIDRs, clock.Now(s.clock))
}

func (s *Store) VerifyStreamTokenWithExport(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, string, bool, error) {
	return s.signer.VerifyWithExport(token, expectedAction, now)
}

func (s *Store) IssueRawPreviewGrant(_ context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.SignRawPreviewWithStoreHint(in, s.primaryStoreID(), clock.Now(s.clock))
}

func (s *Store) IssueTieredPreviewGrant(_ context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.SignTieredPreviewWithStoreHint(in, s.primaryStoreID(), clock.Now(s.clock))
}

func (s *Store) VerifyStreamTokenMeta(token string, expectedAction string, now time.Time) (api.StreamClaims, api.StreamTokenMeta, error) {
	return s.signer.VerifyMeta(token, expectedAction, now)
}
