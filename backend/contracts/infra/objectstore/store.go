// Package objectstore defines a vendor-neutral pluggable object storage and multipart direct-upload contract.
package objectstore

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

var (
	ErrNotFound          = errors.New("object not found")
	ErrInvalidKey        = errors.New("invalid object key")
	ErrUnavailable       = errors.New("object storage unavailable")
	ErrOwnershipMismatch = errors.New("object ownership mismatch")
	ErrEntityTooLarge    = errors.New("object exceeds storage provider size limit")
	ErrEntityTooSmall    = errors.New("object or part is smaller than storage provider minimum")
	ErrAccessDenied      = errors.New("object storage access denied")
	ErrStorageFull       = errors.New("object storage capacity exceeded")
	ErrMultipartInvalid  = errors.New("invalid or expired multipart upload state")
	ErrTimeout           = errors.New("object storage operation timed out")
	ErrThrottled         = errors.New("object storage rate limited")
	ErrMoveUnsupported   = errors.New("atomic object move unsupported")
)

// StorageError preserves structured upstream file-server/storage diagnostics while matching
// semantic sentinel errors via errors.Is so callers can log full details and surface clear messages.
type StorageError struct {
	Sentinel        error
	Driver          string
	Operation       string
	HTTPStatus      int
	UpstreamCode    string
	UpstreamMessage string
	Cause           error
}

func (e *StorageError) Error() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	if e.Driver != "" {
		b.WriteString(e.Driver)
		if e.Operation != "" {
			b.WriteByte('.')
			b.WriteString(e.Operation)
		}
		b.WriteString(": ")
	}
	if e.Sentinel != nil {
		b.WriteString(e.Sentinel.Error())
	} else {
		b.WriteString("object storage error")
	}
	if e.UpstreamCode != "" {
		b.WriteString(" (code=")
		b.WriteString(e.UpstreamCode)
		b.WriteByte(')')
	}
	if e.UpstreamMessage != "" {
		b.WriteString(": ")
		b.WriteString(e.UpstreamMessage)
	}
	return b.String()
}

func (e *StorageError) Unwrap() []error {
	if e == nil {
		return nil
	}
	var errs []error
	if e.Sentinel != nil {
		errs = append(errs, e.Sentinel)
	}
	if e.Cause != nil && e.Cause != e.Sentinel {
		errs = append(errs, e.Cause)
	}
	return errs
}

// ValidObjectKey rejects traversal segments, leading slashes, backslashes, query/fragment delimiters, and control bytes.
func ValidObjectKey(key string) bool {
	if key == "" || len(key) > 512 || strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") {
		return false
	}
	if strings.ContainsAny(key, "\\?#\x00\r\n") {
		return false
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

type PutInput struct {
	Key          string
	Body         io.Reader
	Size         int64
	ContentType  string
	CacheControl string
	Metadata     map[string]string
}

type ObjectInfo struct {
	Key          string
	Size         int64
	ETag         string
	SHA256       string // Populated only when the driver cryptographically computed the full plaintext SHA-256.
	ContentType  string
	LastModified time.Time
}

type GetInput struct {
	Key   string
	Start *int64
	End   *int64
}

type GetOutput struct {
	Body          io.ReadCloser
	Info          ObjectInfo
	ContentLength int64
	ContentRange  string
}

type PresignInput struct {
	Key                string
	Expires            time.Duration
	ContentType        string
	ContentDisposition string
	MaxBytes           int64
}

type PresignGrant struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

type MultipartInit struct {
	UploadID string
	Key      string
}

type CompletedPart struct {
	PartNumber int32
	ETag       string
}

type ListOutput struct {
	Objects               []ObjectInfo
	NextContinuationToken string
	Truncated             bool
}

type Store interface {
	DriverName() string
	PutObject(ctx context.Context, in PutInput) (ObjectInfo, error)
	GetObject(ctx context.Context, in GetInput) (GetOutput, error)
	HeadObject(ctx context.Context, key string) (ObjectInfo, error)
	DeleteObject(ctx context.Context, key string) error
	ListPrefix(ctx context.Context, prefix string, maxKeys int, continuationToken string) (ListOutput, error)
	PresignPut(ctx context.Context, in PresignInput) (PresignGrant, error)
	PresignGet(ctx context.Context, in PresignInput) (PresignGrant, error)
	InitMultipart(ctx context.Context, key, contentType string) (MultipartInit, error)
	PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (PresignGrant, error)
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []CompletedPart) (ObjectInfo, error)
	AbortMultipart(ctx context.Context, key, uploadID string) error
}

// LocalTokenClaims represents verified HMAC grant claims for local-disk object storage.
type LocalTokenClaims = struct {
	Action      string
	Key         string
	UploadID    string
	ContentType string
	Disposition string
	PartNumber  int32
	MaxBytes    int64
	ExpiresAt   int64
}

