package bson

import (
	"encoding/json"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/testdata/fixture"
	driverbson "go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestAggregateRowsDecodesNestedDocumentsAndKeepsEmptyList(t *testing.T) {
	db := fixture.Database(t)
	ctx := t.Context()
	const name = "profiles"
	err := db.CreateCollection(ctx, name, options.CreateCollection().SetCollation(&options.Collation{Locale: "en", Strength: 2}))
	if err != nil {
		t.Fatal(err)
	}
	c := Documents(db, name)
	for _, label := range []string{"Alpha", "alpha"} {
		_, err := c.InsertOne(ctx, driverbson.M{"label": label, "nested": driverbson.M{"visible": true}, "items": driverbson.A{driverbson.M{"label": label}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	type row map[string]any
	match := func(value string) driverbson.A {
		return driverbson.A{driverbson.M{"$match": driverbson.M{"label": value}}}
	}
	inherited, err := AggregateRows[row](ctx, c, match("Alpha"))
	if err != nil || len(inherited) != 2 {
		t.Fatalf("collection collation matched %d rows: %v", len(inherited), err)
	}
	rows, err := AggregateRows[row](ctx, c, match("Alpha"), SimpleCollation())
	if err != nil || len(rows) != 1 || rows[0]["label"] != "Alpha" {
		t.Fatalf("simple collation: %v, %v", rows, err)
	}
	nested, ok := rows[0]["nested"].(driverbson.M)
	if !ok || nested["visible"] != true {
		t.Fatalf("nested document got %#v", rows[0]["nested"])
	}
	items, ok := rows[0]["items"].(driverbson.A)
	if !ok || len(items) != 1 {
		t.Fatalf("array got %#v", rows[0]["items"])
	}
	item, ok := items[0].(driverbson.M)
	if !ok || item["label"] != "Alpha" {
		t.Fatalf("array document got %#v", items[0])
	}
	empty, err := AggregateRows[row](ctx, c, match("absent"))
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty aggregate: %#v, %v", empty, err)
	}
	encoded, err := json.Marshal(empty)
	if err != nil || string(encoded) != "[]" {
		t.Fatalf("empty aggregate encoded as %s: %v", encoded, err)
	}
}
