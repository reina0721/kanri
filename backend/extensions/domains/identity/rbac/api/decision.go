package api

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

type Permission interface {
	AllowedPermission(context.Context, access.Principal, string) (bool, error)
	AllowedPermissionDirect(context.Context, access.Principal, string) (bool, error)
}

// UserRoles is exposed as rbac.user-roles@1 so sibling domains such as site/runtimeconfig
// can resolve an account's effective role names without cross-leaf imports.
type UserRoles interface {
	RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error)
}
