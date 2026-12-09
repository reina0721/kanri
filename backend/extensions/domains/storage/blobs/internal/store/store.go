package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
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

	defaultMaxFileBytes = int64(2) << 30 // 2 GiB default max file size
	defaultUploadTTL    = 2 * time.Hour
	defaultPartURLTTL   = 30 * time.Minute
)

type blobDoc struct {
	SHA256     string `json:"sha256"`
	ObjectKey  string `json:"objectKey"`
	SizeBytes  int64  `json:"sizeBytes"`
	MIMEType   string `json:"mimeType"`
	Status     string `json:"status"` // ready | gc_pending
	GCMarkedAt *int64 `json:"gcMarkedAt,omitempty"`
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
	ExpectedSHA256    string             `json:"expectedSha256,omitempty"`
	ExpectedSizeBytes int64              `json:"expectedSizeBytes"`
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
	}
}

// Descriptor returns the multi-store domain descriptor contributed to storage.descriptors@1.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "storage",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore, storage.KindBlob},
		Collections: []string{BlobsCollection, UploadSessionsCollection},
		Order:       42,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

type Store struct {
	handle       datastore.Handle
	blobRouter   objectstore.Router
	signer       *blobs.TokenSigner
	clock        clock.Source
	maxFileBytes int64
	runtimeCfg   runtimecfg.Reader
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
	}
}

func (s *Store) SetRuntimeCfg(cfg runtimecfg.Reader) {
	if s != nil {
		s.runtimeCfg = cfg
	}
}

func (s *Store) effectiveMaxFileBytes(ctx context.Context) int64 {
	return blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes).GlobalMaxFileBytes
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
	for _, d := range docs {
		out[d.SHA256] = toBlobInfo(d)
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
	if !found {
		return api.BlobInfo{}, false, nil
	}
	return toBlobInfo(d), true, nil
}

func (s *Store) upsertReadyBlob(ctx context.Context, hash, key string, size int64, mimeType, actorID string, now int64) (api.BlobInfo, error) {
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
	if err != nil {
		return api.BlobInfo{}, err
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
	// Fast path: check if immutable blob already exists.
	if existing, found, err := s.GetBlob(ctx, hash); err == nil && found {
		if _, err := s.upsertReadyBlob(ctx, hash, existing.ObjectKey, existing.SizeBytes, existing.MIMEType, actorID, now); err == nil {
			return existing, nil
		}
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if _, err := objects.PutObject(ctx, objectstore.PutInput{
		Key:         key,
		Body:        bytes.NewReader(data),
		Size:        int64(len(data)),
		ContentType: mimeType,
	}); err != nil {
		return api.BlobInfo{}, err
	}
	return s.upsertReadyBlob(ctx, hash, key, int64(len(data)), mimeType, actorID, now)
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
	out, err := objects.GetObject(ctx, objectstore.GetInput{Key: info.ObjectKey})
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return nil, api.BlobInfo{}, api.ErrNotFound
		}
		return nil, api.BlobInfo{}, err
	}
	defer out.Body.Close()
	limit := maxBytes
	if limit <= 0 {
		limit = 8 << 20
	}
	data, err := io.ReadAll(io.LimitReader(out.Body, limit+1))
	if err != nil {
		return nil, api.BlobInfo{}, err
	}
	if int64(len(data)) > limit {
		return nil, info, api.ErrContentTooLarge
	}
	return data, info, nil
}

