package teams

import (
	"regexp"
	"slices"
	"strings"

	"github.com/gobwas/glob"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

// GovernancePolicy controls hierarchical member management constraints within org trees.
type GovernancePolicy struct {
	AllowSelfService                 bool
	InheritManagementToSubteams      bool
	AncestorManagerCanManageSubteams bool
	ProtectLastTeamOwner             bool
}

// RoleRank returns the strict managerial rank order inside a team:
// owner(3) > manager(2) > member(1) > none(0).
func RoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case api.RoleOwner:
		return 3
	case api.RoleManager:
		return 2
	case api.RoleMember:
		return 1
	default:
		return 0
	}
}

// EffectiveAuthorityRank computes the actor's authoritative rank on a target team:
// - Ancestor team owner (when InheritManagementToSubteams is enabled) gets rank 4,
//   strictly dominating any intra-team owner(3) so parent leads can appoint/remove sub-team owners.
// - Ancestor team manager (when both InheritManagementToSubteams and AncestorManagerCanManageSubteams
//   are enabled) gets rank 2, allowing management of sub-team members(1).
// - Otherwise falls back to the actor's direct role rank on the target team.
func EffectiveAuthorityRank(directRole, highestAncestorRole string, policy GovernancePolicy) int {
	rank := RoleRank(directRole)
	if policy.InheritManagementToSubteams {
		switch strings.ToLower(strings.TrimSpace(highestAncestorRole)) {
		case api.RoleOwner:
			if 4 > rank {
				rank = 4
			}
		case api.RoleManager:
			if policy.AncestorManagerCanManageSubteams && 2 > rank {
				rank = 2
			}
		}
	}
	return rank
}

// MutationCheckInput captures all facts needed to validate a team-manager member mutation.
type MutationCheckInput struct {
	ActorAccountID      string
	TargetAccountID     string
	ActorDirectRole     string
	ActorAncestorRole   string
	TargetCurrentRole   string
	TargetNextRole      string
	IsRemoval           bool
	RemainingOwnerCount int64 // number of owners in the team excluding TargetAccountID (if target is currently owner)
	Policy              GovernancePolicy
}

// CheckMemberMutation enforces strict rank dominance, top-down tree control, anti-self-escalation,
// and last-owner protection for non-RBAC team self-management endpoints.
// Returns (true, "") when allowed, or (false, reasonCode) with a stable domain error code.
func CheckMemberMutation(in MutationCheckInput) (bool, string) {
	if !in.Policy.AllowSelfService {
		return false, "teams.self_service_disabled"
	}
	actorRank := EffectiveAuthorityRank(in.ActorDirectRole, in.ActorAncestorRole, in.Policy)
	if actorRank < 2 {
		return false, "teams.forbidden"
	}

	curRank := RoleRank(in.TargetCurrentRole)
	isSelf := strings.TrimSpace(in.ActorAccountID) != "" && strings.TrimSpace(in.ActorAccountID) == strings.TrimSpace(in.TargetAccountID)

	if in.IsRemoval {
		if isSelf {
			// Self-leave is allowed unless it would violate last-owner protection.
			if curRank == 3 && in.Policy.ProtectLastTeamOwner && in.RemainingOwnerCount <= 0 {
				return false, "teams.last_owner_protected"
			}
			return true, ""
		}
		// Must strictly outrank the target member to remove them (prevents manager kicking owner or peer manager).
		if actorRank <= curRank {
			return false, "teams.rank_escalation_forbidden"
		}
		if curRank == 3 && in.Policy.ProtectLastTeamOwner && in.RemainingOwnerCount <= 0 {
			return false, "teams.last_owner_protected"
		}
		return true, ""
	}

	nextRank := RoleRank(in.TargetNextRole)
	if nextRank <= 0 {
		return false, "teams.invalid_input"
	}
	if isSelf {
		// Never allow self-escalation; self-demotion is allowed only if not leaving team ownerless.
		if nextRank > curRank {
			return false, "teams.rank_escalation_forbidden"
		}
		if curRank == 3 && nextRank < 3 && in.Policy.ProtectLastTeamOwner && in.RemainingOwnerCount <= 0 {
			return false, "teams.last_owner_protected"
		}
		return true, ""
	}

	// Actor must strictly outrank both the target's existing role AND the target's new role.
	// Example:
	// - Direct manager(2) can only assign member(1) to non-members/members; cannot touch manager(2)/owner(3) or promote to manager(2)/owner(3).
	// - Direct owner(3) can assign member(1)/manager(2) and manage member(1)/manager(2); cannot touch/promote owner(3).
	// - Ancestor owner(4) can appoint/demote/remove sub-team owner(3)/manager(2)/member(1).
	if curRank > 0 && actorRank <= curRank {
		return false, "teams.rank_escalation_forbidden"
	}
	if actorRank <= nextRank {
		return false, "teams.rank_escalation_forbidden"
	}
	if curRank == 3 && nextRank < 3 && in.Policy.ProtectLastTeamOwner && in.RemainingOwnerCount <= 0 {
		return false, "teams.last_owner_protected"
	}
	return true, ""
}

var deniedPermPatternRe = regexp.MustCompile(`^(\*|[a-z][a-z0-9_.*?-]*)$`)

// NormalizeDeniedPermissions validates and deduplicates org permission ceiling (SCP) patterns.
// Supports exact codes and gobwas/glob wildcards (e.g. "admin.*", "spaces.create").
func NormalizeDeniedPermissions(raw []string) ([]string, bool) {
	if len(raw) == 0 {
		return []string{}, true
	}
	if len(raw) > 100 {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		p := strings.TrimSpace(entry)
		if p == "" {
			continue
		}
		if len(p) > 128 || !deniedPermPatternRe.MatchString(p) {
			return nil, false
		}
		if _, err := glob.Compile(p, '.'); err != nil {
			return nil, false
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, true
}
