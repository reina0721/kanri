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
	RoleID               string
	Name                 string
	Category             string
	Color                string
	Description          string
	Permissions          []string
	EffectivePermissions []string
	ParentRoleIDs        []string
	AssignedUserCount    int64
	AssignedTeamCount    int64
	CreatorID            string
	EditorID             string
	CreatedAt            int64
	EditedAt             int64
}

type UserRoleAssignmentRecord struct {
	AccountID   string
	RoleID      string
	RoleName    string
	ScopeKind   string
	ScopeTeamID string
	ExpiresAt   *int64
	Note        string
	GrantedBy   string
	UpdatedAt   int64
}

type UserRoleAssignmentInput struct {
	RoleName    string
	ScopeKind   string
	ScopeTeamID string
	ExpiresAt   *int64
	Note        string
}

type UserRolesRecord struct {
	AccountID      string
	UID            int64
	Email          string
	RoleNames      []string
	InheritedRoles []string
	EffectiveRoles []string
	Assignments    []UserRoleAssignmentRecord
	Roles          []RoleRecord
}

type TeamRoleBindingRecord struct {
	BindingID       string
	TeamID          string
	TeamName        string
	RoleID          string
	RoleName        string
	IncludeSubteams bool
	MemberRoles     []string
	ScopeKind       string
	ScopeTeamID     string
	ExpiresAt       *int64
	Note            string
	CreatedBy       string
	CreatedAt       int64
	UpdatedAt       int64
	Inherited       bool // true when projected onto a descendant team
}

type CreateTeamRoleBindingInput struct {
	ActorAccountID    string
	ActorIsSuperAdmin bool
	TeamID            string
	RoleIDOrName      string
	IncludeSubteams   bool
	MemberRoles       []string
	ScopeKind         string
	ScopeTeamID       string
	ExpiresAt         *int64
	Note              string
	Now               int64
}

type UpdateTeamRoleBindingInput struct {
	ActorAccountID    string
	ActorIsSuperAdmin bool
	BindingID         string
	IncludeSubteams   *bool
	MemberRoles       []string
	HasMemberRoles    bool
	ScopeKind         *string
	ScopeTeamID       *string
	ExpiresAt         *int64
	ClearExpiry       bool
	Note              *string
	Now               int64
}

type TeamRoleBindingsQuery struct {
	TeamID         string
	RoleID         string
	IncludeExpired bool
	Page           int
	PageSize       int
}

type TeamEffectiveRolesRecord struct {
	TeamID                string
	TeamName              string
	DirectBindings        []TeamRoleBindingRecord
	InheritedBindings     []TeamRoleBindingRecord
	DeniedRBACPermissions []string
	RoleBoundProtected    bool
}

type RoleUserAssignee struct {
	AccountID   string
	UID         int64
	Email       string
	ScopeKind   string
	ScopeTeamID string
	ExpiresAt   *int64
	Note        string
	UpdatedAt   int64
}

type RoleAssignmentsRecord struct {
	RoleID       string
	RoleName     string
	Users        []RoleUserAssignee
	UsersTotal   int64
	TeamBindings []TeamRoleBindingRecord
	TeamsTotal   int64
}

type RoleDomainImpact struct {
	Domain string
	Counts map[string]int64
	Blocks []string
}

type RoleImpactRecord struct {
	RoleID        string
	RoleName      string
	AssignedUsers int64
	TeamBindings  int64
	ChildRoles    []string
	DomainImpacts []RoleDomainImpact
}

// RoleImpactInspector optionally extends Repository for pre-delete cross-domain impact inspection.
type RoleImpactInspector interface {
	InspectRoleImpact(ctx context.Context, roleID string) (RoleImpactRecord, error)
}

type PermissionSource struct {
	SourceKind        string // "direct" | "team_direct" | "team_inherited" | "role_inherited"
	RoleName          string
	ViaRoleName       string
	TeamID            string
	TeamName          string
	ViaDirectTeamName string
	MatchedMemberRole string
	BindingID         string
	ScopeKind         string
	ScopeTeamID       string
	ExpiresAt         *int64
}

type ExplainRoleGrant struct {
	RoleID      string
	RoleName    string
	ScopeKind   string
	ScopeTeamID string
	ExpiresAt   *int64
	Note        string
}

type ExplainTeamRoleGrant struct {
	BindingID         string
	TeamID            string
	TeamName          string
	ViaDirectTeamID   string
	ViaDirectTeamName string
	Inherited         bool
	MatchedMemberRole string
	RoleID            string
	RoleName          string
	ScopeKind         string
	ScopeTeamID       string
	ExpiresAt         *int64
	Note              string
}

type ExplainRoleInheritance struct {
	ChildRoleName  string
	ParentRoleName string
	ParentRoleID   string
}

type ExplainOrgCeilingDeny struct {
	TeamID     string
	TeamName   string
	Pattern    string
	Permission string
}

type ExplainExpiredGrant struct {
	SourceKind string
	RoleName   string
	TeamID     string
	TeamName   string
	BindingID  string
	ExpiresAt  int64
}

type ExplainSoDConflict struct {
	RoleA string
	RoleB string
	Rule  string
}

type ExplainEffectivePermission struct {
	Code    string
	Sources []PermissionSource
}

