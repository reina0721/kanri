package api

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

// PermissionScope describes the administrative reach of a caller for a given permission code.
// Unnamed struct alias so sibling leaves (org/teams, identity/profiles) can type-assert without imports.
type PermissionScope = struct {
	Global            bool
	AllowedTeamIDs    []string
	AllowedAccountIDs []string
}

type Permission interface {
	AllowedPermission(context.Context, access.Principal, string) (bool, error)
	AllowedPermissionDirect(context.Context, access.Principal, string) (bool, error)
}

// ScopeResolver optionally extends Permission (rbac.path@1) so sibling leaves can enforce
// delegated/scoped RBAC boundaries (global, team subtree, managed_teams, subordinates).
type ScopeResolver interface {
	ResolvePermissionScope(ctx context.Context, principal access.Principal, permission string) (PermissionScope, error)
}

// AccountPermissionChecker optionally extends Permission (rbac.path@1) so diagnostic
// evaluators (such as access/acl Explain) can check another subject's platform permissions.
type AccountPermissionChecker interface {
	AllowedAccountPermission(ctx context.Context, accountID, permission string) (bool, error)
}

// UserRoles is exposed as rbac.user-roles@1 so sibling domains such as site/runtimeconfig,
// identity/profiles, and access/acl can resolve effective role names without cross-leaf imports.
type UserRoles interface {
	RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error)
}

// CachedUserRoles optionally extends UserRoles (rbac.user-roles@1) for hot-path resource
// ACL evaluation and cache-epoch invalidation without extra datastore round trips.
type CachedUserRoles interface {
	EffectiveRolesCached(ctx context.Context, accountID string) ([]string, error)
	RoleAssignmentEpoch(ctx context.Context) (int64, error)
}

// AccountRoleBreakdown separates directly assigned roles from team-inherited roles for batch hydration.
type AccountRoleBreakdown = struct {
	DirectRoles    []string
	InheritedRoles []string
	EffectiveRoles []string
}

// BatchUserRoles optionally extends UserRoles (rbac.user-roles@1) for N+1-free admin user hydration.
type BatchUserRoles interface {
	BatchEffectiveRoles(ctx context.Context, accountIDs []string) (map[string]AccountRoleBreakdown, error)
}

// TeamMutationCheck is an unnamed struct alias consumed by rbac.team-guard@1.
type TeamMutationCheck = struct {
	ActorAccountID string
	TeamID         string
	IsAdminRoute   bool
	IsReparent     bool
	NewParentID    string
}

// TeamGuard is exposed as rbac.team-guard@1 so domains/org/teams can block privilege escalation
// when mutating members of teams carrying active RBAC role bindings.
type TeamGuard interface {
	CheckTeamMutationAllowed(ctx context.Context, in TeamMutationCheck) (allowed bool, errCode string, err error)
}
