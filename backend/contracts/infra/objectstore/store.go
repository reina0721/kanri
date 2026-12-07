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
)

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

// Router resolves the active object Store and local token handler bound to a given owner ("objectstore.router@1").
type Router interface {
	For(ownerID string) (Store, error)
	LocalTokensFor(ownerID string) LocalTokenHandler
	StoreByID(storeID string) (Store, bool)
}
