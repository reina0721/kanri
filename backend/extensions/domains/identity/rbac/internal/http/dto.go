package http

import (
	"regexp"
	"strings"
	"time"
)

var (
	permissionCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9_*-]+)+$`)
	hexColorRe       = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

type CreatePermissionRequest struct {
	Code        string `json:"code"`
	Category    string `json:"category,omitempty"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
}

type CreateRoleRequest struct {
	Name          string   `json:"name"`
	Category      string   `json:"category,omitempty"`
	Color         string   `json:"color,omitempty"`
	Description   string   `json:"description,omitempty"`
	ParentRoleIDs []string `json:"parentRoleIds,omitempty"`
}

type UpdateRoleRequest struct {
	Name          *string   `json:"name,omitempty"`
	Category      *string   `json:"category,omitempty"`
	Color         *string   `json:"color,omitempty"`
	Description   *string   `json:"description,omitempty"`
	ParentRoleIDs *[]string `json:"parentRoleIds,omitempty"`
}

type SetRolePermissionsRequest struct {
	Permissions []string `json:"permissions"`
}

type UserRoleAssignmentReq struct {
	RoleName    string  `json:"roleName"`
	ScopeKind   string  `json:"scopeKind,omitempty"`
	ScopeTeamID string  `json:"scopeTeamId,omitempty"`
	ExpiresAt   *string `json:"expiresAt,omitempty"`
	Note        string  `json:"note,omitempty"`
}

type SetUserRolesRequest struct {
	Roles       []string                `json:"roles,omitempty"`
	Assignments []UserRoleAssignmentReq `json:"assignments,omitempty"`
}

type BulkUserRolesRequest struct {
	UIDs    []int64  `json:"uids"`
	RoleIDs []string `json:"roleIds"`
	Mode    string   `json:"mode,omitempty"`
}

type CreateTeamRoleBindingRequest struct {
	TeamID          string   `json:"teamId"`
	RoleID          string   `json:"roleId,omitempty"`
	RoleName        string   `json:"roleName,omitempty"`
	IncludeSubteams *bool    `json:"includeSubteams,omitempty"`
	MemberRoles     []string `json:"memberRoles,omitempty"`
	ScopeKind       string   `json:"scopeKind,omitempty"`
	ScopeTeamID     string   `json:"scopeTeamId,omitempty"`
	ExpiresAt       *string  `json:"expiresAt,omitempty"`
	Note            string   `json:"note,omitempty"`
}

type UpdateTeamRoleBindingRequest struct {
	IncludeSubteams *bool     `json:"includeSubteams,omitempty"`
	MemberRoles     *[]string `json:"memberRoles,omitempty"`
	ScopeKind       *string   `json:"scopeKind,omitempty"`
	ScopeTeamID     *string   `json:"scopeTeamId,omitempty"`
	ExpiresAt       *string   `json:"expiresAt,omitempty"`
	ClearExpiry     bool      `json:"clearExpiry,omitempty"`
	Note            *string   `json:"note,omitempty"`
}

