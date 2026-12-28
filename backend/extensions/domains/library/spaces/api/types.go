// Package api exposes knowledge space, tree, versioning, trash, sharing,
// and desktop sync engine contracts.
package api

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound             = errors.New("space or node not found")
	ErrForbidden            = errors.New("permission denied")
	ErrConflict             = errors.New("version or name conflict")
	ErrSlugTaken            = errors.New("space slug already exists")
	ErrInvalidInput         = errors.New("invalid space or node input")
	ErrInvalidName          = errors.New("filename violates cross-platform naming rules")
	ErrNotAFolder           = errors.New("target node is not a folder")
	ErrNotAFile             = errors.New("target node is not a file")
	ErrMoveIntoSelf         = errors.New("cannot move folder into itself or a descendant")
	ErrContentTooLarge      = errors.New("file exceeds inline text size limit")
	ErrBlobMissing          = errors.New("referenced content blob does not exist")
	ErrShareUnauthorized    = errors.New("share password required or invalid")
	ErrShareExpired         = errors.New("share link has expired or reached its limit")
	ErrQuotaExceeded        = errors.New("storage quota exceeded")
	ErrApprovalRequired     = errors.New("directory requires publish approval before modifying files")
	ErrStepUpRequired       = errors.New("step-up 2fa verification required for this download")
	ErrDownloadIPDenied     = errors.New("client ip is not allowed to download this file")
	ErrNodeLocked           = errors.New("file is currently checked out by another user")
	ErrPublicSharesDisabled = errors.New("public share links are disabled by administrator policy")
	ErrLegalHoldActive      = errors.New("operation blocked by an active legal hold preservation order")
	ErrWORMProtected        = errors.New("operation blocked by an active WORM retention policy")
	ErrBatchLimitExceeded              = errors.New("batch operation exceeds configured item limit")
	ErrZipLimitExceeded                = errors.New("archive exceeds configured file count or byte limit")
	ErrInvalidZipToken                 = errors.New("invalid or expired archive download token")
	ErrSensitivityShareForbidden       = errors.New("sharing is forbidden by document sensitivity label")
	ErrSensitivityPublicShareForbidden = errors.New("public sharing is forbidden by document sensitivity label")
	ErrSensitivityDownloadDisabled     = errors.New("downloading is disabled by document sensitivity label")
	ErrImportDisabled                  = errors.New("knowledge base import is disabled")
	ErrUserSpaceQuotaExceeded          = errors.New("user has reached the maximum number of spaces allowed")
	ErrInvalidTeam                     = errors.New("referenced team does not exist")
	ErrTargetAccountInactive           = errors.New("target account is not active")
	ErrIngestionBlocked                = errors.New("file content blocked by security or DLP policy")
	ErrQuarantined                     = errors.New("file content quarantined by security scan")
	ErrIdempotencyMismatch             = errors.New("idempotency key reused with different content")
)

const (
	NodeKindFolder   = "folder"
	NodeKindFile     = "file"
	NodeKindShortcut = "shortcut"

	SpaceKindTeam     = "team"
	SpaceKindPersonal = "personal"

	GovernanceCollaborativeLive  = "collaborative_live"
	GovernanceControlledCheckout = "controlled_checkout_publish"

	SortModeManual  = "manual"
	SortModeName    = "name"
	SortModeUpdated = "updated"

	SourceWebUpload   = "web_upload"
	SourceWebEdit     = "web_edit"
	SourceWebOrganize = "web_organize"
	SourceDesktopSync = "desktop_sync"
	SourceRestore     = "restore"
	SourceAPI         = "api"

	ShareModePreviewOnly  = "preview_only"
	ShareModePreviewAndDL = "preview_and_download"

	ShareScopeInternal = "internal"
	ShareScopePublic   = "public"

	SyncOpMkdir      = "mkdir"
	SyncOpUpsertFile = "upsert_file"
	SyncOpMove       = "move"
	SyncOpDelete     = "delete"

	ConflictAbort      = "abort"
	ConflictSkip       = "skip_conflicts"
	ConflictOverwrite  = "overwrite_remote"
	ConflictKeepRename = "keep_renamed"
)

