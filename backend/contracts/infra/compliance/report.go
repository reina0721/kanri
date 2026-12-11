// Package compliance defines vendor-neutral contracts for collecting cross-domain
// compliance posture and periodic permission review snapshots without cross-leaf imports.
package compliance

import "context"

// Filter scopes a compliance posture or periodic permission review report snapshot.
type Filter struct {
	SpaceID        string
	SinceUnixMilli int64
	UntilUnixMilli int64
}

// ReviewRow represents a single tabular item included in exported compliance reports.
type ReviewRow struct {
	Section      string            `json:"section"`
	Category     string            `json:"category"`
	ResourceType string            `json:"resourceType"`
	ResourceID   string            `json:"resourceId"`
	ResourceName string            `json:"resourceName,omitempty"`
	SpaceID      string            `json:"spaceId,omitempty"`
	SpaceName    string            `json:"spaceName,omitempty"`
	Subject      string            `json:"subject,omitempty"`
	Status       string            `json:"status,omitempty"`
	Detail       string            `json:"detail,omitempty"`
	ExpiresAt    int64             `json:"expiresAt,omitempty"`
	UpdatedAt    int64             `json:"updatedAt,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// SectionSnapshot carries aggregated posture counters and detailed review rows from one domain.
type SectionSnapshot struct {
	Section string         `json:"section"`
	Summary map[string]any `json:"summary,omitempty"`
	Rows    []ReviewRow    `json:"rows,omitempty"`
}

// SectionContributor is contributed passively by domain leaves to slot
// "compliance.report-contributors@1" so compliance posture and periodic permission
// review exports aggregate cross-domain facts with zero cross-leaf imports.
type SectionContributor struct {
	ID      string
	Section string
	Collect func(ctx context.Context, filter Filter) (SectionSnapshot, error)
}

// SectionContributorSink collects passive compliance section contributors during assembly.
type SectionContributorSink interface {
	AddSectionContributor(SectionContributor) error
}
