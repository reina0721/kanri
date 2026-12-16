package content

import "context"

// RoleImpact summarizes domain-owned references tied to an RBAC role before
// deletion (for example resource ACL rules referencing principalKind="role").
type RoleImpact struct {
	Domain string           `json:"domain"`
	Counts map[string]int64 `json:"counts,omitempty"`
	Blocks []string         `json:"blocks,omitempty"`
}

// RoleLifecycleHook is contributed by domain leaves to slot "rbac.role-hooks@1"
// for read-only pre-delete impact inspection, role rename synchronization, and
// cascade orphan cleanup when an RBAC role is deleted.
type RoleLifecycleHook struct {
	ID            string
	InspectImpact func(ctx context.Context, roleName string) (RoleImpact, error)
	OnRoleRenamed func(ctx context.Context, oldName, newName string, now int64) error
	OnRoleDeleted func(ctx context.Context, roleName string, now int64) error
}

// RoleLifecycleSink collects passive role lifecycle hooks during assembly.
type RoleLifecycleSink interface {
	AddRoleLifecycleHook(RoleLifecycleHook) error
}