// NodeMeta is the unnamed struct alias exposed via spaces.node-lookup@1 for access/acl.
type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

// SpaceMeta is an unnamed struct alias exposed via spaces.node-lookup@1 for access/acl
// governance (owner protection, owner-team implicit management, and space name hydration).
type SpaceMeta = struct {
	Exists         bool
	SpaceID        string
	Slug           string
	Name           string
	OwnerAccountID string
	OwnerTeamID    string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

// SpaceMetaLookup optionally extends NodeLookup (spaces.node-lookup@1).
type SpaceMetaLookup interface {
	LookupSpaceMeta(ctx context.Context, spaceID string) (SpaceMeta, error)
	BatchSpaceNames(ctx context.Context, spaceIDs []string) (map[string]string, error)
}

type MaintenanceOps interface {
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
	PurgeExpiredTrash(ctx context.Context, now int64) (int64, error)
	ReconcileAllUsage(ctx context.Context, now int64) (int64, error)
}

// NodeDetail is an unnamed struct alias exposed via spaces.metadata-reader@1.
type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

// SpaceBrief is an unnamed struct alias exposed via spaces.metadata-reader@1.
type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type WatermarkRenderer interface {
	RenderViewerWatermark(ctx context.Context, template, spaceName, fileName, accountID string, uid int64, clientIP string, now time.Time) string
}

// MetadataReader is exposed as spaces.metadata-reader@1 with zero cross-domain dependencies.
type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
	ListSpaceFileNodes(ctx context.Context, spaceID, cursor string, limit int) ([]NodeDetail, string, error)
	ListActiveSpaceIDs(ctx context.Context) ([]string, error)
}

// CommitFileInput is an unnamed struct alias consumed by spaces.version-writer@1.
type CommitFileInput = struct {
	SpaceID        string
	NodeID         string // empty creates a new file under ParentID
	ParentID       string
	Name           string
	BaseVersionNo  int64
	BlobHash       string
	MIMEType       string
	ChangeNote     string
	Source         string
	ActorAccountID string
	Now            int64
}

// CommitFileResult is an unnamed struct alias returned by spaces.version-writer@1.
type CommitFileResult = struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

// VersionWriter is exposed as spaces.version-writer@1 for approvals and collab archival.
type VersionWriter interface {
	CommitFileVersion(ctx context.Context, in CommitFileInput) (CommitFileResult, error)
}

type SpaceUsage struct {
	SpaceID             string
	Slug                string
	Name                string
	OwnerTeamID         string
	QuotaBytes          int64
	EffectiveQuotaBytes int64
	QuotaWarningPercent int
	LogicalUsedBytes    int64
	TrashUsedBytes      int64
	HistoryUsedBytes    int64
	UniquePhysicalBytes int64
	TotalLogicalBytes   int64
	UsagePercent        float64
	WarningTriggered    bool
	UsageReconciledAt   int64
	FileCount           int64
	FolderCount         int64
}

type GlobalStorageUsage struct {
	TotalSpaces         int64
	LogicalUsedBytes    int64
	TrashUsedBytes      int64
	HistoryUsedBytes    int64
	UniquePhysicalBytes int64
	BlobCount           int64
	GlobalQuotaBytes    int64
	WarningPercent      int
	UsagePercent        float64
	WarningTriggered    bool
	DeduplicationRatio  float64
}

type DepartmentStorageUsage struct {
	TeamID                     string
	Slug                       string
	Name                       string
	Kind                       string
	ParentTeamID               string
	MemberCount                int64
	SpaceCount                 int64
	DirectLogicalBytes         int64
	DirectTrashBytes           int64
	DirectHistoryBytes         int64
	DirectUniquePhysicalBytes  int64
	SubtreeLogicalBytes        int64
	SubtreeTrashBytes          int64
	SubtreeHistoryBytes        int64
	SubtreeUniquePhysicalBytes int64
}

