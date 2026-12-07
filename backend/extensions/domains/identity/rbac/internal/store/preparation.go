package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const SuperAdminRoleName = "super_admin"

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{ID: "rbac", Order: 10, Suborder: 0, Ensure: func(ctx context.Context, connection dbconn.Connection) error {
		db := dbconn.Database(connection)
		indexes := dbconn.Adapters{}
		if err := EnsureRBACIndexes(ctx, db, indexes); err != nil {
			return err
		}
		return ensureBootstrapRoles(ctx, db)
	}}
}

func ensureBootstrapRoles(ctx context.Context, db *mongo.Database) error {
	now := time.Now().UTC().UnixMilli()
	_, err := db.Collection(rbacRoles).UpdateOne(
		ctx,
		bson.M{"roleName": SuperAdminRoleName},
		bson.M{
			"$setOnInsert": bson.M{
				"roleUuid":           "00000000-0000-7000-8000-000000000001",
				"roleName":           SuperAdminRoleName,
				"roleType":           "system",
				"roleColor":          "#4f46e5",
				"roleDescription":    "Built-in platform administrator role with full console management permissions.",
				"apiPathPermissions": []string{"*"},
				"createDateTime":     now,
				"editDateTime":       now,
			},
		},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}
