package mongotest

import (
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMongoDatabaseIsolatesAndDropsOnlyItsOwnDatabase(t *testing.T) {
	ctx, outer := MongoDatabase(t, 0)
	sentinel := bson.M{"_id": "sentinel"}
	if _, err := outer.Collection("fixture").InsertOne(ctx, sentinel); err != nil {
		t.Fatal(err)
	}
	var innerName string
	if !t.Run("nested fixture", func(t *testing.T) {
		innerCtx, inner := MongoDatabase(t, 10*time.Second)
		innerName = inner.Name()
		deadline, bounded := innerCtx.Deadline()
		if !bounded || time.Until(deadline) > 10*time.Second {
			t.Fatal("nested fixture did not apply the caller deadline")
		}
		if innerName == outer.Name() {
			t.Fatalf("nested fixture reused the outer database %q", innerName)
		}
		if _, err := inner.Collection("fixture").InsertOne(innerCtx, sentinel); err != nil {
			t.Fatalf("insert same sentinel in nested database: %v", err)
		}
		// Observe the nested database through a client which survives this subtest.
		if err := outer.Client().Database(innerName).Collection("fixture").FindOne(ctx, sentinel).Err(); err != nil {
			t.Fatalf("read nested sentinel before cleanup: %v", err)
		}
	}) {
		return
	}

	names, err := outer.Client().ListDatabaseNames(ctx, bson.M{"name": innerName})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(names, innerName) {
		t.Errorf("nested database %q survived fixture cleanup", innerName)
	}
	if err := outer.Collection("fixture").FindOne(ctx, sentinel).Err(); err != nil {
		t.Errorf("read outer sentinel after nested cleanup: %v", err)
	}
}