type SpaceGovernanceHealth struct {
	Status string
	Issues []string
}

type SpaceGovernanceSummaryStats struct {
	TotalActive      int64
	DepartmentOwned  int64
	CoGoverned       int64
	Independent      int64
	PublicOpen       int64
	OrphanCount      int64
	WarningCount     int64
	NeedsAttention   int64
}

type AdminSpaceFilter struct {
	Query       string
	Status      string // "all" | "active" | "archived"
	Ownership   string // "all" | "department" | "co_governed" | "independent"
	Health      string // "all" | "healthy" | "needs_attention" | "orphan" | "warning"
	OwnerTeamID string
}

type InitialTeamGrant = struct {
	TeamID          string
	PresetKey       string
	TeamRoleScope   string
	IncludeSubteams *bool
}

type Space struct {
	SpaceID                   string
	Slug                      string
	Name                      string
	Description               string
	Icon                      string
	SpaceKind                 string
	EditingGovernanceMode     string
	Cover                     string
	HomeAnnouncement          string
	DefaultSortMode           string
	HeadRevision              int64
	ACLEpoch                  int64
	TrashRetentionDays        int
	MaxFileSizeBytes          int64
	WatermarkEnabled          bool
	WatermarkOnDownload       bool
	WatermarkTemplate         string
	DefaultSensitivityLabelID string
	UploadIgnorePatterns      string
	UploadIgnorePresets       []string
	UploadIgnoreEnforced      bool
	OwnerAccountID            string
	OwnerAccountStatus        string
	OwnerTeamID               string
	CoOwnerTeamIDs            []string
	PublicAccessLevel         string
	GovernanceHealth          *SpaceGovernanceHealth
	QuotaBytes                int64
	QuotaWarningPercent       int
	LogicalUsedBytes          int64
	TrashUsedBytes            int64
	HistoryUsedBytes          int64
	UniquePhysicalBytes       int64
	UsageReconciledAt         int64
	FileCount                 int64
	FolderCount               int64
	ArchivedAt                *int64
	CreatedAt                 int64
	UpdatedAt                 int64
	EffectiveCaps             []string
}

type Node struct {
	NodeID           string
	SpaceID          string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	ETag               string
	Tags               []string
	SensitivityLabelID string
	OwnerAccountID     string
	LifecycleStatus  string
	EffectiveAt      *int64
	ReviewCycleDays  int
	NextReviewAt     *int64
	LastReviewedAt   *int64
	LastReviewedBy   string
	CustomProperties map[string]any
	CreatedBy        string
	CreatedAt        int64
	UpdatedBy        string
	UpdatedAt        int64
	DeletedAt        *int64
	DeletedBy        string
	OriginalParentID string
	OriginalPath     string
	Path             string
	Snippet          string
	Score            float64
	TraverseOnly     bool
	EffectiveCaps    []string
	TargetSpaceID    string
	TargetNodeID     string
	TargetMissing    bool
	TargetName       string
	TargetKind       string
	TargetPreviewKind string
	SortRank         string
	PinnedAt         *int64
	Icon             string
	Cover            string
	HasChildren      bool
}

type SearchFilters struct {
	Tags            []string
	MIMEPrefix      string
	UpdatedAfter    int64
	UpdatedBefore   int64
	UpdatedBy       string
	OwnerAccountID  string
	LifecycleStatus string
	ReviewDueBefore int64
	Properties      []string
	MinBytes        int64
	MaxBytes        int64
}

type Breadcrumb struct {
	NodeID       string
	Name         string
	TraverseOnly bool
}

type NodeVersion struct {
	VersionID      string
	SpaceID        string
	NodeID         string
	VersionNo      int64
	RevisionNo     int64
	BlobHash       string
	SizeBytes      int64
	MIMEType       string
	ActorAccountID string
	Source         string
	ChangeNote     string
	CreatedAt      int64
}

type DiffLine struct {
	Op      string // equal | insert | delete
	Text    string
	OldLine int
	NewLine int
}

type VersionDiff struct {
	NodeID      string
	FromVersion int64
	ToVersion   int64
	Lines       []DiffLine
}

