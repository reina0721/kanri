package store

type permissionDoc struct {
	PermissionID string `ds:"apiPathUuid"`
	Code         string `ds:"apiPath"`
	Category     string `ds:"apiPathType,omitempty"`
	Color        string `ds:"apiPathColor,omitempty"`
	Description  string `ds:"apiPathDescription,omitempty"`
	Creator      string `ds:"creatorUuid"`
	Editor       string `ds:"lastEditorUuid"`
	Created      int64  `ds:"createDateTime"`
	Edited       int64  `ds:"editDateTime"`
	Assigned     bool   `ds:"isAssignedOnce,omitempty"`
}

type roleDoc struct {
	RoleID        string   `ds:"roleUuid"`
	Name          string   `ds:"roleName"`
	Category      string   `ds:"roleType,omitempty"`
	Color         string   `ds:"roleColor,omitempty"`
	Description   string   `ds:"roleDescription,omitempty"`
	Permissions   []string `ds:"apiPathPermissions"`
	ParentRoleIDs []string `ds:"parentRoleIds,omitempty"`
	Creator       string   `ds:"creatorUuid"`
	Editor        string   `ds:"lastEditorUuid"`
	Created       int64    `ds:"createDateTime"`
	Edited        int64    `ds:"editDateTime"`
}

type roleAssignmentDoc struct {
	AccountID   string `ds:"accountId"`
	RoleUUID    string `ds:"roleUuid"`
	RoleName    string `ds:"roleName"`
	ScopeKind   string `ds:"scopeKind,omitempty"`
	ScopeTeamID string `ds:"scopeTeamId,omitempty"`
	ExpiresAt   *int64 `ds:"expiresAt,omitempty"`
	Note        string `ds:"note,omitempty"`
	GrantedBy   string `ds:"grantedBy,omitempty"`
	UpdatedAt   int64  `ds:"editDateTime"`
}

type teamRoleBindingDoc struct {
	BindingID       string   `ds:"bindingId"`
	TeamID          string   `ds:"teamId"`
	RoleUUID        string   `ds:"roleUuid"`
	RoleName        string   `ds:"roleName"`
	IncludeSubteams bool     `ds:"includeSubteams"`
	MemberRoles     []string `ds:"memberRoles,omitempty"`
	ScopeKind       string   `ds:"scopeKind,omitempty"`
	ScopeTeamID     string   `ds:"scopeTeamId,omitempty"`
	ExpiresAt       *int64   `ds:"expiresAt,omitempty"`
	Note            string   `ds:"note,omitempty"`
	CreatedBy       string   `ds:"createdBy,omitempty"`
	CreatedAt       int64    `ds:"createdAt"`
	UpdatedAt       int64    `ds:"updatedAt"`
}
