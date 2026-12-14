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
	"net"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

const (
	objectsDir        = "objects"
	metaDir           = "meta"
	tmpDir            = "tmp"
	multipartDir      = "multipart"
	defaultPresignTTL = 15 * time.Minute
	maxListKeys       = 1000
	defaultMediaType  = "application/octet-stream"
)

var (
	ErrInvalidRange = errors.New("invalid byte range")
)

type Options struct {
	RootDir       string
	SigningSecret string
	EncryptAtRest bool
	Cipher        secrets.EnvelopeCipher
	Clock         clock.Source
	Random        io.Reader
}

type objectMetadata struct {
	ContentType  string            `json:"contentType,omitempty"`
	CacheControl string            `json:"cacheControl,omitempty"`
	ETag         string            `json:"etag"`
	Size         int64             `json:"size"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	LastModified time.Time         `json:"lastModified"`
	Encrypted    bool              `json:"encrypted,omitempty"`
	KeyID        string            `json:"keyId,omitempty"`
	WrappedDEK   string            `json:"wrappedDek,omitempty"`
	ChunkSize    int               `json:"chunkSize,omitempty"`
}

// Store implements objectstore.Store and local signed-URL token handling backed by os.Root.
type Store struct {
	rootDir       string
	configuredKey []byte
	encryptAtRest bool
	cipher        secrets.EnvelopeCipher
	clock         clock.Source
	random        io.Reader

	mu         sync.RWMutex
	root       *os.Root
	signingKey []byte
}

func New(opts Options) *Store {
	var key []byte
	if opts.SigningSecret != "" {
		key = []byte(opts.SigningSecret)
	}
	return &Store{
		rootDir:       opts.RootDir,
		configuredKey: key,
		encryptAtRest: opts.EncryptAtRest,
		cipher:        opts.Cipher,
		clock:         opts.Clock,
		random:        opts.Random,
	}
}

func (s *Store) DriverName() string { return "local" }

// Open initializes the local storage root directory and os.Root handle during host Init.
func (s *Store) Open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.rootDir == "" || s.root != nil {
		return nil
	}
	if err := os.MkdirAll(s.rootDir, 0o750); err != nil {
		return fmt.Errorf("create local object storage root: %w", err)
	}
	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return fmt.Errorf("open local object storage root: %w", err)
	}
	for _, sub := range []string{objectsDir, metaDir, tmpDir, multipartDir} {
		if err := root.MkdirAll(sub, 0o750); err != nil {
			return errors.Join(fmt.Errorf("prepare local object storage subtree %s: %w", sub, err), root.Close())
		}
	}

	secret := s.configuredKey
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := io.ReadFull(entropy.Reader(s.random), secret); err != nil {
			return errors.Join(fmt.Errorf("generate local signing key: %w", err), root.Close())
		}
	}
	s.root = root
	s.signingKey = secret
	return nil
}

// Close releases the underlying os.Root descriptor during host shutdown.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	root := s.root
	s.root = nil
	s.signingKey = nil
	return root.Close()
}

func (s *Store) PutObject(ctx context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if in.Body == nil {
		return objectstore.ObjectInfo{}, errors.New("object body reader is required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ObjectInfo{}, objectstore.ErrUnavailable
	}
	return s.putLocked(ctx, in, 0)
}

func (s *Store) putLocked(ctx context.Context, in objectstore.PutInput, maxBytes int64) (objectstore.ObjectInfo, error) {
	tmpPath, err := s.tempFilePath("obj")
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	var (
		etag       string
		written    int64
		encrypted  bool
		keyID      string
		wrappedDEK string
		chunkSize  int
	)
	if s.encryptAtRest && s.cipher != nil && s.cipher.Enabled() {
		etag, written, wrappedDEK, keyID, err = writeEncryptedTempFile(ctx, s.root, tmpPath, in.Key, in.Body, maxBytes, s.cipher, s.random)
		if err != nil {
			return objectstore.ObjectInfo{}, mapLocalError("PutObject", err)
		}
		encrypted = true
		chunkSize = defaultEncChunkSize
	} else {
		etag, written, err = writeTempFile(ctx, s.root, tmpPath, in.Body, maxBytes)
		if err != nil {
			return objectstore.ObjectInfo{}, mapLocalError("PutObject", err)
		}
	}

	objPath := objectPath(in.Key)
	if err := s.root.MkdirAll(path.Dir(objPath), 0o750); err != nil {
		_ = s.root.Remove(tmpPath) // Temporary upload file is unreferenced after parent directory creation fails.
		return objectstore.ObjectInfo{}, mapLocalError("PutObject", err)
	}
	if err := s.root.Rename(tmpPath, objPath); err != nil {
		_ = s.root.Remove(tmpPath) // Temporary upload file holds uncommitted bytes after failed atomic rename.
		return objectstore.ObjectInfo{}, mapLocalError("PutObject", err)
	}

	now := clock.Now(s.clock).UTC()
	ct := strings.TrimSpace(in.ContentType)
	if ct == "" {
		ct = defaultMediaType
	}
	meta := objectMetadata{
		ContentType:  ct,
		CacheControl: in.CacheControl,
		ETag:         etag,
		Size:         written,
		Metadata:     cloneStringMap(in.Metadata),
		LastModified: now,
		Encrypted:    encrypted,
		KeyID:        keyID,
		WrappedDEK:   wrappedDEK,
		ChunkSize:    chunkSize,
	}
	if err := s.writeMetadataLocked(in.Key, meta); err != nil {
		return objectstore.ObjectInfo{}, mapLocalError("PutObject", err)
	}

	return objectstore.ObjectInfo{
		Key:          in.Key,
		Size:         written,
		ETag:         etag,
		SHA256:       etag,
		ContentType:  ct,
		LastModified: now,
	}, nil
}

func (s *Store) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.GetOutput{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.GetOutput{}, objectstore.ErrInvalidKey
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.GetOutput{}, objectstore.ErrUnavailable
	}

	f, err := s.root.Open(objectPath(in.Key))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return objectstore.GetOutput{}, objectstore.ErrNotFound
		}
		return objectstore.GetOutput{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close() // Descriptor is released immediately because stat failed before handing off ownership.
		return objectstore.GetOutput{}, err
	}
	if st.IsDir() {
		_ = f.Close() // Directory handle cannot satisfy object reads and has no buffered mutations.
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}

	info, meta := s.buildObjectInfoAndMetaLocked(in.Key, st)
	totalSize := info.Size

	if meta.Encrypted {
		start, end := int64(0), totalSize-1
		contentRange := ""
		length := totalSize
		if in.Start != nil || in.End != nil {
			var rErr error
			start, end, rErr = resolveByteRange(in.Start, in.End, totalSize)
			if rErr != nil {
				_ = f.Close() // Encrypted file handle closed before returning invalid byte range error.
				return objectstore.GetOutput{}, rErr
			}
			length = end - start + 1
			contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, totalSize)
		}
		decReader, decErr := newEncryptedRangeReadCloser(f, in.Key, meta, s.cipher, start, end)
		if decErr != nil {
			_ = f.Close() // Encrypted file handle closed after decryption setup fails.
			return objectstore.GetOutput{}, decErr
		}
		return objectstore.GetOutput{
			Body:          decReader,
			Info:          info,
			ContentLength: length,
			ContentRange:  contentRange,
		}, nil
	}

	if in.Start == nil && in.End == nil {
		return objectstore.GetOutput{
			Body:          f,
			Info:          info,
			ContentLength: totalSize,
		}, nil
	}

	start, end, err := resolveByteRange(in.Start, in.End, totalSize)
	if err != nil {
		_ = f.Close() // Read-only file handle is closed before returning invalid byte range error.
		return objectstore.GetOutput{}, err
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		_ = f.Close() // Read-only file handle is closed before returning seek error.
		return objectstore.GetOutput{}, err
	}
	length := end - start + 1
	return objectstore.GetOutput{
		Body:          &limitedReadCloser{Reader: io.LimitReader(f, length), Closer: f},
		Info:          info,
		ContentLength: length,
		ContentRange:  fmt.Sprintf("bytes %d-%d/%d", start, end, totalSize),
	}, nil
}

func (s *Store) HeadObject(ctx context.Context, key string) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ObjectInfo{}, objectstore.ErrUnavailable
	}

	st, err := s.root.Stat(objectPath(key))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return objectstore.ObjectInfo{}, objectstore.ErrNotFound
		}
		return objectstore.ObjectInfo{}, err
	}
	if st.IsDir() {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return s.buildObjectInfoLocked(key, st), nil
}

func (s *Store) DeleteObject(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ErrInvalidKey
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ErrUnavailable
	}

	if err := s.root.Remove(objectPath(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := s.root.Remove(metaPath(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) ListPrefix(ctx context.Context, prefix string, maxKeys int, continuationToken string) (objectstore.ListOutput, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ListOutput{}, err
	}
	if !validListPrefix(prefix) {
		return objectstore.ListOutput{}, objectstore.ErrInvalidKey
	}
	if maxKeys <= 0 || maxKeys > maxListKeys {
		maxKeys = maxListKeys
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return objectstore.ListOutput{}, objectstore.ErrUnavailable
	}

	var keys []string
	rootFS := s.root.FS()
	err := fs.WalkDir(rootFS, objectsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		key := strings.TrimPrefix(p, objectsDir+"/")
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		if continuationToken != "" && key <= continuationToken {
			return nil
		}
		keys = append(keys, key)
		return nil
	})
	if err != nil {
		return objectstore.ListOutput{}, err
	}

	slices.Sort(keys)
	truncated := false
	if len(keys) > maxKeys {
		keys = keys[:maxKeys]
		truncated = true
	}

	out := objectstore.ListOutput{
		Objects:   make([]objectstore.ObjectInfo, 0, len(keys)),
		Truncated: truncated,
	}
	for _, key := range keys {
		st, err := s.root.Stat(objectPath(key))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return objectstore.ListOutput{}, err
		}
		out.Objects = append(out.Objects, s.buildObjectInfoLocked(key, st))
	}
	if truncated && len(keys) > 0 {
		out.NextContinuationToken = keys[len(keys)-1]
	}
	return out, nil
}

func (s *Store) PresignPut(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}
	if in.MaxBytes < 0 {
		return objectstore.PresignGrant{}, errors.New("max bytes must be non-negative")
	}

	s.mu.RLock()
	secret := s.signingKey
	open := s.root != nil
	s.mu.RUnlock()
	if !open || len(secret) == 0 {
		return objectstore.PresignGrant{}, objectstore.ErrUnavailable
	}

	ttl := in.Expires
	if ttl <= 0 {
		ttl = defaultPresignTTL
	}
	expiresAt := clock.Now(s.clock).UTC().Add(ttl)
	token, err := signToken(secret, LocalTokenClaims{
		Action:      ActionPut,
		Key:         in.Key,
		ContentType: strings.TrimSpace(in.ContentType),
		Disposition: strings.TrimSpace(in.ContentDisposition),
		MaxBytes:    in.MaxBytes,
		ExpiresAt:   expiresAt.Unix(),
	})
	if err != nil {
		return objectstore.PresignGrant{}, err
	}

	headers := map[string]string{}
	if ct := strings.TrimSpace(in.ContentType); ct != "" {
		headers["Content-Type"] = ct
	}
	return objectstore.PresignGrant{
		URL:       s.directUploadURL(token),
		Method:    http.MethodPut,
		Headers:   headers,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *Store) PresignGet(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}

	s.mu.RLock()
	secret := s.signingKey
	open := s.root != nil
	s.mu.RUnlock()
	if !open || len(secret) == 0 {
		return objectstore.PresignGrant{}, objectstore.ErrUnavailable
	}

	ttl := in.Expires
	if ttl <= 0 {
		ttl = defaultPresignTTL
	}
	expiresAt := clock.Now(s.clock).UTC().Add(ttl)
	token, err := signToken(secret, LocalTokenClaims{
		Action:      ActionGet,
		Key:         in.Key,
		ContentType: strings.TrimSpace(in.ContentType),
		Disposition: strings.TrimSpace(in.ContentDisposition),
		ExpiresAt:   expiresAt.Unix(),
	})
	if err != nil {
		return objectstore.PresignGrant{}, err
	}

	return objectstore.PresignGrant{
		URL:       s.objectDownloadURL(token),
		Method:    http.MethodGet,
		Headers:   map[string]string{},
		ExpiresAt: expiresAt,
	}, nil
}

// VerifyAndWriteUpload validates an expiring local upload or multipart part token and writes the payload.
func (s *Store) VerifyAndWriteUpload(ctx context.Context, token string, r io.Reader, size int64) (etag string, written int64, err error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	if r == nil {
		return "", 0, errors.New("upload body reader is required")
	}
	claims, err := s.VerifyToken(token, clock.Now(s.clock))
	if err != nil {
		return "", 0, err
	}
	if claims.MaxBytes > 0 && size > claims.MaxBytes {
		return "", 0, mapLocalError("VerifyAndWriteUpload", ErrSizeExceeded)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return "", 0, objectstore.ErrUnavailable
	}

	switch claims.Action {
	case ActionPut:
		info, err := s.putLocked(ctx, objectstore.PutInput{
			Key:         claims.Key,
			Body:        r,
			Size:        size,
			ContentType: claims.ContentType,
		}, claims.MaxBytes)
		if err != nil {
			return "", 0, err
		}
		return info.ETag, info.Size, nil
	case ActionPart:
		return s.putMultipartPartLocked(ctx, claims.Key, claims.UploadID, claims.PartNumber, r, claims.MaxBytes)
	default:
		return "", 0, ErrInvalidToken
	}
}

func (s *Store) directUploadURL(token string) string {
	return "/api/v1/storage/direct/" + token
}

func (s *Store) objectDownloadURL(token string) string {
	return "/api/v1/storage/objects/" + token
}

func (s *Store) tempFilePath(prefix string) (string, error) {
	var raw [16]byte
	if _, err := io.ReadFull(entropy.Reader(s.random), raw[:]); err != nil {
		return "", err
	}
	return path.Join(tmpDir, prefix+"-"+hex.EncodeToString(raw[:])), nil
}

func (s *Store) writeMetadataLocked(key string, meta objectMetadata) error {
	encoded, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	tmpPath, err := s.tempFilePath("meta")
	if err != nil {
		return err
	}
	if err := writeAtomicBytes(s.root, tmpPath, metaPath(key), encoded); err != nil {
		return err
	}
	return nil
}

func (s *Store) buildObjectInfoLocked(key string, st fs.FileInfo) objectstore.ObjectInfo {
	info, _ := s.buildObjectInfoAndMetaLocked(key, st)
	return info
}

func (s *Store) buildObjectInfoAndMetaLocked(key string, st fs.FileInfo) (objectstore.ObjectInfo, objectMetadata) {
	info := objectstore.ObjectInfo{
		Key:          key,
		Size:         st.Size(),
		ContentType:  defaultMediaType,
		LastModified: st.ModTime().UTC(),
	}
	raw, err := s.root.ReadFile(metaPath(key))
	if err != nil {
		return info, objectMetadata{}
	}
	var meta objectMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return info, objectMetadata{}
	}
	if meta.Encrypted {
		info.Size = meta.Size
	}
	if meta.ETag != "" {
		info.ETag = meta.ETag
		if isSHA256Hex(meta.ETag) {
			info.SHA256 = meta.ETag
		}
	}
	if meta.ContentType != "" {
		info.ContentType = meta.ContentType
	}
	if !meta.LastModified.IsZero() {
		info.LastModified = meta.LastModified.UTC()
	}
	return info, meta
}

func objectPath(key string) string {
	return path.Join(objectsDir, key)
}

func metaPath(key string) string {
	return path.Join(metaDir, key+".json")
}

func validListPrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	if len(prefix) > 512 || strings.HasPrefix(prefix, "/") {
		return false
	}
	if strings.ContainsAny(prefix, "\\?#\x00\r\n") {
		return false
	}
	for _, seg := range strings.Split(prefix, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func resolveByteRange(startPtr, endPtr *int64, totalSize int64) (int64, int64, error) {
	if totalSize <= 0 {
		return 0, 0, ErrInvalidRange
	}
	var start, end int64
	if startPtr != nil {
		start = *startPtr
		if start < 0 || start >= totalSize {
			return 0, 0, ErrInvalidRange
		}
	}
	if endPtr != nil {
		end = *endPtr
		if end < start {
			return 0, 0, ErrInvalidRange
		}
		if end >= totalSize {
			end = totalSize - 1
		}
	} else {
		end = totalSize - 1
	}
	return start, end, nil
}

func writeTempFile(ctx context.Context, root *os.Root, tmpPath string, r io.Reader, maxBytes int64) (etag string, written int64, err error) {
	f, err := root.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return "", 0, err
	}
	cleanup := func() {
		_ = f.Close()            // Aborted temp file descriptor is closed prior to unlinking.
		_ = root.Remove(tmpPath) // Aborted temporary file is unreachable by any committed object key.
	}

	hasher := sha256.New()
	dst := io.MultiWriter(f, hasher)
	src := r
	if maxBytes > 0 {
		src = io.LimitReader(r, maxBytes+1)
	}
	n, err := copyWithContext(ctx, dst, src)
	if err != nil {
		cleanup()
		return "", 0, err
	}
	if maxBytes > 0 && n > maxBytes {
		cleanup()
		return "", 0, ErrSizeExceeded
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpPath) // Uncommitted temporary file is removed after close failure.
		return "", 0, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), n, nil
}

func writeAtomicBytes(root *os.Root, tmpPath, finalPath string, data []byte) error {
	f, err := root.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()            // Failed write temp descriptor is closed before cleanup removal.
		_ = root.Remove(tmpPath) // Uncommitted metadata temp file holds partial bytes only.
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()            // Failed sync temp descriptor is closed before cleanup removal.
		_ = root.Remove(tmpPath) // Uncommitted metadata temp file holds unreferenced bytes only.
		return err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpPath) // Uncommitted metadata temp file holds unreferenced bytes after close failure.
		return err
	}
	if err := root.MkdirAll(path.Dir(finalPath), 0o750); err != nil {
		_ = root.Remove(tmpPath) // Uncommitted metadata temp file is removed after directory creation failure.
		return err
	}
	if err := root.Rename(tmpPath, finalPath); err != nil {
		_ = root.Remove(tmpPath) // Uncommitted metadata temp file is removed after atomic rename failure.
		return err
	}
	return nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 32<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		nr, rErr := src.Read(buf)
		if nr > 0 {
			nw, wErr := dst.Write(buf[:nr])
			total += int64(nw)
			if wErr != nil {
				return total, wErr
			}
			if nw != nr {
				return total, io.ErrShortWrite
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				return total, nil
			}
			return total, rErr
		}
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

type limitedReadCloser struct {
	io.Reader
	io.Closer
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func mapLocalError(op string, err error) error {
	if err == nil {
		return nil
	}
	var existing *objectstore.StorageError
	if errors.As(err, &existing) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, ErrInvalidToken) || errors.Is(err, ErrTokenExpired) || errors.Is(err, objectstore.ErrNotFound) || errors.Is(err, objectstore.ErrInvalidKey) {
		return err
	}
	wrap := func(sentinel error, code string) error {
		return &objectstore.StorageError{
			Sentinel:        sentinel,
			Driver:          "local",
			Operation:       op,
			UpstreamCode:    code,
			UpstreamMessage: err.Error(),
			Cause:           err,
		}
	}
	if errors.Is(err, ErrSizeExceeded) {
		return wrap(objectstore.ErrEntityTooLarge, "LocalSizeExceeded")
	}
	if errors.Is(err, ErrInvalidPart) || errors.Is(err, ErrInvalidUploadID) {
		return wrap(objectstore.ErrMultipartInvalid, "LocalMultipartInvalid")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return wrap(objectstore.ErrTimeout, "DeadlineExceeded")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return wrap(objectstore.ErrTimeout, "IOTimeout")
	}
	if errors.Is(err, syscall.ENOSPC) {
		return wrap(objectstore.ErrStorageFull, "ENOSPC")
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "no space left") || strings.Contains(lower, "disk quota exceeded") || strings.Contains(lower, "not enough space") || strings.Contains(lower, "disk full") {
		return wrap(objectstore.ErrStorageFull, "DiskFull")
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, fs.ErrPermission) {
		return wrap(objectstore.ErrAccessDenied, "PermissionDenied")
	}
	return wrap(objectstore.ErrUnavailable, "LocalIOError")
}
