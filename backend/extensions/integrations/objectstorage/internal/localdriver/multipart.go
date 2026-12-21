package localdriver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

const (
	maxPartNumber                int32 = 10000
	defaultMultipartPartMaxBytes int64 = 256 << 20 // 256 MiB cap per local multipart chunk token
)

var (
	ErrInvalidUploadID = errors.New("invalid multipart upload id")
	ErrInvalidPart     = errors.New("invalid multipart part")
)

type multipartMeta struct {
	Key         string    `json:"key"`
	ContentType string    `json:"contentType,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Store) InitMultipart(ctx context.Context, key, contentType string) (objectstore.MultipartInit, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.MultipartInit{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.MultipartInit{}, objectstore.ErrInvalidKey
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.MultipartInit{}, objectstore.ErrUnavailable
	}

	var rawID [16]byte
	if _, err := io.ReadFull(entropy.Reader(s.random), rawID[:]); err != nil {
		return objectstore.MultipartInit{}, err
	}
	uploadID := hex.EncodeToString(rawID[:])

	partsDir := multipartPartsDir(uploadID)
	if err := s.root.MkdirAll(partsDir, 0o750); err != nil {
		return objectstore.MultipartInit{}, err
	}

	meta := multipartMeta{
		Key:         key,
		ContentType: strings.TrimSpace(contentType),
		CreatedAt:   clock.Now(s.clock).UTC(),
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return objectstore.MultipartInit{}, err
	}
	tmpPath, err := s.tempFilePath("mpinit")
	if err != nil {
		return objectstore.MultipartInit{}, err
	}
	if err := writeAtomicBytes(s.root, tmpPath, multipartMetaPath(uploadID), encoded); err != nil {
		_ = s.root.RemoveAll(multipartUploadDir(uploadID)) // Uninitialized staging directory has no live multipart session.
		return objectstore.MultipartInit{}, err
	}
	return objectstore.MultipartInit{UploadID: uploadID, Key: key}, nil
}

func (s *Store) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}
	if !validUploadID(uploadID) {
		return objectstore.PresignGrant{}, ErrInvalidUploadID
	}
	if partNumber < 1 || partNumber > maxPartNumber {
		return objectstore.PresignGrant{}, ErrInvalidPart
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil || len(s.signingKey) == 0 {
		return objectstore.PresignGrant{}, objectstore.ErrUnavailable
	}
	if _, err := s.readMultipartMetaLocked(key, uploadID); err != nil {
		return objectstore.PresignGrant{}, err
	}

	if expires <= 0 {
		expires = defaultPresignTTL
	}
	expiresAt := clock.Now(s.clock).UTC().Add(expires)
	token, err := signToken(s.signingKey, LocalTokenClaims{
		Action:     ActionPart,
		Key:        key,
		UploadID:   uploadID,
		PartNumber: partNumber,
		MaxBytes:   defaultMultipartPartMaxBytes,
		ExpiresAt:  expiresAt.Unix(),
	})
	if err != nil {
		return objectstore.PresignGrant{}, err
	}

	return objectstore.PresignGrant{
		URL:       s.directUploadURL(token),
		Method:    http.MethodPut,
		Headers:   map[string]string{},
		ExpiresAt: expiresAt,
	}, nil
}

var _ objectstore.PartUploader = (*Store)(nil)

// UploadPart implements objectstore.PartUploader for server-side multipart chunk uploads.
func (s *Store) UploadPart(ctx context.Context, key, uploadID string, partNumber int32, body io.Reader, _ int64) (string, error) {
	return s.PutMultipartPart(ctx, key, uploadID, partNumber, body)
}

// PutMultipartPart writes one staged part for an active local multipart upload.
func (s *Store) PutMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !objectstore.ValidObjectKey(key) {
		return "", objectstore.ErrInvalidKey
	}
	if !validUploadID(uploadID) {
		return "", ErrInvalidUploadID
	}
	if partNumber < 1 || partNumber > maxPartNumber {
		return "", ErrInvalidPart
	}
	if r == nil {
		return "", errors.New("part reader is required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return "", objectstore.ErrUnavailable
	}
	etag, _, err := s.putMultipartPartLocked(ctx, key, uploadID, partNumber, r, 0)
	return etag, err
}

func (s *Store) putMultipartPartLocked(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader, maxBytes int64) (string, int64, error) {
	if _, err := s.readMultipartMetaLocked(key, uploadID); err != nil {
		return "", 0, err
	}
	tmpPath, err := s.tempFilePath("part")
	if err != nil {
		return "", 0, err
	}
	etag, written, err := writeTempFile(ctx, s.root, tmpPath, r, maxBytes)
	if err != nil {
		return "", 0, mapLocalError("PutMultipartPart", err)
	}

	partFile := multipartPartPath(uploadID, partNumber)
	if err := s.root.Rename(tmpPath, partFile); err != nil {
		_ = s.root.Remove(tmpPath) // Temporary part file holds uncommitted bytes after failed atomic rename.
		return "", 0, mapLocalError("PutMultipartPart", err)
	}
	etagTmp, err := s.tempFilePath("etag")
	if err != nil {
		return "", 0, mapLocalError("PutMultipartPart", err)
	}
	if err := writeAtomicBytes(s.root, etagTmp, multipartETagPath(uploadID, partNumber), []byte(etag)); err != nil {
		return "", 0, mapLocalError("PutMultipartPart", err)
	}
	return etag, written, nil
}

func (s *Store) CompleteMultipart(ctx context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if !validUploadID(uploadID) {
		return objectstore.ObjectInfo{}, ErrInvalidUploadID
	}
	if len(parts) == 0 {
		return objectstore.ObjectInfo{}, ErrInvalidPart
	}

	ordered := slices.Clone(parts)
	slices.SortFunc(ordered, func(a, b objectstore.CompletedPart) int {
		if a.PartNumber < b.PartNumber {
			return -1
		}
		if a.PartNumber > b.PartNumber {
			return 1
		}
		return 0
	})
	for i, part := range ordered {
		if part.PartNumber < 1 || part.PartNumber > maxPartNumber {
			return objectstore.ObjectInfo{}, ErrInvalidPart
		}
		if i > 0 && ordered[i-1].PartNumber == part.PartNumber {
			return objectstore.ObjectInfo{}, ErrInvalidPart
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ObjectInfo{}, objectstore.ErrUnavailable
	}

	mpMeta, err := s.readMultipartMetaLocked(key, uploadID)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}

	// Verify all declared parts exist and match their recorded ETags before assembling.
	for _, part := range ordered {
		if _, err := s.root.Stat(multipartPartPath(uploadID, part.PartNumber)); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", ErrInvalidPart)
			}
			return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
		}
		if expected := strings.Trim(strings.TrimSpace(part.ETag), `"`); expected != "" {
			recorded, err := s.root.ReadFile(multipartETagPath(uploadID, part.PartNumber))
			if err != nil {
				return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", ErrInvalidPart)
			}
			if strings.TrimSpace(string(recorded)) != expected {
				return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", ErrInvalidPart)
			}
		}
	}

	if s.encryptAtRest && s.cipher != nil && s.cipher.Enabled() {
		readers := make([]io.Reader, 0, len(ordered))
		closers := make([]io.Closer, 0, len(ordered))
		closeAll := func() {
			for _, c := range closers {
				_ = c.Close() // Release staged multipart part handles after encrypted assembly.
			}
		}
		for _, part := range ordered {
			pf, err := s.root.Open(multipartPartPath(uploadID, part.PartNumber))
			if err != nil {
				closeAll()
				return objectstore.ObjectInfo{}, err
			}
			readers = append(readers, pf)
			closers = append(closers, pf)
		}
		info, putErr := s.putLocked(ctx, objectstore.PutInput{
			Key:         key,
			Body:        io.MultiReader(readers...),
			ContentType: mpMeta.ContentType,
		}, 0)
		closeAll()
		if putErr != nil {
			return objectstore.ObjectInfo{}, putErr
		}
		_ = s.root.RemoveAll(multipartUploadDir(uploadID)) // Object is atomically committed so leftover staging parts hold no live state.
		return info, nil
	}

	tmpPath, err := s.tempFilePath("mpfinal")
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	outFile, err := s.root.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	cleanup := func() {
		_ = outFile.Close()      // Aborted assembled object descriptor is closed before cleanup removal.
		_ = s.root.Remove(tmpPath) // Aborted assembled object file is not linked to any committed key.
	}

	hasher := sha256.New()
	dst := io.MultiWriter(outFile, hasher)
	var totalSize int64
	for _, part := range ordered {
		pf, err := s.root.Open(multipartPartPath(uploadID, part.PartNumber))
		if err != nil {
			cleanup()
			return objectstore.ObjectInfo{}, err
		}
		n, copyErr := copyWithContext(ctx, dst, pf)
		closeErr := pf.Close()
		totalSize += n
		if copyErr != nil {
			cleanup()
			return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", copyErr)
		}
		if closeErr != nil {
			cleanup()
			return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", closeErr)
		}
	}
	if err := outFile.Sync(); err != nil {
		cleanup()
		return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
	}
	if err := outFile.Close(); err != nil {
		_ = s.root.Remove(tmpPath) // Uncommitted assembled temp file is discarded after close failure.
		return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
	}

	objPath := objectPath(key)
	if err := s.root.MkdirAll(path.Dir(objPath), 0o750); err != nil {
		_ = s.root.Remove(tmpPath) // Uncommitted assembled temp file is discarded after directory creation failure.
		return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
	}
	if err := s.root.Rename(tmpPath, objPath); err != nil {
		_ = s.root.Remove(tmpPath) // Uncommitted assembled temp file is discarded after atomic rename failure.
		return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
	}

	now := clock.Now(s.clock).UTC()
	ct := mpMeta.ContentType
	if ct == "" {
		ct = defaultMediaType
	}
	etag := hex.EncodeToString(hasher.Sum(nil))
	if err := s.writeMetadataLocked(key, objectMetadata{
		ContentType:  ct,
		ETag:         etag,
		Size:         totalSize,
		LastModified: now,
	}); err != nil {
		return objectstore.ObjectInfo{}, mapLocalError("CompleteMultipart", err)
	}

	_ = s.root.RemoveAll(multipartUploadDir(uploadID)) // Object is atomically committed so leftover staging parts hold no live state.

	return objectstore.ObjectInfo{
		Key:          key,
		Size:         totalSize,
		ETag:         etag,
		SHA256:       etag,
		ContentType:  ct,
		LastModified: now,
	}, nil
}

