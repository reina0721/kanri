package store

type permissionDoc struct {
	PermissionID string `bson:"apiPathUuid"`
	Code         string `bson:"apiPath"`
	Category     string `bson:"apiPathType,omitempty"`
	Color        string `bson:"apiPathColor,omitempty"`
	Description  string `bson:"apiPathDescription,omitempty"`
	Creator      string `bson:"creatorUuid"`
	Editor       string `bson:"lastEditorUuid"`
	Created      int64  `bson:"createDateTime"`
	Edited       int64  `bson:"editDateTime"`
	Assigned     bool   `bson:"isAssignedOnce,omitempty"`
}

type roleDoc struct {
	RoleID      string   `bson:"roleUuid"`
	Name        string   `bson:"roleName"`
	Category    string   `bson:"roleType,omitempty"`
	Color       string   `bson:"roleColor,omitempty"`
	Description string   `bson:"roleDescription,omitempty"`
	Permissions []string `bson:"apiPathPermissions"`
	Creator     string   `bson:"creatorUuid"`
	Editor      string   `bson:"lastEditorUuid"`
	Created     int64    `bson:"createDateTime"`
	Edited      int64    `bson:"editDateTime"`
}
