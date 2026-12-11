package api

import (
	"context"
	"io"
)

const (
	LifecycleDraft     = "draft"
	LifecycleInReview  = "in_review"
	LifecyclePublished = "published"
	LifecycleArchived  = "archived"

	LinkKindNodeURI  = "node_uri"
	LinkKindWikilink = "wikilink"

	TemplateScopeGlobal = "global"
	TemplateScopeSpace  = "space"

	PropTypeText    = "text"
	PropTypeNumber  = "number"
	PropTypeSelect  = "select"
	PropTypeDate    = "date"
	PropTypeBoolean = "boolean"
	PropTypeUser    = "user"
)

// --- Batch Operations & Streaming ZIP ---

type BatchMoveInput struct {
	SpaceID        string
	NodeIDs        []string
	TargetParentID string
	MoveToRoot     bool
	Actor          Actor
	Now            int64
}

type BatchCopyInput struct {
	SpaceID        string
	NodeIDs        []string
	TargetParentID string
	Actor          Actor
	Now            int64
}

type BatchNodeIDsInput struct {
	SpaceID string
	NodeIDs []string
	Actor   Actor
	Now     int64
}

type BatchTagsInput struct {
	SpaceID string
	NodeIDs []string
	AddTags []string
	DelTags []string
	SetTags []string
	HasSet  bool
	Actor   Actor
	Now     int64
}

type BatchItemFailure struct {
	NodeID string
	Code   string
	Reason string
}

type BatchOpResult struct {
	SpaceID    string
	RevisionNo int64
	Processed  int
	NodeIDs    []string
	Failures   []BatchItemFailure
}

type CreateZipSessionInput struct {
	SpaceID     string
	NodeIDs     []string
	ArchiveName string
	Actor       Actor
	Now         int64
}

type ZipArchiveSession struct {
	SpaceID        string
	DownloadURL    string
	ArchiveName    string
	EstimatedFiles int
	EstimatedBytes int64
	SkippedCount   int
	ExpiresAt      int64
}

// --- Bidirectional Links & Backlinks ---

type NodeLink struct {
	LinkID         string
	SpaceID        string
	SourceNodeID   string
	SourceNodeName string
	SourcePath     string
	TargetSpaceID  string
	TargetNodeID   string
	TargetNodeName string
	LinkKind       string
	RawTarget      string
	Anchor         string
	DisplayText    string
	Broken         bool
	UpdatedAt      int64
}

type LinkSuggestion struct {
	SpaceID   string
	SpaceName string
	NodeID    string
	Name      string
	Path      string
	Kind      string
	MIMEType  string
}

// --- Document Templates & Space Blueprints ---

type DocTemplate struct {
	TemplateID              string
	Scope                   string
	SpaceID                 string
	Name                    string
	Description             string
	Category                string
	DefaultFilename         string
	Content                 string
	DefaultTags             []string
	DefaultLifecycleStatus  string
	DefaultCustomProperties map[string]any
	CreatedBy               string
	CreatedAt               int64
	UpdatedAt               int64
}

type CreateTemplateInput struct {
	Scope                   string
	SpaceID                 string
	Name                    string
	Description             string
	Category                string
	DefaultFilename         string
	Content                 string
	DefaultTags             []string
	DefaultLifecycleStatus  string
	DefaultCustomProperties map[string]any
	Actor                   Actor
	Now                     int64
}

type UpdateTemplateInput struct {
	TemplateID              string
	SpaceID                 string
	Name                    *string
	Description             *string
	Category                *string
	DefaultFilename         *string
	Content                 *string
	DefaultTags             []string
	HasDefaultTags          bool
	DefaultLifecycleStatus  *string
	DefaultCustomProperties map[string]any
	HasCustomProperties     bool
	Actor                   Actor
	Now                     int64
}

type CreateFromTemplateInput struct {
	SpaceID    string
	TemplateID string
	ParentID   string
	Title      string
	Filename   string
	Variables  map[string]string
	Actor      Actor
	Now        int64
}

type BlueprintSeedDoc struct {
	Path       string         `ds:"path" json:"path"`
	Title      string         `ds:"title,omitempty" json:"title,omitempty"`
	Content    string         `ds:"content" json:"content"`
	Tags       []string       `ds:"tags,omitempty" json:"tags,omitempty"`
	Properties map[string]any `ds:"properties,omitempty" json:"properties,omitempty"`
}

type PropertyFieldDef struct {
	Key          string   `ds:"key" json:"key"`
	Label        string   `ds:"label" json:"label"`
	Type         string   `ds:"type" json:"type"`
	Required     bool     `ds:"required" json:"required"`
	Options      []string `ds:"options,omitempty" json:"options,omitempty"`
	DefaultValue any      `ds:"defaultValue,omitempty" json:"defaultValue,omitempty"`
}

type SpacePropertySchema struct {
	SpaceID   string
	Fields    []PropertyFieldDef
	UpdatedBy string
	UpdatedAt int64
}

type SpaceBlueprint struct {
	BlueprintID                string
	Name                       string
	Description                string
	Icon                       string
	DefaultTrashRetentionDays  int
	DefaultQuotaBytes          int64
	DefaultWatermarkEnabled    bool
	DefaultWatermarkOnDownload bool
	DefaultWatermarkTemplate   string
	Folders                    []string
	SeedDocs                   []BlueprintSeedDoc
	PropertyFields             []PropertyFieldDef
	CreatedBy                  string
	CreatedAt                  int64
	UpdatedAt                  int64
}

