package http

import (
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/locales"
)

func localizedPermissionKey(code string) (string, bool) {
	for _, p := range builtin.Permissions() {
		if p.Code == code {
			return p.DescriptionKey, true
		}
	}
	if code == "spaces.create" {
		return "rbac.perm_spaces_create", true
	}
	return "", false
}

func toPermissionData(accepted []string, r api.PermissionRecord) PermissionData {
	// A user-created permission may reuse a built-in code after its seed row was removed.
	if r.PermissionID == builtin.PermissionID(r.Code) {
		if key, ok := localizedPermissionKey(r.Code); ok {
			_, r.Description = locales.Catalog().Render(accepted, key, nil)
		}
	}
	return PermissionData{
		PermissionID: r.PermissionID,
		Code:         r.Code,
		Category:     r.Category,
		Color:        r.Color,
		Description:  r.Description,
		Assigned:     r.Assigned,
		CreatedAt:    formatMillis(r.CreatedAt),
		UpdatedAt:    formatMillis(r.EditedAt),
	}
}

func toRoleData(accepted []string, r api.RoleRecord) RoleData {
	if r.RoleID == builtin.SuperAdminID && r.Name == builtin.SuperAdminName {
		_, r.Description = locales.Catalog().Render(accepted, builtin.SuperAdminDescription, nil)
	} else if r.RoleID == builtin.DefaultUserRoleID && r.Name == builtin.DefaultUserRoleName && strings.TrimSpace(r.Description) == "" {
		_, r.Description = locales.Catalog().Render(accepted, builtin.DefaultUserRoleDescription, nil)
	}
	perms := r.Permissions
	if perms == nil {
		perms = []string{}
	}
	effPerms := r.EffectivePermissions
	if effPerms == nil {
		effPerms = perms
	}
	parents := r.ParentRoleIDs
	if parents == nil {
		parents = []string{}
	}
	return RoleData{
		RoleID:               r.RoleID,
		Name:                 r.Name,
		Category:             r.Category,
		Color:                r.Color,
		Description:          r.Description,
		Permissions:          perms,
		EffectivePermissions: effPerms,
		ParentRoleIDs:        parents,
		AssignedUserCount:    r.AssignedUserCount,
		AssignedTeamCount:    r.AssignedTeamCount,
		CreatedAt:            formatMillis(r.CreatedAt),
		UpdatedAt:            formatMillis(r.EditedAt),
	}
}

func matchingPermissionIDs(accepted []string, query string) []string {
	if query == "" {
		return nil
	}
	var ids []string
	for _, p := range builtin.Permissions() {
		if descriptionMatches(accepted, query, p.DescriptionKey) {
			ids = append(ids, builtin.PermissionID(p.Code))
		}
	}
	if descriptionMatches(accepted, query, "rbac.perm_spaces_create") {
		ids = append(ids, builtin.PermissionID("spaces.create"))
	}
	return ids
}

func descriptionMatches(accepted []string, query, key string) bool {
	if query == "" {
		return false
	}
	_, text := locales.Catalog().Render(accepted, key, nil)
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
