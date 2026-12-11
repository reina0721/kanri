// Package api exposes desktop folder synchronization client registry,
// pre-flight plan persistence, and atomic sync batch history contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound        = errors.New("sync client, plan, or batch not found")
	ErrForbidden       = errors.New("sync operation forbidden")
	ErrClientRevoked   = errors.New("desktop sync client has been revoked")
	ErrPlanExpired     = errors.New("sync plan has expired or already been committed")
	ErrInvalidInput    = errors.New("invalid sync request input")
	ErrAlreadyRolled   = errors.New("sync batch has already been rolled back")
	ErrIPDenied        = errors.New("client ip is not allowed for synchronization")
	ErrOfflineDisabled = errors.New("mobile offline cache is disabled by site policy")
	ErrLimitReached    = errors.New("offline cache session limit reached")
	ErrClientRequired  = errors.New("registered sync client id is required")
)

const (
	ConflictAbort      = "abort"
	ConflictSkip       = "skip_conflicts"
	ConflictOverwrite  = "overwrite_remote"
	ConflictKeepRename = "keep_renamed"
)

// --- Structural mirrors of spaces.sync-engine@1 unnamed struct aliases ---

type SyncManifestItem = struct {
	NodeID    string
	Path      string
	Kind      string
	VersionNo int64
	BlobHash  string
	SizeBytes int64
	MIMEType  string
	UpdatedAt int64
}

type SyncManifestPage = struct {
	SpaceID      string
	HeadRevision int64
	ACLEpoch     int64
	Items        []SyncManifestItem
	NextCursor   string
	HasMore      bool
}

type SyncChangeItem = struct {
	RevisionNo int64
	Op         string
	NodeID     string
	Kind       string
	Path       string
	OldPath    string
	VersionNo  int64
	BlobHash   string
	SizeBytes  int64
	MIMEType   string
	UpdatedAt  int64
}

type SyncChangesResult = struct {
	SpaceID            string
	FromRevision       int64
	HeadRevision       int64
	ACLEpoch           int64
	ACLChanged         bool
	FullResyncRequired bool
	Changes            []SyncChangeItem
}

type SyncPushOp = struct {
	Op            string
	Path          string
	OldPath       string
	NodeID        string
	BaseVersionNo int64
	BlobHash      string
	SizeBytes     int64
	MIMEType      string
}

type SyncConflict = struct {
	Op              string
	Path            string
	Reason          string
	RemoteNodeID    string
	RemoteVersionNo int64
	RemoteBlobHash  string
}

type SyncDenied = struct {
	Op     string
	Path   string
	Reason string
}

type SyncPlanInput = struct {
	SpaceID      string
	AccountID    string
	SuperAdmin   bool
	BaseRevision int64
	Operations   []SyncPushOp
}

type SyncPlanResult = struct {
	SpaceID       string
	HeadRevision  int64
	ACLEpoch      int64
	AcceptedOps   []SyncPushOp
	MissingHashes []string
	Conflicts     []SyncConflict
	DeniedOps     []SyncDenied
}

type SyncCommitInput = struct {
	SpaceID        string
	AccountID      string
	SuperAdmin     bool
	ClientID       string
	Summary        string
	ConflictPolicy string
	Operations     []SyncPushOp
	Now            int64
}

type SyncCommitResult = struct {
	SpaceID       string
	RevisionNo    int64
	ACLEpoch      int64
	AddedCount    int
	ModifiedCount int
	MovedCount    int
	DeletedCount  int
	SkippedCount  int
	RenamedPaths  map[string]string
	Conflicts     []SyncConflict
	DeniedOps     []SyncDenied
}

type SyncEngine interface {
	GetSyncManifest(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int) (SyncManifestPage, error)
	GetSyncChanges(ctx context.Context, spaceID, accountID string, superAdmin bool, sinceRevision, clientACLEpoch int64, limit int) (SyncChangesResult, error)
	PlanSyncPush(ctx context.Context, in SyncPlanInput) (SyncPlanResult, error)
	CommitSyncPush(ctx context.Context, in SyncCommitInput) (SyncCommitResult, error)
	RollbackSyncRevision(ctx context.Context, spaceID string, revisionNo int64, accountID string, superAdmin bool, now int64) (int64, error)
}

// --- Structural mirrors of blobs.store@1 unnamed struct aliases ---

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type PresignedGrant = struct {
	URL       string
	Method    string
	Headers   map[string]string
	Token     string
	ExpiresAt int64
}

type CreateUploadInput = struct {
	AccountID      string
	ExpectedSHA256 string
	SizeBytes      int64
	MIMEType       string
	Multipart      bool
	Now            int64
}

type UploadSessionOut = struct {
	AlreadyExists bool
	Blob          *BlobInfo
	UploadID      string
	Mode          string
	UploadGrant   *PresignedGrant
	ExpiresAt     int64
}

type BlobUploader interface {
	CreateUploadSession(ctx context.Context, in CreateUploadInput) (UploadSessionOut, error)
}

// --- Domain entities owned by sync/desktop ---

type SpaceCursor struct {
	LastRevision int64
	LastACLEpoch int64
	UpdatedAt    int64
}

