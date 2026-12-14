// Package api exposes content-addressable blob storage and controlled
// preview/download grant contracts.
package api

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var (
	ErrNotFound          = errors.New("blob or upload session not found")
	ErrInvalidHash       = errors.New("invalid sha256 digest")
	ErrHashMismatch      = errors.New("uploaded content sha256 or size mismatch")
	ErrSizeExceeded      = errors.New("file size exceeds configured limit")
	ErrInvalidInput      = errors.New("invalid storage input")
	ErrOwnershipMismatch = errors.New("upload session does not belong to caller")
	ErrSessionClosed     = errors.New("upload session already closed or expired")
	ErrInvalidToken      = errors.New("invalid or expired stream token")
	ErrContentTooLarge   = errors.New("blob exceeds inline text read limit")
	ErrUnavailable       = errors.New("storage backend unavailable")
	ErrIngestionBlocked  = errors.New("blob upload blocked by security or content policy")
	ErrQuarantined       = errors.New("blob upload was quarantined pending administrator review")
)

const (
	UploadModeSingle    = "single"
	UploadModeMultipart = "multipart"

	StreamActionPreview  = "preview"
	StreamActionDownload = "download"

	RelayActionPut  = "relay_put"
	RelayActionPart = "relay_part"
)

// BlobInfo is an unnamed struct alias exposed across leaves without Go imports.
type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

// PresignedGrant is an unnamed struct alias for upload/preview/download grants.
type PresignedGrant = struct {
	URL       string
	Method    string
	Headers   map[string]string
	Token     string
	ExpiresAt int64
}

// CompletedPart identifies one uploaded multipart chunk.
type CompletedPart = struct {
	PartNumber int32
	ETag       string
}

// CreateUploadInput opens a CAS upload session for a single file or multipart upload.
type CreateUploadInput = struct {
	AccountID      string
	ExpectedSHA256 string
	SizeBytes      int64
	MIMEType       string
	Multipart      bool
	Now            int64
}

// UploadSessionOut reports either an instant-dedup hit or an open upload session.
type UploadSessionOut = struct {
	AlreadyExists bool
	Blob          *BlobInfo
	UploadID      string
	Mode          string
	UploadGrant   *PresignedGrant
	ExpiresAt     int64
}

// UploadSessionStatus reports open/completed status and acknowledged multipart chunks for resumption.
type UploadSessionStatus = struct {
	UploadID          string
	ExpectedSHA256    string
	ExpectedSizeBytes int64
	MIMEType          string
	Mode              string
	Status            string
	UploadedParts     []CompletedPart
	CreatedAt         int64
	ExpiresAt         int64
}

// StreamGrantInput mints a short-lived controlled preview or download token.
type StreamGrantInput = struct {
	SHA256        string
	Filename      string
	MIMEType      string
	AccountID     string
	WatermarkText string
	TTL           time.Duration
}

// ShareStreamInput identifies the version and share visit that authorize a single stream.
type ShareStreamInput = struct {
	Action, SHA256, Filename, MIMEType, AccountID, WatermarkText, ShareID, ViewID, NodeID string
	VersionNo                                                                             int64
	TTL                                                                                   time.Duration
	RequireConversion                                                                     bool
	ShareRevision                                                                         int64
}

type ShareStreamCheck = struct {
	ShareID, ViewID, NodeID, Action, SHA256, AccountID, SessionID, ClientIP, VisitorToken string
	VersionNo                                                                             int64
	ShareRevision                                                                         int64
	RequireConversion                                                                     bool
	Filename, MIMEType                                                                    string
}

type ShareStreamClaims struct {
	StreamClaims
	ShareID, ViewID, NodeID string
	VersionNo               int64
	RequireConversion       bool
	ShareRevision           int64
}

type ShareGrants interface {
	IssueShareStream(ctx context.Context, in ShareStreamInput) (PresignedGrant, error)
	VerifyShareStream(token, action string, now time.Time) (ShareStreamClaims, error)
}

