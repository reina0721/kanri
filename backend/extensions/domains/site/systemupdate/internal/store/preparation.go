package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	ConfigCollection     = "system-update-config"
	OperationsCollection = "system-update-operations"
)

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{ID: "system-update", Order: 160, Suborder: 0, Ensure: func(ctx context.Context, connection dbconn.Connection) error {
		db := dbconn.Database(connection)
		indexes := dbconn.Adapters{}
		cfgCol := db.Collection(ConfigCollection)
		if err := indexes.EnsureUniqueFields(ctx, cfgCol, "configKey"); err != nil {
			return err
		}
		opsCol := db.Collection(OperationsCollection)
		if err := indexes.EnsureUniqueFields(ctx, opsCol, "operationId"); err != nil {
			return err
		}
		_, err := opsCol.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: "createdAt", Value: -1}, {Key: "operationId", Value: -1}},
			Options: options.Index().SetName("system_update_operations_timeline"),
		})
		return err
	}}
}