type RevisionChange = struct {
	Op          string
	NodeID      string
	Kind        string
	Path        string
	OldPath     string
	ParentID    string
	OldParentID string
	VersionNo   int64
	OldBlobHash string
	NewBlobHash string
	SizeBytes   int64
}

type SpaceRevision struct {
	SpaceID        string
	RevisionNo     int64
	ActorAccountID string
	Source         string
	ClientID       string
	Summary        string
	Changes        []RevisionChange
	CreatedAt      int64
}

type PreviewSession struct {
	NodeID           string
	VersionNo        int64
	Filename         string
	MIMEType         string
	PreviewKind      string
	SizeBytes        int64
	StreamURL        string
	RawStreamURL     string
	ExpiresAt        int64
	WatermarkEnabled bool
	WatermarkText    string
	CanDownload      bool
}

type DownloadSession struct {
	NodeID      string
	VersionNo   int64
	Filename    string
	MIMEType    string
	SHA256      string
	SizeBytes   int64
	DownloadURL string
	ExpiresAt   int64
}

type TextContent struct {
	WatermarkEnabled bool
	WatermarkText    string
	NodeID           string
	VersionNo        int64
	Name             string
	MIMEType         string
	PreviewKind      string
	SizeBytes        int64
	Content          string
	CanEdit          bool
	CanDownload      bool
}

type ShareLink struct {
	Revision          int64
	AttachmentNodeIDs []string
	ShareID           string
	SpaceID           string
	NodeID            string
	Mode              string
	AccessScope       string
	HasPassword       bool
	Token             string
	ExpiresAt         *int64
	MaxViews          int64
	ViewCount         int64
	CreatedBy         string
	CreatedAt         int64
	RevokedAt         *int64
}

type ShareAccessResult struct {
	ViewToken        string
	ViewExpiresAt    int64
	ShareID          string
	SpaceID          string
	NodeID           string
	Name             string
	Kind             string
	Mode             string
	MIMEType         string
	PreviewKind      string
	SizeBytes        int64
	PreviewURL       string
	RawStreamURL     string
	DownloadURL      string
	ExpiresAt        int64
	StreamExpiresAt  int64
	WatermarkEnabled bool
	WatermarkText    string
}

type ShareInfo struct {
	ShareID          string
	AccessScope      string
	Mode             string
	RequiresAuth     bool
	RequiresPassword bool
	Expired          bool
	Kind             string
	Name             string
	ExpiresAt        *int64
	MaxViews         int64
	ViewCount        int64
}

type ShareNodeItem struct {
	NodeID      string
	ParentID    string
	Name        string
	Kind        string
	SizeBytes   int64
	MIMEType    string
	PreviewKind string
	UpdatedAt   int64
}

type RecentActivityItem struct {
	SpaceID        string
	SpaceName      string
	RevisionNo     int64
	ActorAccountID string
	Source         string
	Summary        string
	NodeID         string
	NodeName       string
	Op             string
	CreatedAt      int64
}

type Bookmark struct {
	AccountID string
	SpaceID   string
	SpaceName string
	NodeID    string
	NodeName  string
	NodeKind  string
	CreatedAt int64
}

type Actor struct {
	ShareAdmission ShareAdmission
	AccountID      string
	UID            int64
	SessionID      string
	ClientIP       string
	DisplayName    string
	Email          string
	SuperAdmin     bool
	Watermark      string
	HasScope       func(string) bool
}

func (a Actor) ScopeAllowed(scope string) bool {
	if a.HasScope == nil {
		return true
	}
	return a.HasScope(scope)
}