// StreamClaims represents a verified preview or download token.
type StreamClaims = struct {
	Action        string
	SHA256        string
	Filename      string
	MIMEType      string
	AccountID     string
	WatermarkText string
	ExpiresAt     int64
}

// GCSweepResult summarizes one two-phase orphan garbage collection pass.
type GCSweepResult = struct {
	MarkedPending  int64
	Restored       int64
	Deleted        int64
	ReclaimedBytes int64
}

// GCStats summarizes active vs orphan-pending CAS blobs and GC configuration.
type GCStats = struct {
	ReadyBlobCount       int64
	ReadyBytes           int64
	PendingGCCount       int64
	PendingGCBytes       int64
	OldestPendingAt      *int64
	GCGraceHours         int
	GCSweepIntervalHours int
}

// GlobalPhysicalStats summarizes physical deduplicated blob consumption across the CAS store.
type GlobalPhysicalStats = struct {
	UniquePhysicalBytes int64
	BlobCount           int64
}

// Store is the core CAS blob & upload session port ("blobs.store@1").
type Store interface {
	StatBlobs(ctx context.Context, hashes []string) (map[string]BlobInfo, error)
	GetBlob(ctx context.Context, sha256 string) (BlobInfo, bool, error)
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
	CreateUploadSession(ctx context.Context, in CreateUploadInput) (UploadSessionOut, error)
	GetUploadSession(ctx context.Context, accountID, uploadID string, now int64) (UploadSessionStatus, error)
	PresignUploadPart(ctx context.Context, accountID, uploadID string, partNumber int32, now int64) (PresignedGrant, error)
	AckUploadPart(ctx context.Context, accountID, uploadID string, partNumber int32, etag string, now int64) error
	CompleteUploadSession(ctx context.Context, accountID, uploadID string, parts []CompletedPart, now int64) (BlobInfo, error)
	AbortUploadSession(ctx context.Context, accountID, uploadID string, now int64) error
	RunGCSweep(ctx context.Context, referenced map[string]struct{}, grace time.Duration, now int64) (GCSweepResult, error)
	GCStats(ctx context.Context) (GCStats, error)
	GlobalPhysicalStats(ctx context.Context) (GlobalPhysicalStats, error)
}

// OrphanCleanupResult summarizes one orphan & stale staging cleanup run on a blob pool.
type OrphanCleanupResult = struct {
	DeletedObjects    int64
	ReclaimedBytes    int64
	AbortedMultiparts int64
}

// InventoryManager exposes multi-pool placement ledger, drift inventory scanning,
// orphan cleanup, and GC mobility lease coordination ("blobs.inventory@1").
type InventoryManager interface {
	ScanStoreInventory(ctx context.Context, storeID string, st objectstore.Store, now int64) (storage.BlobCompositionStats, error)
	GetStoreInventorySnapshot(ctx context.Context, storeID string) (storage.BlobCompositionStats, int64, bool, error)
	CleanupStoreOrphans(ctx context.Context, storeID string, st objectstore.Store, grace time.Duration, now int64) (OrphanCleanupResult, error)
	ListKnownBlobs(ctx context.Context, afterSHA256 string, limit int) ([]BlobInfo, error)
	ListPlacedHashes(ctx context.Context, storeID string) (map[string]struct{}, error)
	RecordPlacement(ctx context.Context, sha256, storeID string, sizeBytes int64, now int64) error
	DeletePlacement(ctx context.Context, sha256, storeID string) error
	AcquireMobilityLease(ctx context.Context, leaseID, storeID string, ttl time.Duration, now int64) error
	ReleaseMobilityLease(ctx context.Context, leaseID string) error
}

// HintedGrants is an optional extension on Grants/ShareGrants returning the 0-RTT storeId hint embedded in tokens.
type HintedGrants interface {
	VerifyStreamTokenHinted(token string, expectedAction string, now time.Time) (StreamClaims, []string, string, error)
	VerifyShareStreamHinted(token string, expectedAction string, now time.Time) (ShareStreamClaims, string, error)
}