func (s *Store) AbortMultipart(ctx context.Context, key, uploadID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ErrInvalidKey
	}
	if !validUploadID(uploadID) {
		return ErrInvalidUploadID
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ErrUnavailable
	}

	if _, err := s.readMultipartMetaLocked(key, uploadID); err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.root.RemoveAll(multipartUploadDir(uploadID))
}

func (s *Store) readMultipartMetaLocked(key, uploadID string) (multipartMeta, error) {
	raw, err := s.root.ReadFile(multipartMetaPath(uploadID))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return multipartMeta{}, objectstore.ErrNotFound
		}
		return multipartMeta{}, err
	}
	var meta multipartMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return multipartMeta{}, objectstore.ErrNotFound
	}
	if meta.Key != key {
		return multipartMeta{}, objectstore.ErrNotFound
	}
	return meta, nil
}

func validUploadID(id string) bool {
	if len(id) < 8 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func multipartUploadDir(uploadID string) string {
	return path.Join(multipartDir, uploadID)
}

func multipartPartsDir(uploadID string) string {
	return path.Join(multipartDir, uploadID, "parts")
}

func multipartMetaPath(uploadID string) string {
	return path.Join(multipartDir, uploadID, "upload.json")
}

func multipartPartPath(uploadID string, partNumber int32) string {
	return path.Join(multipartDir, uploadID, "parts", fmt.Sprintf("%05d.part", partNumber))
}

func multipartETagPath(uploadID string, partNumber int32) string {
	return path.Join(multipartDir, uploadID, "parts", fmt.Sprintf("%05d.etag", partNumber))
}
