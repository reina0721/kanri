// Package api exposes the full-text search domain service and structural
// cross-leaf search provider contract.
package api

import (
	"context"
	"errors"
)

var (
	ErrForbidden    = errors.New("search admin access denied")
	ErrInvalidInput = errors.New("invalid search request")
	ErrUnavailable  = errors.New("search engine unavailable")
)

// FulltextHit is an unnamed struct alias matching spaces.FulltextHit.
type FulltextHit = struct {
	SpaceID string
	NodeID  string
	Score   float64
	Snippet string
}

// FulltextSearchResult is an unnamed struct alias matching spaces.FulltextSearchResult.
type FulltextSearchResult = struct {
	Hits  []FulltextHit
	Total int64
}

// SearchFilters is an unnamed struct alias for optional multi-facet full-text search filters.
type SearchFilters = struct {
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

// FulltextProvider is exposed as "search.fulltext-provider@1" and consumed by domains/library/spaces.
type FulltextProvider interface {
	Search(ctx context.Context, query string, spaceIDs []string, kind string, accountID string, superAdmin bool, page, pageSize int) (FulltextSearchResult, error)
	SearchFiltered(ctx context.Context, query string, spaceIDs []string, kind string, filters SearchFilters, accountID string, superAdmin bool, page, pageSize int) (FulltextSearchResult, error)
}

// EngineStatus reports search backend health and reindex telemetry.
type EngineStatus struct {
	Enabled         bool
	Driver          string
	Ready           bool
	IndexExists     bool
	DocCount        int64
	ServerVersion   string
	LatencyMs       int64
	HealthMessage   string
	LastReindexJob  string
	LastReindexAt   int64
	LastReindexDocs int64
	Status          string
}

// ProbeInput carries optional candidate search backend settings for pre-switch connectivity checks.
type ProbeInput struct {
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

// ProbeResult reports pre-switch connectivity and health diagnostics for a search backend.
type ProbeResult struct {
	Driver        string
	Healthy       bool
	IndexExists   bool
	DocCount      int64
	ServerVersion string
	LatencyMs     int64
	Diagnostic    string
}

// Service is the full-text indexing & administration contract ("search.service@1").
type Service interface {
	FulltextProvider
	Status(ctx context.Context) (EngineStatus, error)
	Probe(ctx context.Context, in ProbeInput) (ProbeResult, error)
	TriggerReindex(ctx context.Context, spaceID string) (jobID string, indexed int64, err error)
	IndexNode(ctx context.Context, spaceID, nodeID string) error
	DeleteNode(ctx context.Context, spaceID, nodeID string) error
	DeleteSpace(ctx context.Context, spaceID string) error
	ReindexSync(ctx context.Context, spaceID string) (int64, error)
	EnqueueIndexNode(ctx context.Context, spaceID, nodeID string) error
	EnqueueDeleteNode(ctx context.Context, spaceID, nodeID string) error
}