// PDFExportGrants is an optional extension on Grants issuing and verifying download tokens
// that stream an Office document converted to PDF under full DLP, CIDR, and watermark controls.
type PDFExportGrants interface {
	IssuePDFExportGrantWithCIDRs(ctx context.Context, in StreamGrantInput, allowedCIDRs []string) (PresignedGrant, error)
	VerifyStreamTokenWithExport(token string, expectedAction string, now time.Time) (StreamClaims, []string, string, bool, error)
}

// StreamTokenMeta carries optional verified grant flags alongside StreamClaims.
type StreamTokenMeta = struct {
	AllowedCIDRs         []string
	StoreID              string
	ExportPDF            bool
	RawSource            bool
	AllowClientWatermark bool
}

// RawPreviewGrants is an optional extension on Grants supporting raw-source client preview
// tokens (e.g., browser-native .docx rendering when policy allows) and tiered client-overlay
// preview tokens without altering structural blobs.grants@1 types.
type RawPreviewGrants interface {
	IssueRawPreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueTieredPreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	VerifyStreamTokenMeta(token string, expectedAction string, now time.Time) (StreamClaims, StreamTokenMeta, error)
}

// RelayUploadClaims represents verified HMAC grant claims for driver-agnostic same-origin upload relay.
type RelayUploadClaims = struct {
	Action           string
	UploadID         string
	StoreID          string
	Key              string
	ProviderUploadID string
	PartNumber       int32
	ContentType      string
	MaxBytes         int64
	ExpiresAt        int64
}

// RelayUploadStore is an optional extension on Store supporting driver-agnostic same-origin
// upload relay tokens and auto-mode fallback grants without altering structural blobs.store@1 types.
type RelayUploadStore interface {
	EffectiveUploadTransportMode(ctx context.Context) string
	VerifyRelayUploadToken(token string, now time.Time) (RelayUploadClaims, error)
	IssueRelayUploadGrant(ctx context.Context, accountID, uploadID string, partNumber int32, now int64) (PresignedGrant, error)
}

// BlobOpener is an optional extension on Store providing zero-buffering streaming reads
// for streaming ZIP archive downloads without altering structural blobs.store@1 types.
type BlobOpener interface {
	OpenBlob(ctx context.Context, sha256 string) (io.ReadCloser, BlobInfo, error)
}

// BlobRangeOpener is an optional extension on Store providing zero-buffering HTTP Range
// reads directly from object storage for cached linearized PDF preview streaming.
type BlobRangeOpener interface {
	OpenBlobRange(ctx context.Context, sha256 string, offset, length int64) (io.ReadCloser, BlobInfo, error)
}

// UploadTimeoutProvider is an optional extension on Store returning the active
// hot-reloaded streaming upload/completion/download deadline from storage.quotas.
type UploadTimeoutProvider interface {
	EffectiveUploadTimeout(ctx context.Context) time.Duration
}

// QuarantinedBlob is an unnamed struct alias exposed via blobs.quarantine@1.
type QuarantinedBlob = struct {
	SHA256    string
	SizeBytes int64
	MIMEType  string
	Reason    string
	CreatedBy string
	CreatedAt int64
	UpdatedAt int64
}

// QuarantineManager is exposed as blobs.quarantine@1 for access/dlp admin triage.
type QuarantineManager interface {
	ListQuarantinedBlobs(ctx context.Context, limit int) ([]QuarantinedBlob, error)
	ReleaseQuarantinedBlob(ctx context.Context, sha256 string, now int64) error
	PurgeQuarantinedBlob(ctx context.Context, sha256 string) error
}

// Grants mints and verifies physically isolated preview vs download tokens ("blobs.grants@1").
type Grants interface {
	IssuePreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueDownloadGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueDownloadGrantWithCIDRs(ctx context.Context, in StreamGrantInput, allowedCIDRs []string) (PresignedGrant, error)
	VerifyStreamToken(token string, expectedAction string, now time.Time) (StreamClaims, error)
	VerifyStreamTokenWithCIDRs(token string, expectedAction string, now time.Time) (StreamClaims, []string, error)
}
