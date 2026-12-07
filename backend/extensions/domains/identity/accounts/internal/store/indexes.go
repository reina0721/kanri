package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type UniqueIndexes interface {
	EnsureUniqueFields(context.Context, *mongo.Collection, ...string) error
}

func Ensure(ctx context.Context, db *mongo.Database, indexes UniqueIndexes) error {
	auths := db.Collection("user-auths")
	if err := indexes.EnsureUniqueFields(ctx, auths, "UUID", "uid", "email", "emailLowerCase"); err != nil {
		return err
	}
	if _, err := auths.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "restrictionState", Value: 1}, {Key: "restrictedAt", Value: -1}, {Key: "uid", Value: 1}},
			Options: options.Index().SetName("account_restriction_state"),
		},
		{
			Keys:    bson.D{{Key: "lifecycleState", Value: 1}, {Key: "scheduledDeletionAt", Value: 1}},
			Options: options.Index().SetName("account_lifecycle_scheduled_deletion"),
		},
	}); err != nil {
		return err
	}
	sess := db.Collection("user_sessions")
	if err := indexes.EnsureUniqueFields(ctx, sess, "sessionId", "tokenHash"); err != nil {
		return err
	}
	if _, err := sess.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "accountId", Value: 1}, {Key: "revokedAt", Value: 1}},
			Options: options.Index().SetName("account_active_sessions"),
		},
		{
			Keys:    bson.D{{Key: "expiresAtDate", Value: 1}},
			Options: options.Index().SetName("session_expires_ttl").SetExpireAfterSeconds(0),
		},
	}); err != nil {
		return err
	}
	quizBank := db.Collection("entrance-quiz-bank")
	if err := indexes.EnsureUniqueFields(ctx, quizBank, "questionId"); err != nil {
		return err
	}
	if _, err := quizBank.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "active", Value: 1}, {Key: "order", Value: 1}},
		Options: options.Index().SetName("entrance_quiz_active_order"),
	}); err != nil {
		return err
	}
	quizPasses := db.Collection("entrance-quiz-passes")
	if err := indexes.EnsureUniqueFields(ctx, quizPasses, "tokenHash"); err != nil {
		return err
	}
	if _, err := quizPasses.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "expiresAtDate", Value: 1}},
		Options: options.Index().SetName("entrance_quiz_pass_expires_ttl").SetExpireAfterSeconds(0),
	}); err != nil {
		return err
	}
	return nil
}
