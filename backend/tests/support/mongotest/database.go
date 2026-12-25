// Package mongotest provides isolated integration-test resources.
package mongotest

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoDatabase creates a disposable database on the configured test replica set.
// A zero timeout uses the test's own context until its cleanup begins.
func MongoDatabase(t testing.TB, timeout time.Duration) (context.Context, *mongo.Database) {
	t.Helper()
	return MongoDatabaseWithMonitor(t, timeout, nil)
}

// MongoDatabaseWithMonitor allows a test to examine commands issued on its own client.
func MongoDatabaseWithMonitor(t testing.TB, timeout time.Duration, monitor *event.CommandMonitor) (context.Context, *mongo.Database) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping MongoDB-backed test in -short (L1) mode")
	}
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		if os.Getenv("KANRI_ALLOW_SQLITE_ONLY") == "1" {
			t.Skip("skipping MongoDB-backed test in SQLite-only mode (KANRI_TEST_MONGODB_URI unset)")
		}
		t.Fatal("KANRI_TEST_MONGODB_URI must identify a writable, dedicated test replica set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetMonitor(monitor).SetServerSelectionTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("kanri_test_" + bson.NewObjectID().Hex())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := db.Drop(ctx); err != nil {
			t.Error("drop test database:", err)
		}
		if err := client.Disconnect(ctx); err != nil {
			t.Error("disconnect test client:", err)
		}
	})
	ctx := t.Context()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		t.Cleanup(cancel)
	}
	return ctx, db
}
