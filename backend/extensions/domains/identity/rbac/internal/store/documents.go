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
	RoleID      string   `ds:"roleUuid"`
	Name        string   `ds:"roleName"`
	Category    string   `ds:"roleType,omitempty"`
	Color       string   `ds:"roleColor,omitempty"`
	Description string   `ds:"roleDescription,omitempty"`
	Permissions []string `ds:"apiPathPermissions"`
	Creator     string   `ds:"creatorUuid"`
	Editor      string   `ds:"lastEditorUuid"`
	Created     int64    `ds:"createDateTime"`
	Edited      int64    `ds:"editDateTime"`
}

type roleAssignmentDoc struct {
	AccountID string `ds:"accountId"`
	RoleUUID  string `ds:"roleUuid"`
	RoleName  string `ds:"roleName"`
	UpdatedAt int64  `ds:"editDateTime"`
}