func (s *Store) CreateUploadSession(ctx context.Context, in api.CreateUploadInput) (api.UploadSessionOut, error) {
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
		// Instant dedup check!
		if existing, found, err := s.GetBlob(ctx, expectedHash); err == nil && found && existing.SizeBytes == in.SizeBytes {
			_, _ = s.upsertReadyBlob(ctx, existing.SHA256, existing.ObjectKey, existing.SizeBytes, existing.MIMEType, in.AccountID, in.Now)
			return api.UploadSessionOut{
				AlreadyExists: true,
				Blob:          &existing,
			}, nil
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
	expiresAt := in.Now + defaultUploadTTL.Milliseconds()
	mode := api.UploadModeSingle
	if in.Multipart {
		mode = api.UploadModeMultipart
	}

	var providerUploadID string
	var uploadGrant *api.PresignedGrant
	if in.Multipart {
		initOut, err := objects.InitMultipart(ctx, stagingKey, mimeType)
		if err != nil {
			return api.UploadSessionOut{}, err
		}
		providerUploadID = initOut.UploadID
	} else {
		grant, err := objects.PresignPut(ctx, objectstore.PresignInput{
			Key:         stagingKey,
			Expires:     defaultUploadTTL,
			ContentType: mimeType,
			MaxBytes:    in.SizeBytes,
		})
		if err != nil {
			return api.UploadSessionOut{}, err
		}
		uploadGrant = &api.PresignedGrant{
			URL:       grant.URL,
			Method:    grant.Method,
			Headers:   grant.Headers,
			ExpiresAt: grant.ExpiresAt.UTC().UnixMilli(),
		}
	}

	doc := uploadSessionDoc{
		UploadID:          uploadID,
		AccountID:         in.AccountID,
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
	objects, err := s.objectStore()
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
	grant, err := objects.PresignUploadPart(ctx, doc.StagingKey, doc.ProviderUploadID, partNumber, defaultPartURLTTL)
	if err != nil {
		return api.PresignedGrant{}, err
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
	col := st.Collection(UploadSessionsCollection)
	var doc uploadSessionDoc
	found, err := col.FindOne(ctx, datastore.Eq("uploadId", uploadID), &doc, datastore.WithOnePrimaryRead())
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
	_, err = col.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("uploadedParts", parts))
	return err
}

func (s *Store) CompleteUploadSession(ctx context.Context, accountID, uploadID string, parts []api.CompletedPart, now int64) (api.BlobInfo, error) {
	objects, err := s.objectStore()
	if err != nil {
		return api.BlobInfo{}, err
	}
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
	if doc.Mode == api.UploadModeMultipart {
		osParts := make([]objectstore.CompletedPart, 0, len(parts))
		for _, p := range parts {
			osParts = append(osParts, objectstore.CompletedPart{PartNumber: p.PartNumber, ETag: p.ETag})
		}
		if _, err := objects.CompleteMultipart(ctx, doc.StagingKey, doc.ProviderUploadID, osParts); err != nil {
			return api.BlobInfo{}, err
		}
	}

	// Stream the staging object to verify exact size & SHA-256 hash.
	obj, err := objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return api.BlobInfo{}, api.ErrNotFound
		}
		return api.BlobInfo{}, err
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(hasher, obj.Body)
	_ = obj.Body.Close() // best-effort release after read completes or aborts
	if copyErr != nil {
		return api.BlobInfo{}, copyErr
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if n > s.effectiveMaxFileBytes(ctx) {
		_ = objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrSizeExceeded
	}
	if (doc.ExpectedSizeBytes > 0 && n != doc.ExpectedSizeBytes) || (doc.ExpectedSHA256 != "" && actualHash != doc.ExpectedSHA256) {
		_ = objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrHashMismatch
	}

	finalKey := blobs.ObjectKeyForHash(actualHash)
	// Write immutable CAS object if not already present.
	if _, headErr := objects.HeadObject(ctx, finalKey); headErr != nil {
		stageRead, readErr := objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
		if readErr != nil {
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
			return api.BlobInfo{}, putErr
		}
	}
	_ = objects.DeleteObject(ctx, doc.StagingKey)

	info, err := s.upsertReadyBlob(ctx, actualHash, finalKey, n, doc.MIMEType, doc.AccountID, now)
	if err != nil {
		return api.BlobInfo{}, err
	}
	_, _ = sessionsCol.UpdateOne(ctx, datastore.Eq("uploadId", uploadID), datastore.NewUpdate().Set("status", "completed"))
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
	if objects, objErr := s.objectStore(); objErr == nil {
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
	for _, d := range docs {
		_, isRef := referenced[d.SHA256]
		if isRef {
			if d.Status == "gc_pending" {
				if _, err := blobsCol.UpdateOne(
					ctx,
					datastore.Eq("sha256", d.SHA256),
					datastore.NewUpdate().Set("status", "ready").Set("updatedAt", now).Unset("gcMarkedAt"),
				); err != nil {
					return res, err
				}
				res.Restored++
			}
			continue
		}
		// Unreferenced blob: two-phase deletion to eliminate write-race false positives.
		if d.Status != "gc_pending" {
			if d.CreatedAt > cutoff {
				continue
			}
			if _, err := blobsCol.UpdateOne(
				ctx,
				datastore.Eq("sha256", d.SHA256),
				datastore.NewUpdate().Set("status", "gc_pending").Set("gcMarkedAt", now).Set("updatedAt", now),
			); err != nil {
				return res, err
			}
			res.MarkedPending++
			continue
		}
		if d.GCMarkedAt != nil && *d.GCMarkedAt <= cutoff {
			if objects != nil {
				_ = objects.DeleteObject(ctx, d.ObjectKey)
			}
			if _, err := blobsCol.DeleteOne(ctx, datastore.And(datastore.Eq("sha256", d.SHA256), datastore.Eq("status", "gc_pending"))); err != nil {
				return res, err
			}
			res.Deleted++
			res.ReclaimedBytes += d.SizeBytes
		}
	}
	return res, nil
}

func (s *Store) GCStats(ctx context.Context) (api.GCStats, error) {
	st, err := s.store()
	if err != nil {
		return api.GCStats{}, err
	}
	docs, err := datastore.FindAll[struct {
		Status     string `ds:"status" json:"status"`
		SizeBytes  int64  `ds:"sizeBytes" json:"sizeBytes"`
		GCMarkedAt *int64 `ds:"gcMarkedAt" json:"gcMarkedAt"`
	}](
		ctx,
		st.Collection(BlobsCollection),
		datastore.All(),
		datastore.WithProjection("status", "sizeBytes", "gcMarkedAt"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.GCStats{}, err
	}
	q := blobs.LoadQuotaSettings(ctx, s.runtimeCfg, s.maxFileBytes)
	out := api.GCStats{
		GCGraceHours:         q.GCGraceHours,
		GCSweepIntervalHours: q.GCSweepIntervalHours,
	}
	for _, d := range docs {
		if d.Status == "gc_pending" {
			out.PendingGCCount++
			out.PendingGCBytes += d.SizeBytes
			if d.GCMarkedAt != nil && (out.OldestPendingAt == nil || *d.GCMarkedAt < *out.OldestPendingAt) {
				v := *d.GCMarkedAt
				out.OldestPendingAt = &v
			}
		} else {
			out.ReadyBlobCount++
			out.ReadyBytes += d.SizeBytes
		}
	}
	return out, nil
}

func (s *Store) GlobalPhysicalStats(ctx context.Context) (api.GlobalPhysicalStats, error) {
	st, err := s.store()
	if err != nil {
		return api.GlobalPhysicalStats{}, err
	}
	docs, err := datastore.FindAll[struct {
		SizeBytes int64 `json:"sizeBytes"`
	}](
		ctx,
		st.Collection(BlobsCollection),
		datastore.Ne("status", "gc_pending"),
		datastore.WithProjection("sizeBytes"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.GlobalPhysicalStats{}, err
	}
	var out api.GlobalPhysicalStats
	for _, d := range docs {
		out.BlobCount++
		out.UniquePhysicalBytes += d.SizeBytes
	}
	return out, nil
}

func (s *Store) IssueShareStream(_ context.Context, in api.ShareStreamInput) (api.PresignedGrant, error) {
	return s.signer.SignShare(in, clock.Now(s.clock))
}

func (s *Store) VerifyShareStream(token, action string, now time.Time) (api.ShareStreamClaims, error) {
	return s.signer.VerifyShare(token, action, now)
}

func (s *Store) IssuePreviewGrant(ctx context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.Sign(api.StreamActionPreview, in, nil, clock.Now(s.clock))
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
	return s.signer.Sign(api.StreamActionDownload, in, allowedCIDRs, clock.Now(s.clock))
}

func (s *Store) VerifyStreamToken(token string, expectedAction string, now time.Time) (api.StreamClaims, error) {
	return s.signer.Verify(token, expectedAction, now)
}

func (s *Store) VerifyStreamTokenWithCIDRs(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, error) {
	return s.signer.VerifyWithCIDRs(token, expectedAction, now)
}
