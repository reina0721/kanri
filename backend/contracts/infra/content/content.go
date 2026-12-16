// Package content defines lightweight cross-domain passive contribution protocols
// for polymorphic embeds, user-space aggregation, polymorphic comment targets,
// personal data export sources, and account anonymization hooks.
package content

import "context"

// EmbedRef identifies an internal platform entity referenced inside Moments or Articles.
type EmbedRef struct {
	Kind string
	ID   string
}

// EmbedCard is a compact viewer-filtered summary card for an embedded platform entity.
type EmbedCard struct {
	Kind       string
	ID         string
	Title      string
	Summary    string
	CoverURL   string
	AuthorUID  int64
	AuthorName string
	Available  bool
	Reason     string
}

// EmbedResolver is contributed by domain leaves (videos, moments, articles, collections)
// to slot "content.embed-resolvers@1".
type EmbedResolver struct {
	Kind         string
	BatchResolve func(ctx context.Context, viewerAccountID string, ids []string) (map[string]EmbedCard, error)
}

type EmbedSink interface {
	AddEmbedResolver(EmbedResolver) error
}

// WorkSummary is a cross-genre projection row for single-user space tabs and pinned works.
type WorkSummary struct {
	Kind            string
	ID              string
	ShortCode       string
	Title           string
	Summary         string
	CoverURL        string
	AuthorAccountID string
	AuthorUID       int64
	Visibility      string
	AgeRating       string
	YouthApproved   bool
	Popularity      int64
	CreatedAt       int64
	UpdatedAt       int64
}

type SpaceQuery struct {
	AuthorAccountID string
	ViewerAccountID string
	Query           string
	Sort            string // "latest" or "popular"
	MinCreatedAt    int64  // UnixMilli cutoff from owner's timelineRange privacy
	YouthOnly       bool
	Limit           int
	CursorTime      int64
	CursorID        string
}

// SpaceProvider is contributed by content domain leaves to slot "space.works@1".
type SpaceProvider struct {
	Kind         string
	ListWorks    func(ctx context.Context, q SpaceQuery) ([]WorkSummary, bool, error)
	CountWorks   func(ctx context.Context, q SpaceQuery) (int64, error)
	ResolveWorks func(ctx context.Context, viewerAccountID string, ids []string) (map[string]WorkSummary, error)
}

type SpaceSink interface {
	AddSpaceProvider(SpaceProvider) error
}

// CommentPolicy governs who may post comments on a specific work.
type CommentPolicy struct {
	Mode          string // "open", "followers_only", "followers_min_days", "pre_moderation", "closed"
	MinFollowDays int
}

// ResolvedTarget describes a commentable content entity across genres.
type ResolvedTarget struct {
	TargetType      string
	TargetID        string
	LegacyVideoID   int64
	OwnerAccountID  string
	OwnerUID        int64
	Accessible      bool
	DenyingReason   string
	Policy          CommentPolicy
	DurationSeconds float64
	ParagraphExists func(hash string) bool
}

// TargetResolver is contributed by content leaves to slot "comments.targets@1".
type TargetResolver struct {
	TargetType string
	Resolve    func(ctx context.Context, ref, viewerAccountID, unlockToken string) (ResolvedTarget, bool, error)
}

type TargetSink interface {
	AddTargetResolver(TargetResolver) error
}

// ExportSource is contributed by domain leaves to slot "dataexport.sources@1".
type ExportSource struct {
	ID       string
	Filename string
	Export   func(ctx context.Context, accountID string) ([]byte, error)
}

type ExportSink interface {
	AddExportSource(ExportSource) error
}

// AccountImpact summarizes domain-owned resources or active holds tied to an account
// before soft deletion, offboarding, or irreversible purge.
type AccountImpact struct {
	Domain string           `json:"domain"`
	Counts map[string]int64 `json:"counts,omitempty"`
	Blocks []string         `json:"blocks,omitempty"`
}

// CleanupHook is contributed by domain leaves to slot "accounts.cleanup@1"
// for account soft-deletion isolation, cooling-off anonymization, irreversible purge,
// and read-only pre-delete blast-radius inspection.
type CleanupHook struct {
	ID               string
	AnonymizeAccount func(ctx context.Context, accountID string) error
	// OnSoftDelete runs reversible-safe isolation when an administrator soft-deletes an account
	// (for example revoking PATs/sync tokens/external shares and releasing exclusive document locks). Optional.
	OnSoftDelete func(ctx context.Context, accountID string) error
	// PurgeAccount permanently deletes domain-owned private account records during hard delete.
	// When nil, the lifecycle executor falls back to AnonymizeAccount.
	PurgeAccount func(ctx context.Context, accountID string) error
	// InspectImpact reports read-only counts of resources owned by accountID for pre-delete previews. Optional.
	InspectImpact func(ctx context.Context, accountID string) (AccountImpact, error)
}

type CleanupSink interface {
	AddCleanupHook(CleanupHook) error
}

// FeedItem is a polymorphic entry emitted by any content leaf into the mixed following timeline.
type FeedItem struct {
	Kind            string
	ID              string
	ShortCode       string
	Title           string
	Summary         string
	CoverURL        string
	AuthorAccountID string
	AuthorUID       int64
	Partition       string
	Tags            []string
	CreatedAt       int64
	Extra           map[string]any
}

