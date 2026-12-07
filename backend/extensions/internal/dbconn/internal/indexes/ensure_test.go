package indexes

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/testdata/fixture"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func definitions(t *testing.T, ctx context.Context, c *mongo.Collection) map[string]bson.Raw {
	t.Helper()
	cursor, err := c.Indexes().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var rows []bson.Raw
	if err = cursor.All(ctx, &rows); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]bson.Raw, len(rows))
	for _, row := range rows {
		byName[row.Lookup("name").StringValue()] = row
	}
	return byName
}

func TestEnsureIndexesPreservesCompatibleDefinitionsAndFieldOrder(t *testing.T) {
	ctx := t.Context()
	c := fixture.Database(t).Collection("pairs")
	keys := bson.D{{Key: "owner", Value: -1}, {Key: "code", Value: 1}}
	_, err := c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: keys, Options: options.Index().SetName("custom_descending").SetUnique(true)})
	if err != nil {
		t.Fatal(err)
	}
	before := definitions(t, ctx, c)
	if err = EnsureIndexes(ctx, c, true, []string{"owner", "code"}); err != nil {
		t.Fatal(err)
	}
	if err = EnsureIndexes(ctx, c, false, []string{"owner", "code"}); err != nil {
		t.Fatal(err)
	}
	if len(before) != 2 || !reflect.DeepEqual(before, definitions(t, ctx, c)) {
		t.Fatal("compatible named compound index was changed")
	}
	if err = EnsureIndexes(ctx, c, true, []string{"code", "owner"}); err != nil {
		t.Fatal(err)
	}
	after := definitions(t, ctx, c)
	if len(after) != 3 || !reflect.DeepEqual(before["custom_descending"], after["custom_descending"]) {
		t.Fatal("compound key order was ignored or old index replaced")
	}
	var actual struct {
		Key    bson.D
		Unique bool
	}
	if err = bson.Unmarshal(after["code_1_owner_1"], &actual); err != nil || !actual.Unique || !reflect.DeepEqual(actual.Key, bson.D{{Key: "code", Value: int32(1)}, {Key: "owner", Value: int32(1)}}) {
		t.Fatal("missing reversed full unique index", actual, err)
	}
}

func TestEnsureUniqueRejectsConflictingDefinitionsWithoutModification(t *testing.T) {
	ctx := t.Context()
	db := fixture.Database(t)
	cases := []struct {
		name    string
		options *options.IndexOptionsBuilder
	}{
		{"nonunique", options.Index()},
		{"sparse", options.Index().SetUnique(true).SetSparse(true)},
		{"partial", options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"active": true})},
		{"collation", options.Index().SetUnique(true).SetCollation(&options.Collation{Locale: "en", Strength: 2})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := db.Collection(tc.name)
			const alias = "custom_index"
			_, err := c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "value", Value: -1}}, Options: tc.options.SetName(alias)})
			if err != nil {
				t.Fatal(err)
			}
			before := definitions(t, ctx, c)
			if err = EnsureUniqueFields(ctx, c, "value", "later"); err == nil || !strings.Contains(err.Error(), alias) || !strings.Contains(err.Error(), "requires a full unique index") {
				t.Fatal("wrong incompatible index diagnostic", err)
			}
			if len(before) != 2 || !reflect.DeepEqual(before, definitions(t, ctx, c)) {
				t.Fatal("conflicting index was altered or subsequent field was indexed")
			}
		})
	}
	c := db.Collection("duplicates")
	if _, err := c.InsertMany(ctx, []bson.M{{"value": 1}, {"value": 1}}); err != nil {
		t.Fatal(err)
	}
	err := EnsureUniqueFields(ctx, c, "value", "later")
	if err == nil || !strings.Contains(err.Error(), "contains duplicate indexed values") {
		t.Fatal("duplicate input unexpectedly accepted", err)
	}
	if n, err := c.CountDocuments(ctx, bson.M{}); err != nil || n != 2 || len(definitions(t, ctx, c)) != 1 {
		t.Fatal("existing duplicates or indexes were changed", n, err)
	}
}
