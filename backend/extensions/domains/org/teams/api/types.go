// Package api exposes narrow organizational team and membership contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound           = errors.New("team not found")
	ErrParentNotFound     = errors.New("parent team not found")
	ErrSlugTaken          = errors.New("team slug already exists")
	ErrHierarchyCycle     = errors.New("team hierarchy cycle detected")
	ErrHierarchyDepth     = errors.New("team hierarchy exceeds maximum depth")
	ErrHasChildTeams      = errors.New("team still has child teams")
	ErrMemberNotFound     = errors.New("team member not found")
	ErrInvalidInput       = errors.New("invalid team input")
	ErrPermissionDenied   = errors.New("team management denied")
	ErrReportingCycle     = errors.New("reporting line cycle detected")
	ErrReportingDepth     = errors.New("reporting line exceeds maximum depth")
	ErrLastOwnerProtected = errors.New("cannot remove or demote last team owner")
)

const (
	KindOrganization = "organization"
	KindDepartment   = "department"
	KindGroup        = "group"

	RoleOwner   = "owner"
	RoleManager = "manager"
	RoleMember  = "member"
)

// TeamSummary is an unnamed struct alias exposed via teams.membership@1 so sibling
// leaves (access/acl, library/spaces) read team metadata without cross-leaf imports.
type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

// Membership is the narrow cached read port exposed as teams.membership@1.
type Membership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

// AccountTeamsBatchReader optionally extends Membership for bulk account-to-team
// hydration (for example in admin user listings) without N+1 queries.
type AccountTeamsBatchReader interface {
	BatchAccountTeams(ctx context.Context, accountIDs []string) (map[string][]TeamSummary, error)
}

// MemberAssigner is the narrow structural write SPI (teams.member-assigner@1) used by
// identity/accounts to validate and assign optional organizations/departments during user creation.
type MemberAssigner interface {
	ValidateTeamsExist(ctx context.Context, teamIDs []string) ([]string, error)
	AssignAccountTeams(ctx context.Context, accountID string, teamIDs []string, role, actorID string, now int64) error
}

// TeamMembershipEntry is an unnamed struct alias exposed via teams.membership@1
// so rbac and other sibling leaves resolve direct team roles and ancestor chains without cross-leaf imports.
type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

// OrgCeilingEntry identifies one org node's RBAC permission ceiling (SCP explicit deny patterns).
type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

// AccountOrgContext is an unnamed struct alias returned by the optional OrgContextReader
// extension on teams.membership@1.
type AccountOrgContext = struct {
	DirectTeams       []TeamMembershipEntry
	EffectiveTeamIDs  []string
	ManagedTeamIDs    []string // teams (plus descendants when inherited) where account holds owner/manager
	OrgCeilings       []OrgCeilingEntry
	ManagerAccountID  string
	AncestorManagers  []string
	PrimaryTeamID     string
	SubordinateIDs    []string // direct + indirect subordinates (populated when requested)
}

// TeamOwnerRef is an unnamed struct alias returned by ResolveTeamOwners for org-aware approval routing.
type TeamOwnerRef = struct {
	TeamID          string
	TeamName        string
	LeadAccountID   string
	OwnerAccountIDs []string
}

// ReportingLine captures one employee's direct manager, precomputed manager chain, and primary department.
// Unnamed struct alias so sibling leaves (e.g. identity/profiles) can hydrate reporting info without imports.
type ReportingLine = struct {
	AccountID          string
	ManagerAccountID   string
	AncestorManagerIDs []string
	PrimaryTeamID      string
	UpdatedBy          string
	UpdatedAt          int64
}

type Team struct {
	TeamID                string
	Slug                  string
	Name                  string
	Description           string
	Kind                  string
	ParentTeamID          string
	AncestorTeamIDs       []string
	LeadAccountID         string
	DeniedRBACPermissions []string
	MemberCount           int64
	CreatedBy             string
	CreatedAt             int64
	UpdatedAt             int64
}

type Member struct {
	TeamID    string
	AccountID string
	Role      string
	AddedBy   string
	AddedAt   int64
}

type CreateTeamInput struct {
	Slug                  string
	Name                  string
	Description           string
	Kind                  string
	ParentTeamID          string
	LeadAccountID         string
	DeniedRBACPermissions []string
	MaxDepth              int
	ActorID               string
	Now                   int64
}

