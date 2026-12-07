package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

func (r *RBAC) CreatePermission(ctx context.Context, rec api.PermissionRecord) (api.PermissionRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.PermissionRecord{}, err
	}
	doc := permissionDoc{
		PermissionID: rec.PermissionID,
		Code:         rec.Code,
		Category:     rec.Category,
		Color:        rec.Color,
		Description:  rec.Description,
		Creator:      rec.CreatorID,
		Editor:       rec.EditorID,
		Created:      rec.CreatedAt,
		Edited:       rec.EditedAt,
	}
	if err := st.Collection(rbacPaths).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.PermissionRecord{}, api.ErrDuplicate
		}
		return api.PermissionRecord{}, err
	}
	return rec, nil
}

func (r *RBAC) DeletePermission(ctx context.Context, permissionID string) error {
	st, err := r.store()
	if err != nil {
		return err
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		paths := st.Collection(rbacPaths)
		filter := datastore.Eq("apiPathUuid", permissionID)
		if err := paths.LockForUpdate(tx, filter); err != nil {
			return err
		}
		var doc permissionDoc
		found, err := paths.FindOne(tx, filter, &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		assigned, err := st.Collection(rbacRoles).FindOne(tx, datastore.ArrayContains("apiPathPermissions", doc.Code), nil, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if assigned {
			return api.ErrRBACAssigned
		}
		deleted, err := paths.DeleteOne(tx, filter)
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrAbsent
		}
		return nil
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return err
}