type RBACExplainResult struct {
	AccountID            string
	UID                  int64
	Email                string
	IsSuperAdmin         bool
	TargetPermission     string
	TargetAllowed        *bool
	TargetSources        []PermissionSource
	TargetDeniedBy       []ExplainOrgCeilingDeny
	DirectRoles          []ExplainRoleGrant
	InheritedTeamRoles   []ExplainTeamRoleGrant
	InheritedRoleChain   []ExplainRoleInheritance
	EffectiveRoleNames   []string
	EffectivePermissions []ExplainEffectivePermission
	DeniedByOrgCeiling   []ExplainOrgCeilingDeny
	ExpiredGrants        []ExplainExpiredGrant
	SoDConflicts         []ExplainSoDConflict
}

type RoleTemplateRecord struct {
	Key         string
	Name        string
	Category    string
	Permissions []string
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
	RoleID            string
	ActorID           string
	ActorIsSuperAdmin bool
	Name              *string
	Category          *string
	Color             *string
	Description       *string
	ParentRoleIDs     []string
	HasParentRoleIDs  bool
	Now               int64
}

type EffectivePermissionsRecord struct {
	AccountID    string
	RoleNames    []string
	Permissions  []string
	IsSuperAdmin bool
}

var (
	ErrDuplicate                  = errors.New("RBAC resource already exists")
	ErrRBACAssigned               = errors.New("RBAC permission is assigned")
	ErrRBACReference              = errors.New("RBAC reference does not exist")
	ErrAbsent                     = errors.New("RBAC resource is absent")
	ErrBuiltinProtected           = errors.New("built-in role cannot be modified or deleted")
	ErrInvalidBulkInput           = errors.New("invalid bulk role assignment input")
	ErrBatchLimit                 = errors.New("bulk role assignment exceeds maximum user limit")
	ErrRoleEscalation             = errors.New("only super_admin can assign or revoke super_admin role")
	ErrCannotDemoteSelf           = errors.New("cannot remove super_admin role from own account")
	ErrLastSuperAdmin             = errors.New("at least one super_admin account must remain assigned")
	ErrDelegationSuperset         = errors.New("cannot grant permissions that caller does not hold")
	ErrRoleCycle                  = errors.New("role inheritance cycle detected")
	ErrRoleDepth                  = errors.New("role inheritance depth exceeded")
	ErrRoleInherited              = errors.New("role is inherited by child roles")
	ErrSuperAdminTeamBindingDeny  = errors.New("super_admin cannot be bound to a team by policy")
	ErrTeamBindingLimit           = errors.New("team role binding limit exceeded")
	ErrSoDConflict                = errors.New("separation of duties conflict detected")
	ErrInvalidScope               = errors.New("invalid role assignment scope")
	ErrTeamNotFound               = errors.New("referenced team not found")
)

const MaxBulkRoleUsers = 100

type SetUserRolesGuardedInput struct {
	ActorAccountID    string
	ActorUID          int64
	ActorIsSuperAdmin bool
	TargetUID         int64
	Roles             []string
	Assignments       []UserRoleAssignmentInput // optional rich assignments (expiresAt, scopeKind, scopeTeamId, note)
	Now               int64
}

type GuardedUserRoleAssigner interface {
	SetUserRolesGuarded(ctx context.Context, in SetUserRolesGuardedInput) error
}

type BulkUserRolesInput struct {
	ActorAccountID    string
	ActorUID          int64
	ActorIsSuperAdmin bool
	UIDs              []int64
	RoleIDs           []string
	Mode              string // "replace" | "add" | "remove"
	Now               int64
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

// ExtendedRepository exposes Team-to-Role bindings, Role assignment inspection, and Explain diagnostics.
type ExtendedRepository interface {
	ListRoleAssignments(ctx context.Context, roleID string, page, pageSize int) (RoleAssignmentsRecord, error)
	ListTeamRoleBindings(ctx context.Context, q TeamRoleBindingsQuery) ([]TeamRoleBindingRecord, int64, error)
	ListEffectiveTeamRoles(ctx context.Context, teamID string) (TeamEffectiveRolesRecord, error)
	CreateTeamRoleBinding(ctx context.Context, in CreateTeamRoleBindingInput) (TeamRoleBindingRecord, error)
	UpdateTeamRoleBinding(ctx context.Context, in UpdateTeamRoleBindingInput) (TeamRoleBindingRecord, error)
	DeleteTeamRoleBinding(ctx context.Context, bindingID, actorID string, actorIsSuperAdmin bool) error
	ExplainAccountRBAC(ctx context.Context, uid int64, targetPermission string, now int64) (RBACExplainResult, error)
	ExplainAccountRBACByID(ctx context.Context, accountID, targetPermission string, now int64) (RBACExplainResult, error)
	RequireElevatedBearer(ctx context.Context) bool
	MaxBulkUsers(ctx context.Context) int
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

// RoleAssigner is the narrow structural SPI (rbac.role-assigner@1) used by identity/accounts
// during user provisioning to validate requested roles, enforce super_admin privilege boundaries,
// and write initial rbac_role_assignments rows without cross-leaf Go imports.
type RoleAssigner interface {
	ValidateRoles(ctx context.Context, roleNames []string, allowSuperAdmin bool) (resolved []string, errCode string, err error)
	AssignInitialRoles(ctx context.Context, accountID string, roleNames []string, now int64) error
}

// PermissionHolders is the narrow structural SPI (rbac.permission-holders@1) used by domain leaves
// (such as collab/feedback) to resolve bounded notification recipient account IDs holding a given
// permission or wildcard super_admin without cross-leaf Go imports.
type PermissionHolders interface {
	AccountIDsWithPermission(ctx context.Context, permission string, limit int) ([]string, error)
}