type UpdateTeamInput struct {
	TeamID                   string
	Slug                     *string
	Name                     *string
	Description              *string
	Kind                     *string
	ParentTeamID             *string
	ClearParent              bool
	LeadAccountID            *string
	ClearLead                bool
	DeniedRBACPermissions    []string
	HasDeniedRBACPermissions bool
	MaxDepth                 int
	Now                      int64
}

type BatchMemberEntry struct {
	AccountID string
	Role      string
}

type BulkUsersTeamsInput struct {
	AccountIDs []string
	TeamIDs    []string
	Mode       string // "add" | "remove" | "replace"
	Role       string // "member" | "manager" | "owner"
	ActorID    string
	Now        int64
}

type BulkUsersTeamsFailure struct {
	AccountID string
	Code      string
	Message   string
}

type BulkUsersTeamsResult struct {
	SucceededAccountIDs []string
	Failed              []BulkUsersTeamsFailure
}

type TeamSearchFilter struct {
	Kind         string
	ParentTeamID *string
	Query        string
	Page         int
	PageSize     int
}

// SearchStore optionally extends Store with server-side search filtering over teams and members.
type SearchStore interface {
	SearchTeams(ctx context.Context, filter TeamSearchFilter) ([]Team, int64, error)
	SearchMembers(ctx context.Context, teamID, query string, page, pageSize int) ([]Member, int64, error)
}

// ExternalTeamInput is an unnamed struct alias exposed via teams.directory-sync@1.
type ExternalTeamInput = struct {
	ExternalID  string
	Source      string // e.g. "scim" | "ldap" | "sso"
	Name        string
	Description string
	Kind        string
	ActorID     string
	Now         int64
}

// ExternalTeamSummary is an unnamed struct alias returned by external directory listing.
type ExternalTeamSummary = struct {
	TeamID     string
	ExternalID string
	Source     string
	Name       string
	Kind       string
}

// DirectorySync is the narrow write SPI (teams.directory-sync@1) used by identity/federation
// to synchronize enterprise SCIM 2.0 / LDAP / SSO departments and memberships without cross-leaf imports.
type DirectorySync interface {
	UpsertExternalTeam(ctx context.Context, in ExternalTeamInput) (teamID string, err error)
	SyncExternalMembers(ctx context.Context, teamID string, accountIDs []string, actorID string, now int64) error
	EnsureExternalMember(ctx context.Context, teamID, accountID, actorID string, now int64) error
	SyncReportingManager(ctx context.Context, accountID, managerAccountID, actorID string, now int64) error
	RemoveAccountFromSource(ctx context.Context, accountID, source string, now int64) error
}

// ExternalTeamLister optionally extends DirectorySync for paginated SCIM 2.0 /Groups listing.
type ExternalTeamLister interface {
	ListExternalTeams(ctx context.Context, source string, startIndex, count int) ([]ExternalTeamSummary, int64, error)
}

// ExternalMemberEnsurer is retained as an alias for callers that check additive membership sync methods.
type ExternalMemberEnsurer interface {
	EnsureExternalMember(ctx context.Context, teamID, accountID, actorID string, now int64) error
	SyncReportingManager(ctx context.Context, accountID, managerAccountID, actorID string, now int64) error
}

type Store interface {
	Membership
	CreateTeam(ctx context.Context, in CreateTeamInput) (Team, error)
	GetTeam(ctx context.Context, teamID string) (Team, error)
	ListTeams(ctx context.Context, kind string, parentTeamID *string, page, pageSize int) ([]Team, int64, error)
	CountTeams(ctx context.Context) (int64, error)
	UpdateTeam(ctx context.Context, in UpdateTeamInput) (Team, error)
	DeleteTeam(ctx context.Context, teamID string, now int64) error
	UpsertMember(ctx context.Context, teamID, accountID, role, actorID string, now int64) (Member, error)
	RemoveMember(ctx context.Context, teamID, accountID string, now int64) error
	ListMembers(ctx context.Context, teamID string, page, pageSize int) ([]Member, int64, error)
	GetMemberRole(ctx context.Context, teamID, accountID string) (string, bool, error)
	ListAccountTeams(ctx context.Context, accountID string) ([]Team, []Member, error)
	CleanupAccount(ctx context.Context, accountID string, now int64) error
}
