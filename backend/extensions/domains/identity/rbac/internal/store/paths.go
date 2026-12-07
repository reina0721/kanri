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

func (r *RBAC) CreatePermission(ctx context.Context, rec api.PermissionRecord) (api.PermissionRecord, error) {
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
	_, err := dbconn.Database(r.DB).Collection(rbacPaths).InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return api.PermissionRecord{}, api.ErrDuplicate
	}
	return rec, err
}

func (r *RBAC) DeletePermission(ctx context.Context, permissionID string) error {
	err := r.Tx.Within(ctx, func(tx context.Context) error {
		var doc permissionDoc
		err := dbconn.Database(r.DB).Collection(rbacPaths).FindOneAndDelete(tx, bson.M{"apiPathUuid": permissionID}).Decode(&doc)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrAbsent
		}
		if err != nil {
			return err
		}
		err = dbconn.Database(r.DB).Collection(rbacRoles).FindOne(tx, bson.M{"apiPathPermissions": doc.Code}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil
		}
		if err != nil {
			return err
		}
		return api.ErrRBACAssigned // Roll back the deletion.
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return err
}
