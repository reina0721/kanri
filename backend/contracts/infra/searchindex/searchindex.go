// Package searchindex defines vendor-neutral full-text search indexing, querying,
// and runtime driver configuration contracts.
package searchindex

import "context"

// Document represents one indexable knowledge node and its extracted text body.
type Document struct {
	ID              string
	SpaceID         string
	NodeID          string
	Kind            string
	Name            string
	Path            string
	Tags            []string
	MIMEType        string
	Content         string
	UpdatedBy       string
	OwnerAccountID  string
	LifecycleStatus string
	NextReviewAt    int64
	Properties      []string // Flattened "key=value" tokens for exact metadata facet filtering.
	SizeBytes       int64
	UpdatedAt       int64
}

// Query specifies a full-text search query scoped by optional spaces, kind, and facet filters.
type Query struct {
	Text            string
	SpaceIDs        []string
	Kind            string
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
	Limit           int
	Offset          int
}

// Hit represents one ranked search result returned by the search backend.
type Hit struct {
	ID      string
	SpaceID string
	NodeID  string
	Score   float64
	Snippet string
}

// SearchResult aggregates ranked search hits and the backend total hit estimate.
type SearchResult struct {
	Hits  []Hit
	Total int64
}

// Stats reports health and document cardinality for the active search backend.
type Stats struct {
	Driver        string
	DocCount      int64
	Ready         bool
	IndexExists   bool
	ServerVersion string
	LatencyMs     int64
	HealthMessage string
}

// ProbeResult describes a pre-switch connectivity and health check for a search driver.
type ProbeResult struct {
	Driver        string
	Healthy       bool
	IndexExists   bool
	DocCount      int64
	ServerVersion string
	LatencyMs     int64
	Message       string
}

// Prober is an optional capability on searchindex.client@1 for testing candidate
// or active search driver connectivity before committing runtime configuration.
type Prober interface {
	Probe(ctx context.Context, cfg RuntimeSettings) (ProbeResult, error)
}

// Client is the vendor-neutral full-text search port ("searchindex.client@1")
// implemented by extensions/integrations/searchindex.
type Client interface {
	Index(ctx context.Context, doc Document) error
	IndexBatch(ctx context.Context, docs []Document) error
	Delete(ctx context.Context, id string) error
	DeleteBySpace(ctx context.Context, spaceID string) error
	Search(ctx context.Context, q Query) (SearchResult, error)
	Stats(ctx context.Context) (Stats, error)
}

// RuntimeSettings carries hot-reloadable search backend configuration.
type RuntimeSettings struct {
	Driver               string
	Endpoint             string
	APIKey               string
	Username             string
	Password             string
	IndexName            string
	DataDir              string
	Analyzer             string
	AllowedInternalCIDRs []string
}

// SettingsProvider is contributed passively by domains/search to slot
// "searchindex.settings-provider@1" so operators can switch backends via console.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
