package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{ID: "invitations", Order: 20, Suborder: 2, Ensure: func(ctx context.Context, connection dbconn.Connection) error {
		db := dbconn.Database(connection)
		col := db.Collection("user-invitation-codes")
		indexes := dbconn.Adapters{}
		if err := indexes.EnsureUniqueFields(ctx, col, "invitationCode"); err != nil {
			return err
		}
		_, err := col.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: "creatorUid", Value: 1}, {Key: "generationDateTime", Value: -1}},
			Options: options.Index().SetName("invitations_creator_generated"),
		})
		return err
	}}
}
