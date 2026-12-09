package http

import (
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/locales"
)

func toPermissionData(accepted []string, r api.PermissionRecord) PermissionData {
	// A user-created permission may reuse a built-in code after its seed row was removed.
	if r.PermissionID == builtin.PermissionID(r.Code) {
		for _, p := range builtin.Permissions() {
			if p.Code == r.Code {
				_, r.Description = locales.Catalog().Render(accepted, p.DescriptionKey, nil)
				break
			}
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
	}
	perms := r.Permissions
	if perms == nil {
		perms = []string{}
	}
	return RoleData{
		RoleID:      r.RoleID,
		Name:        r.Name,
		Category:    r.Category,
		Color:       r.Color,
		Description: r.Description,
		Permissions: perms,
		CreatedAt:   formatMillis(r.CreatedAt),
		UpdatedAt:   formatMillis(r.EditedAt),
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
	return ids
}

func descriptionMatches(accepted []string, query, key string) bool {
	if query == "" {
		return false
	}
	_, text := locales.Catalog().Render(accepted, key, nil)
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