type CreateSpaceInput struct {
	Slug                string
	Name                string
	Description         string
	Icon                string
	EditingGovernanceMode string
	TrashRetentionDays  int
	MaxFileSizeBytes    int64
	WatermarkEnabled          bool
	WatermarkOnDownload       bool
	WatermarkTemplate         string
	DefaultSensitivityLabelID string
	UploadIgnorePatterns      string
	UploadIgnorePresets       []string
	UploadIgnoreEnforced      bool
	OwnerTeamID               string
	CoOwnerTeamIDs            []string
	OwnerTeamMemberPreset     string
	PublicAccessPreset        string
	SharedTeamGrants          []InitialTeamGrant
	QuotaBytes                int64
	QuotaWarningPercent       int
	BlueprintID               string
	BypassUserQuota           bool
	Actor                     Actor
	Now                       int64
}

type UpdateSpaceInput struct {
	SpaceID                   string
	Name                      *string
	Description               *string
	Icon                      *string
	EditingGovernanceMode     *string
	Cover                     *string
	HomeAnnouncement          *string
	DefaultSortMode           *string
	TrashRetentionDays        *int
	MaxFileSizeBytes          *int64
	WatermarkEnabled          *bool
	WatermarkOnDownload       *bool
	WatermarkTemplate         *string
	DefaultSensitivityLabelID *string
	UploadIgnorePatterns      *string
	UploadIgnorePresets       []string
	HasUploadIgnorePresets    bool
	UploadIgnoreEnforced      *bool
	OwnerTeamID               *string
	CoOwnerTeamIDs            []string
	HasCoOwnerTeamIDs         bool
	SyncDepartmentACL         string
	OwnerTeamMemberPreset     string
	QuotaBytes                *int64
	QuotaWarningPercent       *int
	Actor                     Actor
	Now                       int64
}

type CreateFolderInput struct {
	SpaceID            string
	ParentID           string
	ClientNodeID       string
	Name               string
	SensitivityLabelID string
	Actor              Actor
	Now                int64
}

type CreateFileInput struct {
	SpaceID            string
	ParentID           string
	ClientNodeID       string
	Name               string
	BlobHash           string
	InlineText         *string
	MIMEType           string
	ChangeNote         string
	Tags               []string
	SensitivityLabelID string
	OwnerAccountID     string
	LifecycleStatus    string
	EffectiveAt        *int64
	ReviewCycleDays    int
	CustomProperties   map[string]any
	Actor              Actor
	Now                int64
}

type UpdateFileContentInput struct {
	SpaceID        string
	NodeID         string
	BaseVersionNo  int64
	BlobHash       string
	InlineText     *string
	MIMEType       string
	ChangeNote     string
	IdempotencyKey string
	Actor          Actor
	Now            int64
}

type UpdateNodeInput struct {
	SpaceID             string
	NodeID              string
	Name                *string
	TargetParentID      *string
	MoveToRoot          bool
	Tags                []string
	HasTags             bool
	Icon                *string
	Cover               *string
	SortRank            *string
	SensitivityLabelID  *string
	OwnerAccountID      *string
	LifecycleStatus     *string
	EffectiveAt         *int64
	ClearEffectiveAt    bool
	ReviewCycleDays     *int
	CustomProperties    map[string]any
	HasCustomProperties bool
	Actor               Actor
	Now                 int64
}

type CopyNodeInput struct {
	SpaceID        string
	NodeID         string
	TargetParentID string
	NewName        string
	Actor          Actor
	Now            int64
}

type CreateShareInput struct {
	AttachmentNodeIDs []string
	DocumentVersionNo int64
	SpaceID           string
	NodeID            string
	Mode              string
	AccessScope       string
	Password          string
	ExpiresAt         *int64
	MaxViews          int64
	Actor             Actor
	Now               int64
}

type ConflictError struct {
	Reason            string
	ExpectedVersionNo int64
	CurrentVersionNo  int64
	CurrentBlobHash   string
	CurrentPath       string
	CurrentUpdatedBy  string
	CurrentUpdatedAt  time.Time
	CurrentSource     string
	SameActor         bool
	CurrentContent    string
}

func (e ConflictError) Error() string { return "conflict: " + e.Reason }
func (e ConflictError) Is(target error) bool {
	return target == ErrConflict
}

// --- Desktop Sync Engine Narrow Contracts (unnamed struct aliases for zero cross-leaf import!) ---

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
	RemoteSizeBytes int64
	RemoteUpdatedAt int64
	RemoteUpdatedBy string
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