type BulkUserRoleFailureData struct {
	UID     int64  `json:"uid"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type BulkUserRolesData struct {
	SucceededUIDs []int64                   `json:"succeededUids"`
	Failed        []BulkUserRoleFailureData `json:"failed"`
}

type PermissionData struct {
	PermissionID string `json:"permissionId"`
	Code         string `json:"code"`
	Category     string `json:"category,omitempty"`
	Color        string `json:"color,omitempty"`
	Description  string `json:"description,omitempty"`
	Assigned     bool   `json:"assigned"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type RoleData struct {
	RoleID               string   `json:"roleId"`
	Name                 string   `json:"name"`
	Category             string   `json:"category,omitempty"`
	Color                string   `json:"color,omitempty"`
	Description          string   `json:"description,omitempty"`
	Permissions          []string `json:"permissions"`
	EffectivePermissions []string `json:"effectivePermissions"`
	ParentRoleIDs        []string `json:"parentRoleIds"`
	AssignedUserCount    int64    `json:"assignedUserCount"`
	AssignedTeamCount    int64    `json:"assignedTeamCount"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
}

type UserRoleAssignmentData struct {
	RoleID      string  `json:"roleId"`
	RoleName    string  `json:"roleName"`
	ScopeKind   string  `json:"scopeKind"`
	ScopeTeamID string  `json:"scopeTeamId,omitempty"`
	ExpiresAt   *string `json:"expiresAt,omitempty"`
	Note        string  `json:"note,omitempty"`
	GrantedBy   string  `json:"grantedBy,omitempty"`
	UpdatedAt   string  `json:"updatedAt,omitempty"`
}

type UserRolesData struct {
	AccountID      string                   `json:"accountId"`
	UID            int64                    `json:"uid"`
	Email          string                   `json:"email"`
	RoleNames      []string                 `json:"roleNames"`
	InheritedRoles []string                 `json:"inheritedRoles"`
	EffectiveRoles []string                 `json:"effectiveRoles"`
	Assignments    []UserRoleAssignmentData `json:"assignments"`
	Roles          []RoleData               `json:"roles"`
}

type TeamRoleBindingData struct {
	BindingID       string   `json:"bindingId"`
	TeamID          string   `json:"teamId"`
	TeamName        string   `json:"teamName,omitempty"`
	RoleID          string   `json:"roleId"`
	RoleName        string   `json:"roleName"`
	IncludeSubteams bool     `json:"includeSubteams"`
	MemberRoles     []string `json:"memberRoles"`
	ScopeKind       string   `json:"scopeKind"`
	ScopeTeamID     string   `json:"scopeTeamId,omitempty"`
	ExpiresAt       *string  `json:"expiresAt,omitempty"`
	Note            string   `json:"note,omitempty"`
	CreatedBy       string   `json:"createdBy,omitempty"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
	Inherited       bool     `json:"inherited"`
}

type TeamEffectiveRolesData struct {
	TeamID             string                `json:"teamId"`
	TeamName           string                `json:"teamName,omitempty"`
	DirectBindings     []TeamRoleBindingData `json:"directBindings"`
	InheritedBindings  []TeamRoleBindingData `json:"inheritedBindings"`
	RoleBoundProtected bool                  `json:"roleBoundProtected"`
}

type RoleUserAssigneeData struct {
	AccountID   string  `json:"accountId"`
	UID         int64   `json:"uid"`
	Email       string  `json:"email"`
	ScopeKind   string  `json:"scopeKind"`
	ScopeTeamID string  `json:"scopeTeamId,omitempty"`
	ExpiresAt   *string `json:"expiresAt,omitempty"`
	Note        string  `json:"note,omitempty"`
	UpdatedAt   string  `json:"updatedAt,omitempty"`
}

type RoleAssignmentsData struct {
	RoleID       string                 `json:"roleId"`
	RoleName     string                 `json:"roleName"`
	Users        []RoleUserAssigneeData `json:"users"`
	UsersTotal   int64                  `json:"usersTotal"`
	TeamBindings []TeamRoleBindingData  `json:"teamBindings"`
	TeamsTotal   int64                  `json:"teamsTotal"`
}

type MyPermissionsData struct {
	AccountID    string   `json:"accountId"`
	RoleNames    []string `json:"roleNames"`
	Permissions  []string `json:"permissions"`
	IsSuperAdmin bool     `json:"isSuperAdmin"`
}

type RoleTemplateData struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Permissions []string `json:"permissions"`
}

type PermissionSourceData struct {
	SourceKind        string  `json:"sourceKind"`
	RoleName          string  `json:"roleName"`
	ViaRoleName       string  `json:"viaRoleName,omitempty"`
	TeamID            string  `json:"teamId,omitempty"`
	TeamName          string  `json:"teamName,omitempty"`
	ViaDirectTeamName string  `json:"viaDirectTeamName,omitempty"`
	MatchedMemberRole string  `json:"matchedMemberRole,omitempty"`
	BindingID         string  `json:"bindingId,omitempty"`
	ScopeKind         string  `json:"scopeKind"`
	ScopeTeamID       string  `json:"scopeTeamId,omitempty"`
	ExpiresAt         *string `json:"expiresAt,omitempty"`
}