// LocalTokenHandler serves HMAC-signed local upload/download grants for local-disk blob stores.
type LocalTokenHandler interface {
	VerifyToken(token string, now time.Time) (LocalTokenClaims, error)
	VerifyAndWriteUpload(ctx context.Context, token string, r io.Reader, size int64) (etag string, written int64, err error)
	VerifyDownload(token string) (key, contentType, disposition string, err error)
	PutMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader) (etag string, err error)
}

// VolumeStats reports underlying host filesystem or bucket volume capacity when supported.
type VolumeStats struct {
	TotalBytes     int64  `json:"totalBytes"`
	FreeBytes      int64  `json:"freeBytes"`
	AvailableBytes int64  `json:"availableBytes"`
	UsedBytes      int64  `json:"usedBytes"`
	Filesystem     string `json:"filesystem,omitempty"`
	Supported      bool   `json:"supported"`
}

// IncompleteMultipart identifies an uncommitted multipart upload occupying staging storage.
type IncompleteMultipart struct {
	Key         string    `json:"key"`
	UploadID    string    `json:"uploadId"`
	InitiatedAt time.Time `json:"initiatedAt,omitempty"`
}

// Copier is an optional capability for server-side / intra-store object copy without streaming bytes through the app.
type Copier interface {
	CopyObject(ctx context.Context, srcKey, dstKey, contentType string) (ObjectInfo, error)
}

// Mover is an optional capability for atomic intra-store object relocation (e.g., O(1) local rename)
// without re-copying bytes. Drivers that cannot relocate an object safely return ErrMoveUnsupported.
type Mover interface {
	MoveObject(ctx context.Context, srcKey, dstKey, contentType string) (ObjectInfo, error)
}

// BatchDeleter is an optional capability for deleting multiple objects in one batch round-trip.
type BatchDeleter interface {
	DeleteObjects(ctx context.Context, keys []string) (int, error)
}

// VolumeStatser is an optional capability reporting physical volume capacity and free space.
type VolumeStatser interface {
	VolumeStats(ctx context.Context) (VolumeStats, error)
}

// MultipartLister is an optional capability listing incomplete multipart uploads for drift cleanup.
type MultipartLister interface {
	ListIncompleteMultiparts(ctx context.Context, prefix string, maxKeys int) ([]IncompleteMultipart, error)
}

// PartUploader is an optional capability for server-side upload of a single multipart chunk,
// enabling driver-agnostic same-origin upload relay for S3 and remote object stores.
type PartUploader interface {
	UploadPart(ctx context.Context, key, uploadID string, partNumber int32, body io.Reader, size int64) (etag string, err error)
}

// UploadModeProvider is an optional capability reporting a per-store upload transport mode override
// ("proxy", "auto", "direct", or "" to inherit global storage.quotas.uploadTransportMode).
type UploadModeProvider interface {
	UploadTransportMode() string
}

// Router resolves the active object Store and local token handler bound to a given owner ("objectstore.router@1").
type Router interface {
	For(ownerID string) (Store, error)
	LocalTokensFor(ownerID string) LocalTokenHandler
	StoreByID(storeID string) (Store, bool)
}

// MultiPoolRouter is an optional extension on Router exposing store IDs and per-store local token handlers.
type MultiPoolRouter interface {
	PrimaryStoreIDFor(ownerID string) string
	LocalTokensByID(storeID string) LocalTokenHandler
}

// AsCopier locates an optional Copier through wrapper layers implementing Unwrap().
func AsCopier(s Store) (Copier, bool) {
	for s != nil {
		if c, ok := s.(Copier); ok {
			return c, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsMover locates an optional Mover through wrapper layers implementing Unwrap().
func AsMover(s Store) (Mover, bool) {
	for s != nil {
		if m, ok := s.(Mover); ok {
			return m, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsBatchDeleter locates an optional BatchDeleter through wrapper layers implementing Unwrap().
func AsBatchDeleter(s Store) (BatchDeleter, bool) {
	for s != nil {
		if d, ok := s.(BatchDeleter); ok {
			return d, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsVolumeStatser locates an optional VolumeStatser through wrapper layers implementing Unwrap().
func AsVolumeStatser(s Store) (VolumeStatser, bool) {
	for s != nil {
		if v, ok := s.(VolumeStatser); ok {
			return v, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsMultipartLister locates an optional MultipartLister through wrapper layers implementing Unwrap().
func AsMultipartLister(s Store) (MultipartLister, bool) {
	for s != nil {
		if m, ok := s.(MultipartLister); ok {
			return m, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsPartUploader locates an optional PartUploader through wrapper layers implementing Unwrap().
func AsPartUploader(s Store) (PartUploader, bool) {
	for s != nil {
		if p, ok := s.(PartUploader); ok {
			return p, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsUploadModeProvider locates an optional UploadModeProvider through wrapper layers implementing Unwrap().
func AsUploadModeProvider(s Store) (UploadModeProvider, bool) {
	for s != nil {
		if p, ok := s.(UploadModeProvider); ok {
			return p, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}
