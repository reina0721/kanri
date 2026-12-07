package diagnostics

import (
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestLegacyTagNameCollisionCountsDocumentsAcrossNestedArrays(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	c := db.Collection("video-tags")
	const path = "tagNameList.tagName.name"
	tags := func(names ...string) bson.M {
		values := bson.A{}
		for _, n := range names {
			values = append(values, bson.M{"name": n})
		}
		return bson.M{"tagNameList": bson.A{bson.M{"tagName": values}}}
	}
	if _, err := c.InsertMany(ctx, []bson.M{tags("same", "same"), tags("same"), tags("unique", "unique"), tags()}); err != nil {
		t.Fatal(err)
	}
	idx := Index{ID: "tags.name", Collection: c.Name(), Keys: Equal(path), Unique: true}
	out, err := Inspect(ctx, db, []Index{idx})
	if err != nil {
		t.Fatal(err)
	}
	for class, want := range map[string]int64{"data.scalar-duplicate-groups": 0, "data.array-duplicate-groups": 1, "data.array-excess-documents": 1, "data.multikey-unchecked": 1} {
		if n, ok := finding(out, idx.ID, class, "", ""); !ok || n != want {
			t.Fatalf("%s got %d, present %v", class, n, ok)
		}
	}
	// Verify the read-only conclusion independently using a write-capable control.
	_, err = c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: path, Value: 1}}, Options: options.Index().SetUnique(true)})
	if !mongo.IsDuplicateKeyError(err) {
		t.Fatal("control expected an actual unique-key build conflict")
	}
}
