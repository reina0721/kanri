package store

import (
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Management struct{ *RBAC }

func accountError(err error) error {
	var absent interface {
		error
		AccountAbsent() bool
	}
	if errors.Is(err, mongo.ErrNoDocuments) || errors.As(err, &absent) && absent.AccountAbsent() {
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
	return api.RoleRecord{
		RoleID:      d.RoleID,
		Name:        d.Name,
		Category:    d.Category,
		Color:       d.Color,
		Description: d.Description,
		Permissions: perms,
		CreatorID:   d.Creator,
		EditorID:    d.Editor,
		CreatedAt:   d.Created,
		EditedAt:    d.Edited,
	}
}