type ExplainRoleGrantData struct {
	RoleID      string  `json:"roleId"`
	RoleName    string  `json:"roleName"`
	ScopeKind   string  `json:"scopeKind"`
	ScopeTeamID string  `json:"scopeTeamId,omitempty"`
	ExpiresAt   *string `json:"expiresAt,omitempty"`
	Note        string  `json:"note,omitempty"`
}

type ExplainTeamRoleGrantData struct {
	BindingID         string  `json:"bindingId"`
	TeamID            string  `json:"teamId"`
	TeamName          string  `json:"teamName,omitempty"`
	ViaDirectTeamID   string  `json:"viaDirectTeamId,omitempty"`
	ViaDirectTeamName string  `json:"viaDirectTeamName,omitempty"`
	Inherited         bool    `json:"inherited"`
	MatchedMemberRole string  `json:"matchedMemberRole,omitempty"`
	RoleID            string  `json:"roleId"`
	RoleName          string  `json:"roleName"`
	ScopeKind         string  `json:"scopeKind"`
	ScopeTeamID       string  `json:"scopeTeamId,omitempty"`
	ExpiresAt         *string `json:"expiresAt,omitempty"`
	Note              string  `json:"note,omitempty"`
}

type ExplainRoleInheritanceData struct {
	ChildRoleName  string `json:"childRoleName"`
	ParentRoleName string `json:"parentRoleName"`
	ParentRoleID   string `json:"parentRoleId"`
}

type ExplainOrgCeilingDenyData struct {
	TeamID     string `json:"teamId"`
	TeamName   string `json:"teamName,omitempty"`
	Pattern    string `json:"pattern"`
	Permission string `json:"permission"`
}

type ExplainExpiredGrantData struct {
	SourceKind string `json:"sourceKind"`
	RoleName   string `json:"roleName"`
	TeamID     string `json:"teamId,omitempty"`
	TeamName   string `json:"teamName,omitempty"`
	BindingID  string `json:"bindingId,omitempty"`
	ExpiresAt  string `json:"expiresAt"`
}

type ExplainSoDConflictData struct {
	RoleA string `json:"roleA"`
	RoleB string `json:"roleB"`
	Rule  string `json:"rule"`
}

type ExplainEffectivePermissionData struct {
	Code    string                 `json:"code"`
	Sources []PermissionSourceData `json:"sources"`
}

type RBACExplainData struct {
	AccountID            string                           `json:"accountId"`
	UID                  int64                            `json:"uid,omitempty"`
	Email                string                           `json:"email,omitempty"`
	IsSuperAdmin         bool                             `json:"isSuperAdmin"`
	TargetPermission     string                           `json:"targetPermission,omitempty"`
	TargetAllowed        *bool                            `json:"targetAllowed,omitempty"`
	TargetSources        []PermissionSourceData           `json:"targetSources,omitempty"`
	TargetDeniedBy       []ExplainOrgCeilingDenyData      `json:"targetDeniedBy,omitempty"`
	DirectRoles          []ExplainRoleGrantData           `json:"directRoles"`
	InheritedTeamRoles   []ExplainTeamRoleGrantData       `json:"inheritedTeamRoles"`
	InheritedRoleChain   []ExplainRoleInheritanceData     `json:"inheritedRoleChain"`
	EffectiveRoleNames   []string                         `json:"effectiveRoleNames"`
	EffectivePermissions []ExplainEffectivePermissionData `json:"effectivePermissions"`
	DeniedByOrgCeiling   []ExplainOrgCeilingDenyData      `json:"deniedByOrgCeiling"`
	ExpiredGrants        []ExplainExpiredGrantData        `json:"expiredGrants"`
	SoDConflicts         []ExplainSoDConflictData         `json:"sodConflicts"`
}

func formatMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func formatOptionalMillis(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := time.UnixMilli(*ms).UTC().Format(time.RFC3339)
	return &s
}

func parseOptionalRFC3339(raw *string) (*int64, bool) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, true
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(*raw))
	if err != nil {
		return nil, false
	}
	ms := t.UTC().UnixMilli()
	return &ms, true
}

func dedupeTrimmed(in []string) ([]string, bool) {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			return nil, false
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, true
}
