// Package store implements MongoDB persistence, index preparation, L1 caching,
// cross-node invalidation, and deterministic feature-flag evaluation for domains.runtimeconfig.
package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	SettingsCollection        = "runtime-settings"
	SettingRevisionsCollection = "runtime-setting-revisions"
	FlagsCollection           = "feature-flags"
	FlagRevisionsCollection   = "feature-flag-revisions"
)

// Preparation declares MongoDB collections and unique indexes owned by domains.runtimeconfig.
func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "runtimeconfig",
		Order:    165,
		Suborder: 0,
		Ensure: func(ctx context.Context, connection dbconn.Connection) error {
			return EnsureIndexes(ctx, dbconn.Database(connection))
		},
	}
}

// EnsureIndexes installs unique and timeline indexes on all four runtimeconfig collections.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	adapters := dbconn.Adapters{}

	if err := adapters.EnsureUniqueFields(ctx, db.Collection(SettingsCollection), "namespace"); err != nil {
		return err
	}
	if _, err := db.Collection(SettingRevisionsCollection).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{
			{Key: "namespace", Value: 1},
			{Key: "version", Value: -1},
		},
		Options: options.Index().SetName("runtime_setting_revisions_ns_version_unique").SetUnique(true),
	}); err != nil {
		return err
	}

	if err := adapters.EnsureUniqueFields(ctx, db.Collection(FlagsCollection), "key"); err != nil {
		return err
	}
	if _, err := db.Collection(FlagRevisionsCollection).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{
			{Key: "key", Value: 1},
			{Key: "version", Value: -1},
		},
		Options: options.Index().SetName("feature_flag_revisions_key_version_unique").SetUnique(true),
	}); err != nil {
		return err
	}
	return nil
}
