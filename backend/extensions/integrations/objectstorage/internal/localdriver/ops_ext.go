package localdriver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

var (
	_ objectstore.Copier          = (*Store)(nil)
	_ objectstore.BatchDeleter    = (*Store)(nil)
	_ objectstore.VolumeStatser   = (*Store)(nil)
	_ objectstore.MultipartLister = (*Store)(nil)
)

// CopyObject copies an object within the same local root without streaming bytes through callers.
func (s *Store) CopyObject(ctx context.Context, srcKey, dstKey, contentType string) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(srcKey) || !objectstore.ValidObjectKey(dstKey) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	srcOut, err := s.GetObject(ctx, objectstore.GetInput{Key: srcKey})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	defer func() {
		// Release source object stream after copying to destination key.
		_ = srcOut.Body.Close()
	}()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ObjectInfo{}, objectstore.ErrUnavailable
	}
	srcMeta, _ := readMeta(s.root, metaPath(srcKey))
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		ct = srcMeta.ContentType
	}
	return s.putLocked(ctx, objectstore.PutInput{
		Key:          dstKey,
		Body:         srcOut.Body,
		Size:         srcOut.Info.Size,
		ContentType:  ct,
		CacheControl: srcMeta.CacheControl,
		Metadata:     cloneStringMap(srcMeta.Metadata),
	}, 0)
}

// DeleteObjects deletes multiple keys sequentially under one root handle.
func (s *Store) DeleteObjects(ctx context.Context, keys []string) (int, error) {
	deleted := 0
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		if err := s.DeleteObject(ctx, k); err != nil {
			if errors.Is(err, objectstore.ErrNotFound) {
				continue
			}
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

// ListIncompleteMultiparts enumerates open local multipart staging directories.
func (s *Store) ListIncompleteMultiparts(ctx context.Context, prefix string, maxKeys int) ([]objectstore.IncompleteMultipart, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxKeys <= 0 || maxKeys > maxListKeys {
		maxKeys = maxListKeys
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return nil, objectstore.ErrUnavailable
	}
	entries, err := fs.ReadDir(s.root.FS(), multipartDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]objectstore.IncompleteMultipart, 0, min(len(entries), maxKeys))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		uploadID := ent.Name()
		raw, rErr := s.root.ReadFile(path.Join(multipartDir, uploadID, "upload.json"))
		if rErr != nil {
			continue
		}
		var m multipartMeta
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if prefix != "" && !strings.HasPrefix(m.Key, prefix) {
			continue
		}
		created := m.CreatedAt
		if created.IsZero() {
			created = clock.Now(s.clock).UTC()
		}
		out = append(out, objectstore.IncompleteMultipart{
			Key:         m.Key,
			UploadID:    uploadID,
			InitiatedAt: created,
		})
		if len(out) >= maxKeys {
			break
		}
	}
	return out, nil
}

func readMeta(root *os.Root, rel string) (objectMetadata, error) {
	raw, err := root.ReadFile(rel)
	if err != nil {
		return objectMetadata{}, err
	}
	var m objectMetadata
	if err := json.Unmarshal(raw, &m); err != nil {
		return objectMetadata{}, err
	}
	return m, nil
}

var _ = io.EOF