// SyncEngine is exposed as spaces.sync-engine@1 exclusively for domains/sync/desktop.
type SyncEngine interface {
	GetSyncManifest(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int) (SyncManifestPage, error)
	GetSyncChanges(ctx context.Context, spaceID, accountID string, superAdmin bool, sinceRevision, clientACLEpoch int64, limit int) (SyncChangesResult, error)
	PlanSyncPush(ctx context.Context, in SyncPlanInput) (SyncPlanResult, error)
	CommitSyncPush(ctx context.Context, in SyncCommitInput) (SyncCommitResult, error)
	RollbackSyncRevision(ctx context.Context, spaceID string, revisionNo int64, accountID string, superAdmin bool, now int64) (int64, error)
}

type DashboardStorageSummary = struct {
	TotalSpaces         int64
	UniquePhysicalBytes int64
	LogicalUsedBytes    int64
	TrashUsedBytes      int64
	HistoryUsedBytes    int64
	BlobCount           int64
	DeduplicationRatio  float64
	GlobalQuotaBytes    int64
	UsagePercent        float64
	WarningPercent      int
	WarningTriggered    bool
}

type CreateShortcutInput struct {
	SpaceID       string
	ParentID      string
	Name          string
	TargetSpaceID string
	TargetNodeID  string
	Actor         Actor
	Now           int64
}

type TransferNodeInput struct {
	SourceSpaceID  string
	SourceNodeID   string
	TargetSpaceID  string
	TargetParentID string
	NewName        string
	Actor          Actor
	Now            int64
}

type ReorderNodeInput struct {
	SpaceID        string
	NodeID         string
	TargetParentID *string
	MoveToRoot     bool
	SortRank       string
	Actor          Actor
	Now            int64
}

type OfflineMutationOp struct {
	ClientNodeID    string  `json:"clientNodeId"`
	ParentID        string  `json:"parentId,omitempty"`
	Kind            string  `json:"kind"` // folder | file
	Name            string  `json:"name"`
	InlineText      *string `json:"inlineText,omitempty"`
	BlobHash        string  `json:"blobHash,omitempty"`
	MIMEType        string  `json:"mimeType,omitempty"`
	ClientUpdatedAt int64   `json:"clientUpdatedAt,omitempty"`
}

type OfflineMutationOutcome struct {
	ClientNodeID    string `json:"clientNodeId"`
	Status          string `json:"status"` // reconciled | already_exists | rescued_to_recovery_vault | rejected
	Reason          string `json:"reason,omitempty"`
	SpaceID         string `json:"spaceId"`
	NodeID          string `json:"nodeId,omitempty"`
	ParentID        string `json:"parentId,omitempty"`
	RescuedSpaceID  string `json:"rescuedSpaceId,omitempty"`
	RescuedParentID string `json:"rescuedParentId,omitempty"`
}

type OfflineReconcileInput struct {
	SpaceID   string
	Mutations []OfflineMutationOp
	Actor     Actor
	Now       int64
}

type OfflineReconcileResult struct {
	SpaceID  string                   `json:"spaceId"`
	Outcomes []OfflineMutationOutcome `json:"outcomes"`
}

