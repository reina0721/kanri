package store

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type Management struct{ *RBAC }

func accountError(err error) error {
	var absent interface {
		error
		AccountAbsent() bool
	}
	if errors.Is(err, datastore.ErrNotFound) || errors.As(err, &absent) && absent.AccountAbsent() {
		return errors.Join(api.ErrAbsent, err)
	}
	return err
}

func toPermissionRecord(d permissionDoc) api.PermissionRecord {
	return api.PermissionRecord{
		PermissionID: d.PermissionID,
		Code:         d.Code,
		Category:     d.Category,
		Color:        d.Color,
		Description:  d.Description,
		CreatorID:    d.Creator,
		EditorID:     d.Editor,
		CreatedAt:    d.Created,
		EditedAt:     d.Edited,
		Assigned:     d.Assigned,
	}
}

func toRoleRecord(d roleDoc) api.RoleRecord {
	perms := d.Permissions
	if perms == nil {
		perms = []string{}
	}
	parents := d.ParentRoleIDs
	if parents == nil {
		parents = []string{}
	}
	return api.RoleRecord{
		RoleID:        d.RoleID,
		Name:          d.Name,
		Category:      d.Category,
		Color:         d.Color,
		Description:   d.Description,
		Permissions:   perms,
		ParentRoleIDs: parents,
		CreatorID:     d.Creator,
		EditorID:      d.Editor,
		CreatedAt:     d.Created,
		EditedAt:      d.Edited,
	}
}

func dedupeStrings(values []string) []string {
	if len(values) <= 1 {
		return values
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
