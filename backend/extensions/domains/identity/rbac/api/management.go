package api

import (
	"context"
	"errors"
)

type PermissionRecord struct {
	PermissionID string
	Code         string
	Category     string
	Color        string
	Description  string
	CreatorID    string
	EditorID     string
	CreatedAt    int64
	EditedAt     int64
	Assigned     bool
}

type RoleRecord struct {
	RoleID      string
	Name        string
	Category    string
	Color       string
	Description string
	Permissions []string
	CreatorID   string
	EditorID    string
	CreatedAt   int64
	EditedAt    int64
}

type UserRolesRecord struct {
	AccountID string
	UID       int64
	Email     string
	RoleNames []string
	Roles     []RoleRecord
}

type SearchQuery struct {
	Page     int
	PageSize int
	Query    string
	Category string
	// MatchingIDs are built-in records whose localized description matches Query.
	MatchingIDs []string
}

type UpdateRoleInput struct {
	RoleID      string
	ActorID     string
	Name        *string
	Category    *string
	Color       *string
	Description *string
	Now         int64
}

type EffectivePermissionsRecord struct {
	AccountID    string
	RoleNames    []string
	Permissions  []string
	IsSuperAdmin bool
}

var (
	ErrDuplicate        = errors.New("RBAC resource already exists")
	ErrRBACAssigned     = errors.New("RBAC permission is assigned")
	ErrRBACReference    = errors.New("RBAC reference does not exist")
	ErrAbsent           = errors.New("RBAC resource is absent")
	ErrBuiltinProtected = errors.New("built-in role cannot be modified or deleted")
	ErrInvalidBulkInput = errors.New("invalid bulk role assignment input")
	ErrBatchLimit       = errors.New("bulk role assignment exceeds maximum user limit")
)

const MaxBulkRoleUsers = 100

type BulkUserRolesInput struct {
	ActorAccountID string
	ActorUID       int64
	UIDs           []int64
	RoleIDs        []string
	Mode           string // "replace" | "add" | "remove"
	Now            int64
}

type BulkUserRoleFailure struct {
	UID     int64
	Code    string
	Message string
}

type BulkUserRolesResult struct {
	SucceededUIDs []int64
	Failed        []BulkUserRoleFailure
}

// BulkUserRoleAssigner is optionally implemented by Repository for bulk user role mutations.
type BulkUserRoleAssigner interface {
	BulkSetUserRoles(ctx context.Context, in BulkUserRolesInput) (BulkUserRolesResult, error)
}

type Repository interface {
	CreatePermission(context.Context, PermissionRecord) (PermissionRecord, error)
	DeletePermission(ctx context.Context, permissionID string) error
	ListPermissions(context.Context, SearchQuery) ([]PermissionRecord, int64, error)
	CreateRole(context.Context, RoleRecord) (RoleRecord, error)
	UpdateRole(ctx context.Context, in UpdateRoleInput) (RoleRecord, error)
	DeleteRole(ctx context.Context, roleID string) error
	ListRoles(context.Context, SearchQuery) ([]RoleRecord, int64, error)
	SetRolePermissions(ctx context.Context, roleID, actorID string, codes []string, now int64) (RoleRecord, error)
	GetUserRoles(ctx context.Context, uid int64) (UserRolesRecord, error)
	SetUserRoles(ctx context.Context, uid int64, roles []string, now int64) error
	GetAccountEffectivePermissions(ctx context.Context, accountID string) (EffectivePermissionsRecord, error)
}

type MyPermissionsProvider interface {
	BuildMyPermissions(ctx context.Context, accountID string) (any, error)
}
