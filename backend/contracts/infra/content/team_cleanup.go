package content

import "context"

// TeamImpact summarizes domain-owned references tied to an organizational team
// before deletion (such as RBAC team-role bindings or resource ACL rules).
type TeamImpact struct {
	Domain string           `json:"domain"`
	Counts map[string]int64 `json:"counts,omitempty"`
	Blocks []string         `json:"blocks,omitempty"`
}

// TeamCleanupHook is contributed by domain leaves to slot "teams.cleanup@1"
// for read-only pre-delete impact inspection and cascade orphan cleanup when a team is deleted.
type TeamCleanupHook struct {
	ID                  string
	InspectImpact       func(ctx context.Context, teamID string) (TeamImpact, error)
	PurgeTeam           func(ctx context.Context, teamID string, now int64) error
	PurgeTeamWithParent func(ctx context.Context, teamID, parentTeamID string, now int64) error
}

// TeamCleanupSink collects passive team cleanup hooks during assembly.
type TeamCleanupSink interface {
	AddTeamCleanupHook(TeamCleanupHook) error
}
