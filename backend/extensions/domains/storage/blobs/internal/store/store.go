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
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	colBlobs          = "storage_blobs"
	colUploadSessions = "storage_upload_sessions"

	defaultMaxFileBytes = int64(2) << 30 // 2 GiB default max file size
	defaultUploadTTL    = 2 * time.Hour
	defaultPartURLTTL   = 30 * time.Minute
)

type blobDoc struct {
	SHA256     string `bson:"sha256"`
	ObjectKey  string `bson:"objectKey"`
	SizeBytes  int64  `bson:"sizeBytes"`
	MIMEType   string `bson:"mimeType"`
	Status     string `bson:"status"` // ready | gc_pending
	GCMarkedAt *int64 `bson:"gcMarkedAt,omitempty"`
	CreatedBy  string `bson:"createdBy,omitempty"`
	CreatedAt  int64  `bson:"createdAt"`
	UpdatedAt  int64  `bson:"updatedAt"`
}

type uploadSessionDoc struct {
	UploadID          string `bson:"uploadId"`
	AccountID         string `bson:"accountId"`
	ExpectedSHA256    string `bson:"expectedSha256,omitempty"`
	ExpectedSizeBytes int64  `bson:"expectedSizeBytes"`
	MIMEType          string `bson:"mimeType"`
	Mode              string `bson:"mode"`
	ProviderUploadID  string `bson:"providerUploadId,omitempty"`
	StagingKey        string `bson:"stagingKey"`
	Status            string `bson:"status"` // open | completed | aborted
	CreatedAt         int64  `bson:"createdAt"`
	ExpiresAt         int64  `bson:"expiresAt"`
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

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "blobs",
		Order:    42,
		Suborder: 0,
		Ensure: func(ctx context.Context, conn dbconn.Connection) error {
			db := dbconn.Database(conn)
			if _, err := db.Collection(colBlobs).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "sha256", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "status", Value: 1}, {Key: "gcMarkedAt", Value: 1}}},
			}); err != nil {
				return err
			}
			_, err := db.Collection(colUploadSessions).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "uploadId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "accountId", Value: 1}, {Key: "status", Value: 1}}},
				{Keys: bson.D{{Key: "expiresAt", Value: 1}}},
			})
			return err
		},
	}
}

type Store struct {
	db           dbconn.Connection
	objects      objectstore.Store
	signer       *blobs.TokenSigner
	clock        clock.Source
	maxFileBytes int64
}

func New(db dbconn.Connection, objects objectstore.Store, signer *blobs.TokenSigner, clk clock.Source, maxFileBytes int64) *Store {
	if maxFileBytes <= 0 {
		maxFileBytes = defaultMaxFileBytes
	}
	return &Store{
		db:           db,
		objects:      objects,
		signer:       signer,
		clock:        clk,
		maxFileBytes: maxFileBytes,
	}
}

func (s *Store) blobsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colBlobs, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) sessionsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colUploadSessions, options.Collection().SetReadPreference(readpref.Primary()))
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
	cur, err := s.blobsCol().Find(ctx, bson.M{"sha256": bson.M{"$in": uniq}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var d blobDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out[d.SHA256] = toBlobInfo(d)
	}
	return out, cur.Err()
}

func (s *Store) GetBlob(ctx context.Context, hash string) (api.BlobInfo, bool, error) {
	norm, ok := blobs.NormalizeSHA256(hash)
	if !ok {
		return api.BlobInfo{}, false, api.ErrInvalidHash
	}
	var d blobDoc
	err := s.blobsCol().FindOne(ctx, bson.M{"sha256": norm}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.BlobInfo{}, false, nil
	}
	if err != nil {
		return api.BlobInfo{}, false, err
	}
	return toBlobInfo(d), true, nil
}

