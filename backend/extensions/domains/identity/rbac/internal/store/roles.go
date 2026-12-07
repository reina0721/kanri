package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (r *RBAC) CreateRole(ctx context.Context, rec api.RoleRecord) (api.RoleRecord, error) {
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
	_, err := dbconn.Database(r.DB).Collection(rbacRoles).InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return api.RoleRecord{}, api.ErrDuplicate
	}
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	rec.Permissions = perms
	return rec, err
}

func (r *RBAC) DeleteRole(ctx context.Context, roleID string) error {
	res, err := dbconn.Database(r.DB).Collection(rbacRoles).DeleteOne(ctx, bson.M{"roleUuid": roleID})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return api.ErrAbsent
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return nil
}

func (r *RBAC) SetRolePermissions(ctx context.Context, roleID, actorID string, codes []string, now int64) (api.RoleRecord, error) {
	if codes == nil {
		codes = []string{}
	}
	var updated roleDoc
	err := r.Tx.Within(ctx, func(tx context.Context) error {
		if err := lockRBACReferences(tx, dbconn.Database(r.DB).Collection(rbacPaths), "apiPath", codes); err != nil {
			return err
		}
		update := bson.M{"$set": bson.M{"apiPathPermissions": codes, "lastEditorUuid": actorID, "editDateTime": now}}
		err := dbconn.Database(r.DB).Collection(rbacRoles).FindOneAndUpdate(
			tx,
			bson.M{"roleUuid": roleID},
			update,
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&updated)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrAbsent
		}
		return err
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return toRoleRecord(updated), err
}
