package diagnostics

import (
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"strings"
	"testing"
)

func TestRetentionRejectsRawCollectionWithViewName(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	const material = "synthetic-unfiltered-sentinel"
	if _, err := db.Collection("shadow").InsertOne(ctx, bson.M{"private": material}); err != nil {
		t.Fatal(err)
	}
	reader := Reader{Handle: fixedDB{db}}
	rows, err := reader.CountMongoView(ctx, "shadow", bson.M{"private": "$private"})
	if err == nil || len(rows) != 0 || strings.Contains(err.Error(), material) {
		t.Fatal("raw collection masqueraded as authorized view")
	}
	if n, err := db.Collection("shadow").CountDocuments(ctx, bson.M{"private": material}); err != nil || n != 1 {
		t.Fatal("read-only failure changed source")
	}
}

type fixedDB struct{ db *mongo.Database }

func (d fixedDB) Database() *mongo.Database { return d.db }