func (s *Store) upsertReadyBlob(ctx context.Context, hash, key string, size int64, mimeType, actorID string, now int64) (api.BlobInfo, error) {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	var updated blobDoc
	err := s.blobsCol().FindOneAndUpdate(
		ctx,
		bson.M{"sha256": hash},
		bson.M{
			"$set": bson.M{
				"status":    "ready",
				"updatedAt": now,
			},
			"$unset": bson.M{
				"gcMarkedAt": "",
			},
			"$setOnInsert": bson.M{
				"sha256":    hash,
				"objectKey": key,
				"sizeBytes": size,
				"mimeType":  mimeType,
				"createdBy": actorID,
				"createdAt": now,
			},
		},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&updated)
	if err != nil {
		return api.BlobInfo{}, err
	}
	return toBlobInfo(updated), nil
}

func (s *Store) PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (api.BlobInfo, error) {
	if int64(len(data)) > s.maxFileBytes {
		return api.BlobInfo{}, api.ErrSizeExceeded
	}
	if s.objects == nil {
		return api.BlobInfo{}, api.ErrUnavailable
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
	if _, err := s.objects.PutObject(ctx, objectstore.PutInput{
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
	if s.objects == nil {
		return nil, api.BlobInfo{}, api.ErrUnavailable
	}
	out, err := s.objects.GetObject(ctx, objectstore.GetInput{Key: info.ObjectKey})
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
	if s.objects == nil {
		return api.UploadSessionOut{}, api.ErrUnavailable
	}
	if in.SizeBytes < 0 || in.SizeBytes > s.maxFileBytes {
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
		initOut, err := s.objects.InitMultipart(ctx, stagingKey, mimeType)
		if err != nil {
			return api.UploadSessionOut{}, err
		}
		providerUploadID = initOut.UploadID
	} else {
		grant, err := s.objects.PresignPut(ctx, objectstore.PresignInput{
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
	if _, err := s.sessionsCol().InsertOne(ctx, doc); err != nil {
		if in.Multipart && providerUploadID != "" {
			_ = s.objects.AbortMultipart(ctx, stagingKey, providerUploadID)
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
	var doc uploadSessionDoc
	if err := s.sessionsCol().FindOne(ctx, bson.M{"uploadId": uploadID}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.PresignedGrant{}, api.ErrNotFound
		}
		return api.PresignedGrant{}, err
	}
	if doc.AccountID != accountID {
		return api.PresignedGrant{}, api.ErrOwnershipMismatch
	}
	if doc.Status != "open" || doc.ExpiresAt <= now || doc.Mode != api.UploadModeMultipart {
		return api.PresignedGrant{}, api.ErrSessionClosed
	}
	grant, err := s.objects.PresignUploadPart(ctx, doc.StagingKey, doc.ProviderUploadID, partNumber, defaultPartURLTTL)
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

func (s *Store) CompleteUploadSession(ctx context.Context, accountID, uploadID string, parts []api.CompletedPart, now int64) (api.BlobInfo, error) {
	if s.objects == nil {
		return api.BlobInfo{}, api.ErrUnavailable
	}
	var doc uploadSessionDoc
	if err := s.sessionsCol().FindOne(ctx, bson.M{"uploadId": uploadID}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.BlobInfo{}, api.ErrNotFound
		}
		return api.BlobInfo{}, err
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
		if _, err := s.objects.CompleteMultipart(ctx, doc.StagingKey, doc.ProviderUploadID, osParts); err != nil {
			return api.BlobInfo{}, err
		}
	}

	// Stream the staging object to verify exact size & SHA-256 hash.
	obj, err := s.objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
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
	if n > s.maxFileBytes {
		_ = s.objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrSizeExceeded
	}
	if (doc.ExpectedSizeBytes > 0 && n != doc.ExpectedSizeBytes) || (doc.ExpectedSHA256 != "" && actualHash != doc.ExpectedSHA256) {
		_ = s.objects.DeleteObject(ctx, doc.StagingKey)
		return api.BlobInfo{}, api.ErrHashMismatch
	}

	finalKey := blobs.ObjectKeyForHash(actualHash)
	// Write immutable CAS object if not already present.
	if _, headErr := s.objects.HeadObject(ctx, finalKey); headErr != nil {
		stageRead, readErr := s.objects.GetObject(ctx, objectstore.GetInput{Key: doc.StagingKey})
		if readErr != nil {
			return api.BlobInfo{}, readErr
		}
		_, putErr := s.objects.PutObject(ctx, objectstore.PutInput{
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
	_ = s.objects.DeleteObject(ctx, doc.StagingKey)

	info, err := s.upsertReadyBlob(ctx, actualHash, finalKey, n, doc.MIMEType, doc.AccountID, now)
	if err != nil {
		return api.BlobInfo{}, err
	}
	_, _ = s.sessionsCol().UpdateOne(ctx, bson.M{"uploadId": uploadID}, bson.M{"$set": bson.M{"status": "completed"}})
	return info, nil
}

func (s *Store) AbortUploadSession(ctx context.Context, accountID, uploadID string, _ int64) error {
	var doc uploadSessionDoc
	if err := s.sessionsCol().FindOne(ctx, bson.M{"uploadId": uploadID}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrNotFound
		}
		return err
	}
	if doc.AccountID != accountID {
		return api.ErrOwnershipMismatch
	}
	if doc.Mode == api.UploadModeMultipart && doc.ProviderUploadID != "" {
		_ = s.objects.AbortMultipart(ctx, doc.StagingKey, doc.ProviderUploadID)
	}
	_ = s.objects.DeleteObject(ctx, doc.StagingKey)
	_, err := s.sessionsCol().UpdateOne(ctx, bson.M{"uploadId": uploadID}, bson.M{"$set": bson.M{"status": "aborted"}})
	return err
}

func (s *Store) RunGCSweep(ctx context.Context, referenced map[string]struct{}, grace time.Duration, now int64) (api.GCSweepResult, error) {
	if grace <= 0 {
		grace = 24 * time.Hour
	}
	cutoff := now - grace.Milliseconds()
	cur, err := s.blobsCol().Find(ctx, bson.M{})
	if err != nil {
		return api.GCSweepResult{}, err
	}
	defer cur.Close(ctx)

	var res api.GCSweepResult
	for cur.Next(ctx) {
		var d blobDoc
		if err := cur.Decode(&d); err != nil {
			return res, err
		}
		_, isRef := referenced[d.SHA256]
		if isRef {
			if d.Status == "gc_pending" {
				if _, err := s.blobsCol().UpdateOne(ctx, bson.M{"sha256": d.SHA256}, bson.M{
					"$set":   bson.M{"status": "ready", "updatedAt": now},
					"$unset": bson.M{"gcMarkedAt": ""},
				}); err != nil {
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
			if _, err := s.blobsCol().UpdateOne(ctx, bson.M{"sha256": d.SHA256}, bson.M{
				"$set": bson.M{"status": "gc_pending", "gcMarkedAt": now, "updatedAt": now},
			}); err != nil {
				return res, err
			}
			res.MarkedPending++
			continue
		}
		if d.GCMarkedAt != nil && *d.GCMarkedAt <= cutoff {
			if s.objects != nil {
				_ = s.objects.DeleteObject(ctx, d.ObjectKey)
			}
			if _, err := s.blobsCol().DeleteOne(ctx, bson.M{"sha256": d.SHA256, "status": "gc_pending"}); err != nil {
				return res, err
			}
			res.Deleted++
		}
	}
	return res, cur.Err()
}

func (s *Store) IssuePreviewGrant(_ context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.Sign(api.StreamActionPreview, in, clock.Now(s.clock))
}

func (s *Store) IssueDownloadGrant(_ context.Context, in api.StreamGrantInput) (api.PresignedGrant, error) {
	norm, ok := blobs.NormalizeSHA256(in.SHA256)
	if !ok {
		return api.PresignedGrant{}, api.ErrInvalidHash
	}
	in.SHA256 = norm
	return s.signer.Sign(api.StreamActionDownload, in, clock.Now(s.clock))
}

func (s *Store) VerifyStreamToken(token string, expectedAction string, now time.Time) (api.StreamClaims, error) {
	return s.signer.Verify(token, expectedAction, now)
}
