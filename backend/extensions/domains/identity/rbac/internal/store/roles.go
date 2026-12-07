package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

func (r *RBAC) CreateRole(ctx context.Context, rec api.RoleRecord) (api.RoleRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleRecord{}, err
	}
	perms := rec.Permissions
	if perms == nil {
		perms = []string{}
	}
	doc := roleDoc{
		RoleID:      rec.RoleID,
		Name:        rec.Name,
		Category:    rec.Category,
		Color:       rec.Color,
		Description: rec.Description,
		Permissions: perms,
		Creator:     rec.CreatorID,
		Editor:      rec.EditorID,
		Created:     rec.CreatedAt,
		Edited:      rec.EditedAt,
	}
	if err := st.Collection(rbacRoles).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.RoleRecord{}, api.ErrDuplicate
		}
		return api.RoleRecord{}, err
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	rec.Permissions = perms
	return rec, nil
}

func (r *RBAC) DeleteRole(ctx context.Context, roleID string) error {
	st, err := r.store()
	if err != nil {
		return err
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		deleted, err := st.Collection(rbacRoles).DeleteOne(tx, datastore.Eq("roleUuid", roleID))
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrAbsent
		}
		_, err = st.Collection(rbacAssignments).DeleteMany(tx, datastore.Eq("roleUuid", roleID))
		return err
	})
	if err != nil {
		return err
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return nil
}

func (r *RBAC) SetRolePermissions(ctx context.Context, roleID, actorID string, codes []string, now int64) (api.RoleRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleRecord{}, err
	}
	if codes == nil {
		codes = []string{}
	}
	var updated roleDoc
	err = st.WithinTx(ctx, func(tx context.Context) error {
		if err := lockPermissionCodes(tx, st.Collection(rbacPaths), codes); err != nil {
			return err
		}
		upd := datastore.NewUpdate().
			Set("apiPathPermissions", codes).
			Set("lastEditorUuid", actorID).
			Set("editDateTime", now)
		found, err := st.Collection(rbacRoles).FindOneAndUpdate(
			tx,
			datastore.Eq("roleUuid", roleID),
			upd,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		return nil
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return toRoleRecord(updated), err
}
