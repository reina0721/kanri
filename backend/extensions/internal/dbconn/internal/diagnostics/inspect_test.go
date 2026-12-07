package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type observedRead struct{}

func finding(result []maintenance.Finding, id, class, field, typ string) (int64, bool) {
	for _, f := range result {
		if f.ID == id && f.Class == class && f.Dimension == field && f.Representation == typ {
			return f.Count, true
		}
	}
	return 0, false
}

func TestInspectIndexDefinitionsAndHistoricCountsWithoutWriting(t *testing.T) {
	var commands []string
	monitor := &event.CommandMonitor{Started: func(ctx context.Context, e *event.CommandStartedEvent) {
		if ctx.Value(observedRead{}) != true {
			return
		}
		commands = append(commands, e.CommandName)
		switch e.CommandName {
		case "listIndexes", "aggregate", "getMore", "killCursors":
		default:
			t.Errorf("inspection issued %s", e.CommandName)
		}
	}}
	ctx, db := mongotest.MongoDatabaseWithMonitor(t, 0, monitor)
	const secret = "SAMPLE_PRIVATE_VALUE"
	index := func(coll string, keys bson.D, opts *options.IndexOptionsBuilder) {
		t.Helper()
		if _, err := db.Collection(coll).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: keys, Options: opts}); err != nil {
			t.Fatal(err)
		}
	}
	put := func(coll string, rows ...bson.M) {
		t.Helper()
		if _, err := db.Collection(coll).InsertMany(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	add := func(field string, i int) bson.E { return bson.E{Key: field, Value: i} }
	index("unique", bson.D{add("viewer", -1), add("day", 1)}, options.Index().SetName(secret).SetUnique(true))
	put("unique", bson.M{"viewer": secret})
	index("hidden", bson.D{add("value", 1)}, options.Index().SetHidden(true).SetUnique(true))
	index("sparse", bson.D{add("value", 1)}, options.Index().SetSparse(true).SetUnique(true))
	index("partial", bson.D{add("value", 1)}, options.Index().SetPartialFilterExpression(bson.M{"active": true}).SetUnique(true))
	put("partial", bson.M{"value": secret}, bson.M{"value": secret}, bson.M{}, bson.M{"value": nil}, bson.M{"value": bson.A{"nested"}})
	index("locale", bson.D{add("value", 1)}, options.Index().SetCollation(&options.Collation{Locale: "en", Strength: 2}).SetUnique(true))
	index("ordering", bson.D{add("owner", -1), add("changed", 1), add("sequence", -1)}, options.Index())
	index("short", bson.D{add("owner", 1)}, options.Index())
	index("reordered", bson.D{add("second", -1), add("first", 1)}, options.Index().SetUnique(true))
	index("typed", bson.D{{Key: "value", Value: "hashed"}}, options.Index())
	numKeys := Equal("viewer", "day")
	sortSpec := []Key{{Name: "owner"}, {Name: "changed", Sort: -1}, {Name: "sequence", Sort: 1}}
	all := []Index{
		{ID: "test.unique", Collection: "unique", Keys: numKeys, Unique: true, Legacy: true, Fields: []string{"watchDateTime"}},
		{ID: "test.reverse", Collection: "ordering", Keys: sortSpec},
		{ID: "test.wrong", Collection: "ordering", Keys: []Key{{Name: "owner"}, {Name: "changed", Sort: 1}, {Name: "sequence", Sort: 1}}},
		{ID: "test.prefix", Collection: "ordering", Keys: Equal("owner")},
		{ID: "test.short", Collection: "short", Keys: sortSpec},
		{ID: "test.absent", Collection: "absent", Keys: numKeys, Unique: true, Legacy: true},
		{ID: "test.reordered", Collection: "reordered", Keys: Equal("first", "second"), Unique: true},
	}
	for _, c := range []string{"hidden", "sparse", "partial", "locale", "typed"} {
		all = append(all, Index{ID: "test." + c, Collection: c, Keys: Equal("value"), Unique: true})
	}
	active := context.WithValue(ctx, observedRead{}, true)
	got, err := Inspect(active, db, all)
	if err != nil {
		t.Fatal(err)
	}
	var list, aggregates int
	for _, cmd := range commands {
		if cmd == "listIndexes" {
			list++
		}
		if cmd == "aggregate" {
			aggregates++
		}
	}
	if list != 10 || aggregates == 0 {
		t.Fatalf("unexpected read counts: list=%d aggregate=%d", list, aggregates)
	}
	next, err := Inspect(ctx, db, all)
	if err != nil || !reflect.DeepEqual(next, got) {
		t.Fatal("results changed across read-only runs", err)
	}
	check := func(id, class string, n int64) {
		t.Helper()
		if actual, ok := finding(got, "test."+id, class, "", ""); !ok || actual != n {
			t.Errorf("%s %s: got %d present=%v want %d", id, class, actual, ok, n)
		}
	}
	check("unique", "constraint.full-unique", 1)
	check("unique", "index.custom-name", 1)
	check("unique", "index.mixed-directions", 1)
	check("unique", "legacy.present", 1)
	check("hidden", "constraint.full-unique", 1)
	check("hidden", "query.no-full-candidate", 1)
	check("hidden", "index.hidden", 1)
	check("partial", "constraint.no-full-unique", 1)
	check("partial", "index.partial", 1)
	check("partial", "data.scalar-duplicate-groups", 2)
	check("partial", "data.scalar-excess-documents", 2)
	check("partial", "data.non-scalar-documents", 1)
	check("partial", "data.array-duplicate-groups", 0)
	check("sparse", "index.sparse", 1)
	check("locale", "index.non-simple-collation", 1)
	check("short", "index.short-prefix", 1)
	check("short", "index.missing-definition", 1)
	check("reverse", "query.reverse-scan", 1)
	check("wrong", "query.sort-mismatch", 1)
	check("prefix", "index.wider", 1)
	check("prefix", "query.candidate", 1)
	check("typed", "index.special-key", 1)
	check("reordered", "index.reordered", 1)
	check("reordered", "constraint.full-unique", 1)
	check("absent", "collection.missing", 1)
	check("absent", "legacy.absent", 1)
	for typ, want := range map[string]int64{"string": 2, "null": 1, "missing": 1, "array": 1} {
		if n, ok := finding(got, "test.partial", "data.bson-type", "value", typ); !ok || n != want {
			t.Errorf("%s: %d", typ, n)
		}
	}
	if n, ok := finding(got, "test.unique", "data.bson-type", "watchDateTime", "missing"); !ok || n != 1 {
		t.Fatal("additional historical field not inspected")
	}
	raw, err := json.Marshal(got)
	if err != nil || bytes.Contains(raw, []byte(secret)) || bytes.Contains(raw, []byte("nested")) {
		t.Fatal("stored values or custom names leaked into output")
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if out, err := Inspect(stop, db, all); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatal("cancellation yielded a report")
	}
	if out, err := Inspect(ctx, db, append(all, all[0])); err == nil || out != nil {
		t.Fatal("duplicate declaration accepted")
	}
	if e := safeError(ctx, mongo.CommandError{Message: secret}, errData); strings.Contains(e.Error(), secret) {
		t.Fatal("diagnostic exposed raw server error")
	}
}

var AccessDenied = errDenied
var FindingCount = finding