// FeedQuery asks a content source for items authored by a set of accounts before a cursor.
type FeedQuery struct {
	AuthorAccountIDs []string
	ViewerAccountID  string
	BeforeCreatedAt  int64
	BeforeID         string
	HasCursor        bool
	Limit            int
}

// FeedSource is contributed passively by content leaves to slot "feed.sources@1".
type FeedSource struct {
	Kind     string
	ListFeed func(ctx context.Context, q FeedQuery) ([]FeedItem, bool, error)
}

type FeedSink interface {
	AddFeedSource(FeedSource) error
}

// SearchItem is a lightweight candidate returned by a domain leaf during federated fallback search.
type SearchItem struct {
	Kind            string
	ID              string
	ShortCode       string
	Title           string
	Snippet         string
	CoverURL        string
	AuthorAccountID string
	AuthorUID       int64
	Partition       string
	Tags            []string
	Views           int64
	DanmakuCount    int64
	FavoriteCount   int64
	DurationSeconds float64
	HasSubtitles    bool
	PublishedAt     int64
	Score           float64
}

// SearchFallbackQuery specifies a domain-native search query when external search index is unavailable.
type SearchFallbackQuery struct {
	Keyword       string
	AuthorUID     *int64
	Partition     string
	HasSubtitles  *bool
	MinDuration   *float64
	MaxDuration   *float64
	PublishedFrom *int64
	PublishedTo   *int64
	SortBy        string
	Limit         int
}

// SearchSource is contributed passively by content leaves to slot "search.sources@1".
type SearchSource struct {
	Kind        string
	SearchLocal func(ctx context.Context, q SearchFallbackQuery) ([]SearchItem, error)
}

type SearchSink interface {
	AddSearchSource(SearchSource) error
}

// ModerationSnapshot captures an immutable point-in-time preview of a reported UGC item.
type ModerationSnapshot struct {
	TargetType      string
	TargetID        string
	AuthorAccountID string
	AuthorUID       int64
	Title           string
	Body            string
	MediaKeys       []string
	Status          string
	CreatedAt       int64
}

// ModerationTarget is contributed passively by UGC leaves to slot "moderation.targets@1".
type ModerationTarget struct {
	TargetType string
	Snapshot   func(ctx context.Context, targetID string) (ModerationSnapshot, bool, error)
	Remove     func(ctx context.Context, targetID, moderatorID, reason string) error
	Restore    func(ctx context.Context, targetID, moderatorID, reason string) error
}

type ModerationSink interface {
	AddModerationTarget(ModerationTarget) error
}

// EmbedMetadata carries OpenGraph / Twitter Card / oEmbed discovery fields for a public work.
type EmbedMetadata struct {
	Kind        string
	ID          string
	CanonicalPath string
	Title       string
	Description string
	AuthorName  string
	AuthorPath  string
	ThumbnailURL string
	Width       int
	Height      int
	OEmbedType  string // "video", "rich", "photo", "link"
	PublishedAt int64
}

// EmbedMetadataProvider is contributed passively to slot "embed.metadata@1".
type EmbedMetadataProvider struct {
	Kind    string
	Resolve func(ctx context.Context, ref string) (EmbedMetadata, bool, error)
}

type EmbedMetadataSink interface {
	AddEmbedMetadataProvider(EmbedMetadataProvider) error
}

// SyndicationItem is one entry rendered into RSS / Atom / JSON Feed outputs.
type SyndicationItem struct {
	ID          string
	Title       string
	Summary     string
	ContentHTML string
	LinkPath    string
	AuthorName  string
	CreatedAt   int64
	UpdatedAt   int64
}

// SyndicationFeedMeta describes the header metadata for a generated feed.
type SyndicationFeedMeta struct {
	Title       string
	Description string
	LinkPath    string
	AuthorName  string
}

// SyndicationSource is contributed passively to slot "syndication.sources@1".
type SyndicationSource struct {
	Scope string // "user", "anthology", "circle", "tag"
	Fetch func(ctx context.Context, ref string, limit int) (SyndicationFeedMeta, []SyndicationItem, bool, error)
}

type SyndicationSink interface {
	AddSyndicationSource(SyndicationSource) error
}

// PublishHook is contributed passively to slot "studio.publish-hooks@1" so the
// scheduled publishing engine can publish due items across genres without imports.
type PublishHook struct {
	Kind    string
	Publish func(ctx context.Context, authorAccountID, targetID string, payload []byte, now int64) (publishedID string, err error)
}

type PublishHookSink interface {
	AddPublishHook(PublishHook) error
}

// AnalyticsSnapshot carries daily platform-level counts from one domain leaf.
type AnalyticsSnapshot struct {
	Domain  string
	Metrics map[string]int64
}

// AnalyticsCollector is contributed passively to slot "analytics.collectors@1".
type AnalyticsCollector struct {
	ID      string
	Collect func(ctx context.Context, dayStartMillis, dayEndMillis int64) (AnalyticsSnapshot, error)
}

type AnalyticsSink interface {
	AddAnalyticsCollector(AnalyticsCollector) error
}

// CounterRollbackHook is contributed passively to slot "risk.rollback-hooks@1" so
// the anti-fraud cleaner can revert fraudulent view/like/follow spikes cleanly.
type CounterRollbackHook struct {
	Kind     string
	Rollback func(ctx context.Context, targetID string, delta int64, reason string) error
}

type CounterRollbackSink interface {
	AddCounterRollbackHook(CounterRollbackHook) error
}
