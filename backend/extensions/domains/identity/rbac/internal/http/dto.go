package http

import (
	"regexp"
	"strings"
	"time"
)

var (
	permissionCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$`)
	hexColorRe       = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

type CreatePermissionRequest struct {
	Code        string `json:"code"`
	Category    string `json:"category,omitempty"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
}

type CreateRoleRequest struct {
	Name        string `json:"name"`
	Category    string `json:"category,omitempty"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
}

type UpdateRoleRequest struct {
	Name        *string `json:"name,omitempty"`
	Category    *string `json:"category,omitempty"`
	Color       *string `json:"color,omitempty"`
	Description *string `json:"description,omitempty"`
}

type SetRolePermissionsRequest struct {
	Permissions []string `json:"permissions"`
}

type SetUserRolesRequest struct {
	Roles []string `json:"roles"`
}

type BulkUserRolesRequest struct {
	UIDs    []int64  `json:"uids"`
	RoleIDs []string `json:"roleIds"`
	Mode    string   `json:"mode,omitempty"`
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
	RoleID      string   `json:"roleId"`
	Name        string   `json:"name"`
	Category    string   `json:"category,omitempty"`
	Color       string   `json:"color,omitempty"`
	Description string   `json:"description,omitempty"`
	Permissions []string `json:"permissions"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

type UserRolesData struct {
	AccountID string     `json:"accountId"`
	UID       int64      `json:"uid"`
	Email     string     `json:"email"`
	RoleNames []string   `json:"roleNames"`
	Roles     []RoleData `json:"roles"`
}

type MyPermissionsData struct {
	AccountID    string   `json:"accountId"`
	RoleNames    []string `json:"roleNames"`
	Permissions  []string `json:"permissions"`
	IsSuperAdmin bool     `json:"isSuperAdmin"`
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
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
