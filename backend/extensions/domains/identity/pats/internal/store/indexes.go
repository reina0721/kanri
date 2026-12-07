package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const colPersonalAccessTokens = "personal-access-tokens"

// EnsureIndexes installs unique and read-path indexes on personal-access-tokens.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return nil
	}
	models := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "tokenId", Value: 1}},
			Options: options.Index().SetName("tokenId_unique").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "tokenHash", Value: 1}},
			Options: options.Index().SetName("tokenHash_unique").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "accountId", Value: 1}, {Key: "revokedAt", Value: 1}, {Key: "createdAt", Value: -1}},
			Options: options.Index().SetName("account_revoked_created"),
		},
		{
			Keys:    bson.D{{Key: "expiresAt", Value: 1}},
			Options: options.Index().SetName("expiresAt_idx"),
		},
	}
	_, err := db.Collection(colPersonalAccessTokens).Indexes().CreateMany(ctx, models)
	return err
}
