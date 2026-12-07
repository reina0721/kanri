package store

import (
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestRBACIndexConflictIsNonDestructive(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	_, err := db.Collection(rbacPaths).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "apiPath", Value: 1}}, Options: options.Index().SetName("non_unique")})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureRBACIndexes(ctx, db, mongoadapters.Adapters()); err == nil {
		t.Fatal("accepted incompatible index")
	}
	for range 2 {
		if _, err = db.Collection(rbacPaths).InsertOne(ctx, bson.M{"apiPath": "admin.same"}); err != nil {
			t.Fatal(err)
		}
	}
}
