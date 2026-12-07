package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Indexes interface {
	EnsureUniqueFields(context.Context, *mongo.Collection, ...string) error
	EnsureIndexes(context.Context, *mongo.Collection, bool, ...[]string) error
}

func EnsureUserFactorIndexes(ctx context.Context, db *mongo.Database, indexes Indexes) error {
	if err := indexes.EnsureUniqueFields(ctx, db.Collection("general-email-verification-codes"), "email", "emailLowerCase"); err != nil {
		return err
	}
	if err := indexes.EnsureUniqueFields(ctx, db.Collection("general-2fa-email-verification-codes"), "uuid"); err != nil {
		return err
	}
	if err := indexes.EnsureIndexes(ctx, db.Collection("user-totp-authenticators"), true, []string{"otpAuth"}, []string{"UUID", "secret"}); err != nil {
		return err
	}
	magic := db.Collection("magic-login-tokens")
	if err := indexes.EnsureUniqueFields(ctx, magic, "tokenHash"); err != nil {
		return err
	}
	_, err := magic.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "expiresAt", Value: 1}},
			Options: options.Index().SetName("magic_link_expires_ttl").SetExpireAfterSeconds(0),
		},
		{
			Keys:    bson.D{{Key: "emailLowerCase", Value: 1}, {Key: "createdAt", Value: -1}},
			Options: options.Index().SetName("magic_link_email_created"),
		},
	})
	return err
}
