package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

func (s *Store) upsertQuarantinedBlob(ctx context.Context, hash, key string, size int64, mimeType, actorID, reason string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	upd := datastore.NewUpdate().
		Set("status", "quarantined").
		Set("quarantineReason", strings.TrimSpace(reason)).
		Set("updatedAt", now).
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
	return err
}

func (s *Store) ListQuarantinedBlobs(ctx context.Context, limit int) ([]api.QuarantinedBlob, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	docs, err := datastore.FindAll[blobDoc](ctx, st.Collection(BlobsCollection),
		datastore.Eq("status", "quarantined"),
		datastore.WithPrimaryRead(),
		datastore.WithSort(datastore.SortKey{Field: "updatedAt", Desc: true}),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.QuarantinedBlob, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.QuarantinedBlob{
			SHA256:    d.SHA256,
			SizeBytes: d.SizeBytes,
			MIMEType:  d.MIMEType,
			Reason:    d.QuarantineReason,
			CreatedBy: d.CreatedBy,
			CreatedAt: d.CreatedAt,
			UpdatedAt: d.UpdatedAt,
		})
	}
	return out, nil
}

func (s *Store) ReleaseQuarantinedBlob(ctx context.Context, sha256Hex string, now int64) error {
	norm, ok := blobs.NormalizeSHA256(sha256Hex)
	if !ok {
		return api.ErrInvalidHash
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	matched, err := st.Collection(BlobsCollection).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("sha256", norm), datastore.Eq("status", "quarantined")),
		datastore.NewUpdate().Set("status", "ready").Unset("quarantineReason").Set("updatedAt", now),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) PurgeQuarantinedBlob(ctx context.Context, sha256Hex string) error {
	norm, ok := blobs.NormalizeSHA256(sha256Hex)
	if !ok {
		return api.ErrInvalidHash
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var doc blobDoc
	found, err := st.Collection(BlobsCollection).FindOne(
		ctx,
		datastore.And(datastore.Eq("sha256", norm), datastore.Eq("status", "quarantined")),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if objects, oErr := s.objectStore(); oErr == nil && doc.ObjectKey != "" {
		_ = objects.DeleteObject(ctx, doc.ObjectKey)
	}
	_, err = st.Collection(BlobsCollection).DeleteOne(ctx, datastore.Eq("sha256", norm))
	return err
}