type SyncClient struct {
	ClientID              string
	AccountID             string
	DeviceName            string
	DeviceKind            string // "desktop" | "mobile"
	Platform              string // "windows" | "macos" | "linux" | "ios" | "android"
	OSVersion             string
	Arch                  string
	AppVersion            string
	RootPathHint          string
	FSCapabilities        []string
	SpaceIDs              []string
	Cursors               map[string]SpaceCursor
	LastIP                string
	LastSeenAt            int64
	CreatedAt             int64
	RevokedAt             *int64
	RemoteWipePending     bool
	RemoteWipeRequestedAt *int64
}

type RegisterClientInput struct {
	ClientID       string
	AccountID      string
	DeviceName     string
	DeviceKind     string
	Platform       string
	OSVersion      string
	Arch           string
	AppVersion     string
	RootPathHint   string
	FSCapabilities []string
	SpaceIDs       []string
	LastIP         string
	Now            int64
}

type OfflineSession struct {
	SessionID      string
	ClientID       string
	AccountID      string
	SpaceID        string
	NodeIDs        []string
	ACLEpoch       int64
	KeyFingerprint string
	CreatedAt      int64
	LastHeartbeat  int64
	ExpiresAt      int64
	RevokedAt      *int64
}

type CreateOfflineSessionInput struct {
	ClientID       string
	AccountID      string
	SpaceID        string
	NodeIDs        []string
	ACLEpoch       int64
	KeyFingerprint string
	MaxSessions    int
	TTLDays        int
	Now            int64
}

type OfflineHeartbeatResult struct {
	SessionID       string
	Active          bool
	WipeRequired    bool
	Reason          string
	CurrentACLEpoch int64
	ExpiresAt       int64
}

type SyncPlanRecord struct {
	PlanID       string
	SpaceID      string
	AccountID    string
	ClientID     string
	BaseRevision int64
	HeadRevision int64
	ACLEpoch     int64
	Operations   []SyncPushOp
	MissingCount int
	CommittedAt  *int64
	CreatedAt    int64
	ExpiresAt    int64
}

type SyncBatchRecord struct {
	BatchID            string
	SpaceID            string
	ClientID           string
	AccountID          string
	RevisionNo         int64
	Summary            string
	ConflictPolicy     string
	AddedCount         int
	ModifiedCount      int
	MovedCount         int
	DeletedCount       int
	SkippedCount       int
	CreatedAt          int64
	RolledBackAt       *int64
	RollbackRevisionNo *int64
}

type AdminClientFilter struct {
	AccountID      string
	Query          string
	Platform       string
	DeviceKind     string
	IncludeRevoked bool
	Page           int
	PageSize       int
}

// AdminClientSearcher optionally extends Store with server-side search and platform filtering.
type AdminClientSearcher interface {
	SearchAdminClients(ctx context.Context, filter AdminClientFilter) ([]SyncClient, int64, error)
}

type Store interface {
	RegisterClient(ctx context.Context, in RegisterClientInput) (SyncClient, error)
	ListClientsForAccount(ctx context.Context, accountID string, includeRevoked bool) ([]SyncClient, error)
	AdminListClients(ctx context.Context, accountID string, includeRevoked bool, page, pageSize int) ([]SyncClient, int64, error)
	CountClients(ctx context.Context) (int64, error)
	VerifyActiveClient(ctx context.Context, clientID, accountID string, now int64) error
	UpdateClientCursor(ctx context.Context, clientID, accountID, spaceID string, lastRevision, lastACLEpoch, now int64) (SyncClient, error)
	RevokeClient(ctx context.Context, clientID, callerAccountID string, allowAny bool, now int64) error
	RevokeAllClientsForAccount(ctx context.Context, accountID string, now int64) error
	SavePlan(ctx context.Context, plan SyncPlanRecord) (SyncPlanRecord, error)
	GetPlan(ctx context.Context, spaceID, planID, accountID string, now int64) (SyncPlanRecord, error)
	MarkPlanCommitted(ctx context.Context, planID string, now int64) error
	RecordBatch(ctx context.Context, batch SyncBatchRecord) (SyncBatchRecord, error)
	ListBatches(ctx context.Context, spaceID string, page, pageSize int) ([]SyncBatchRecord, int64, error)
	GetBatch(ctx context.Context, spaceID, batchID string) (SyncBatchRecord, error)
	MarkBatchRolledBack(ctx context.Context, spaceID, batchID string, rollbackRevNo, now int64) error
	RequestRemoteWipe(ctx context.Context, clientID, callerAccountID string, allowAny bool, now int64) error
	RecordClientLastIP(ctx context.Context, clientID, clientIP string, now int64)
	CreateOfflineSession(ctx context.Context, in CreateOfflineSessionInput) (OfflineSession, error)
	ListOfflineSessions(ctx context.Context, accountID string) ([]OfflineSession, error)
	GetOfflineSession(ctx context.Context, sessionID, accountID string) (OfflineSession, error)
	HeartbeatOfflineSession(ctx context.Context, sessionID, accountID string, currentACLEpoch, now int64) (OfflineHeartbeatResult, error)
	DeleteOfflineSession(ctx context.Context, sessionID, accountID string) error
}