type CreateBlueprintInput struct {
	Name                       string
	Description                string
	Icon                       string
	DefaultTrashRetentionDays  int
	DefaultQuotaBytes          int64
	DefaultWatermarkEnabled    bool
	DefaultWatermarkOnDownload bool
	DefaultWatermarkTemplate   string
	Folders                    []string
	SeedDocs                   []BlueprintSeedDoc
	PropertyFields             []PropertyFieldDef
	Actor                      Actor
	Now                        int64
}

type UpdateBlueprintInput struct {
	BlueprintID                string
	Name                       *string
	Description                *string
	Icon                       *string
	DefaultTrashRetentionDays  *int
	DefaultQuotaBytes          *int64
	DefaultWatermarkEnabled    *bool
	DefaultWatermarkOnDownload *bool
	DefaultWatermarkTemplate   *string
	Folders                    []string
	HasFolders                 bool
	SeedDocs                   []BlueprintSeedDoc
	HasSeedDocs                bool
	PropertyFields             []PropertyFieldDef
	HasPropertyFields          bool
	Actor                      Actor
	Now                        int64
}

// --- Structured Metadata & Reviews ---

type ReviewDueItem struct {
	SpaceID         string
	SpaceName       string
	NodeID          string
	Name            string
	Path            string
	OwnerAccountID  string
	LifecycleStatus string
	ReviewCycleDays int
	NextReviewAt    int64
	LastReviewedAt  *int64
	Overdue         bool
}

// --- Capacity History & Hot Space/Doc Analytics ---

type StorageCapacitySnapshot struct {
	Date                string
	TotalSpaces         int64
	LogicalUsedBytes    int64
	TrashUsedBytes      int64
	HistoryUsedBytes    int64
	UniquePhysicalBytes int64
	BlobCount           int64
	RecordedAt          int64
}

type TopSpaceMetric struct {
	SpaceID   string
	SpaceName string
	Views     int64
	Downloads int64
	Edits     int64
	TotalHits int64
}

type TopNodeMetric struct {
	SpaceID   string
	SpaceName string
	NodeID    string
	NodeName  string
	Views     int64
	Downloads int64
	Edits     int64
	TotalHits int64
}

type AnalyticsTopResult struct {
	Days   int
	Spaces []TopSpaceMetric
	Nodes  []TopNodeMetric
}

// AdvancedStore exposes Wave 3 & Wave 5 capabilities implemented by Store alongside core Store.
type AdvancedStore interface {
	BatchMoveNodes(ctx context.Context, in BatchMoveInput) (BatchOpResult, error)
	BatchCopyNodes(ctx context.Context, in BatchCopyInput) (BatchOpResult, error)
	BatchDeleteNodes(ctx context.Context, in BatchNodeIDsInput) (BatchOpResult, error)
	BatchUpdateTags(ctx context.Context, in BatchTagsInput) (BatchOpResult, error)
	BatchRestoreTrash(ctx context.Context, in BatchNodeIDsInput) (BatchOpResult, error)
	BatchPurgeTrash(ctx context.Context, in BatchNodeIDsInput) (BatchOpResult, error)

	CreateZipArchiveSession(ctx context.Context, in CreateZipSessionInput) (ZipArchiveSession, error)
	StreamZipArchive(ctx context.Context, spaceID, token, clientIP string, w io.Writer, onHeaders func(filename string, skipped int)) error
	StreamShareZipArchive(ctx context.Context, rawToken, password, clientIP string, actor Actor, w io.Writer, onHeaders func(filename string, skipped int)) error

	ListBacklinks(ctx context.Context, spaceID, nodeID string, actor Actor) ([]NodeLink, error)
	ListOutgoingLinks(ctx context.Context, spaceID, nodeID string, actor Actor) ([]NodeLink, error)
	SuggestLinkTargets(ctx context.Context, query, currentSpaceID string, actor Actor, limit int) ([]LinkSuggestion, error)

	ListTemplates(ctx context.Context, scope, spaceID string, actor Actor) ([]DocTemplate, error)
	CreateTemplate(ctx context.Context, in CreateTemplateInput) (DocTemplate, error)
	UpdateTemplate(ctx context.Context, in UpdateTemplateInput) (DocTemplate, error)
	DeleteTemplate(ctx context.Context, spaceID, templateID string, actor Actor) error
	CreateNodeFromTemplate(ctx context.Context, in CreateFromTemplateInput) (Node, error)

	ListBlueprints(ctx context.Context) ([]SpaceBlueprint, error)
	CreateBlueprint(ctx context.Context, in CreateBlueprintInput) (SpaceBlueprint, error)
	UpdateBlueprint(ctx context.Context, in UpdateBlueprintInput) (SpaceBlueprint, error)
	DeleteBlueprint(ctx context.Context, blueprintID string) error

	GetPropertySchema(ctx context.Context, spaceID string, actor Actor) (SpacePropertySchema, error)
	PutPropertySchema(ctx context.Context, spaceID string, fields []PropertyFieldDef, actor Actor, now int64) (SpacePropertySchema, error)
	MarkNodeReviewed(ctx context.Context, spaceID, nodeID string, actor Actor, now int64) (Node, error)
	ListDueReviews(ctx context.Context, actor Actor, includeUpcomingDays int) ([]ReviewDueItem, error)

	RecordCapacitySnapshot(ctx context.Context, now int64) (StorageCapacitySnapshot, error)
	ListCapacityHistory(ctx context.Context, days int) ([]StorageCapacitySnapshot, error)
	GetTopAnalytics(ctx context.Context, days, limit int) (AnalyticsTopResult, error)
	CountActivePublicShares(ctx context.Context) (int64, error)
}