type Store interface {
	ShareManagement
	NodeLookup
	MetadataReader
	VersionWriter
	SyncEngine
	ListSpaces(ctx context.Context, actor Actor, includeArchived bool, page, pageSize int) ([]Space, int64, error)
	AdminListSpaces(ctx context.Context, includeArchived bool, page, pageSize int) ([]Space, int64, error)
	CreateSpace(ctx context.Context, in CreateSpaceInput) (Space, error)
	GetSpace(ctx context.Context, spaceID string, actor Actor) (Space, error)
	UpdateSpace(ctx context.Context, in UpdateSpaceInput) (Space, error)
	ArchiveSpace(ctx context.Context, spaceID string, actor Actor, now int64) error
	UnarchiveSpace(ctx context.Context, spaceID string, actor Actor, now int64) (Space, error)
	GetSpaceUsage(ctx context.Context, spaceID string, actor Actor) (SpaceUsage, error)
	GetGlobalStorageUsage(ctx context.Context) (GlobalStorageUsage, error)
	DashboardStorageSummary(ctx context.Context) (DashboardStorageSummary, error)
	GetDepartmentStorageUsage(ctx context.Context) ([]DepartmentStorageUsage, error)
	ReconcileAllUsage(ctx context.Context, now int64) (int64, error)
	ListTree(ctx context.Context, spaceID, parentID, relPath string, actor Actor, page, pageSize int) ([]Node, int64, error)
	GetNode(ctx context.Context, spaceID, nodeID string, actor Actor) (Node, error)
	GetBreadcrumbs(ctx context.Context, spaceID, nodeID string, actor Actor) ([]Breadcrumb, error)
	CreatePreviewSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor Actor) (PreviewSession, error)
	ReadTextContent(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor Actor) (TextContent, error)
	CreateDownloadSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor Actor) (DownloadSession, error)
	CreateFolder(ctx context.Context, in CreateFolderInput) (Node, error)
	CreateFile(ctx context.Context, in CreateFileInput) (Node, error)
	UpdateFileContent(ctx context.Context, in UpdateFileContentInput) (Node, error)
	UpdateNode(ctx context.Context, in UpdateNodeInput) (Node, error)
	CopyNode(ctx context.Context, in CopyNodeInput) (Node, error)
	DeleteNode(ctx context.Context, spaceID, nodeID string, actor Actor, now int64) error
	ListNodeVersions(ctx context.Context, spaceID, nodeID string, actor Actor, page, pageSize int) ([]NodeVersion, int64, error)
	DiffNodeVersions(ctx context.Context, spaceID, nodeID string, fromVersion, toVersion int64, actor Actor) (VersionDiff, error)
	RestoreNodeVersion(ctx context.Context, spaceID, nodeID string, versionNo int64, actor Actor, now int64) (Node, error)
	ListRevisions(ctx context.Context, spaceID string, actor Actor, page, pageSize int) ([]SpaceRevision, int64, error)
	ListTrash(ctx context.Context, spaceID string, actor Actor, page, pageSize int) ([]Node, int64, error)
	RestoreTrashNode(ctx context.Context, spaceID, nodeID, targetParentID, newName string, actor Actor, now int64) (Node, error)
	PurgeTrashNode(ctx context.Context, spaceID, nodeID string, actor Actor, now int64) error
	CreateShare(ctx context.Context, in CreateShareInput) (ShareLink, string, error)
	ListShares(ctx context.Context, spaceID string, actor Actor) ([]ShareLink, error)
	RevokeShare(ctx context.Context, spaceID, shareID string, actor Actor, now int64) error
	PeekShare(ctx context.Context, rawToken, authenticatedAccountID string, now int64) (ShareInfo, error)
	AccessShare(ctx context.Context, rawToken, password string, actor Actor, now int64) (ShareAccessResult, error)
	ListShareTree(ctx context.Context, rawToken, password, parentID string, actor Actor, now int64, page, pageSize int) ([]ShareNodeItem, int64, error)
	AccessShareNode(ctx context.Context, rawToken, password, nodeID string, actor Actor, now int64) (ShareAccessResult, error)
	SearchNodes(ctx context.Context, spaceID, query, kind string, actor Actor, page, pageSize int) ([]Node, int64, error)
	SearchNodesFiltered(ctx context.Context, spaceID, query, kind string, filters SearchFilters, actor Actor, page, pageSize int) ([]Node, int64, error)
	ListBookmarks(ctx context.Context, actor Actor) ([]Bookmark, error)
	AddBookmark(ctx context.Context, accountID, spaceID, nodeID string, actor Actor, now int64) error
	RemoveBookmark(ctx context.Context, accountID, spaceID, nodeID string) error
	ListRecentActivity(ctx context.Context, actor Actor, limit int) ([]RecentActivityItem, error)
}
