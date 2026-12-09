package datastore_test

import (
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
)

func TestEnsureSeedsPreservesLogicalRecordsAndRejectsOtherConflicts(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	spec := datastore.SchemaSpec{Collection: "presets", Indexes: []datastore.IndexSpec{
		{Name: "name", Keys: []datastore.IndexKey{{Field: "name"}}, Unique: true},
	}}
	if err := st.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	col := st.Collection(spec.Collection)
	if err := col.Insert(ctx, map[string]any{"_id": "legacy", "name": "existing", "label": "edited"}); err != nil {
		t.Fatal(err)
	}
	seed := func(id, name string) datastore.SeedRecord {
		return datastore.SeedRecord{Filter: datastore.Eq("name", name), Document: map[string]any{"_id": id, "name": name, "label": "default"}}
	}
	records := []datastore.SeedRecord{seed("new", "existing"), seed("second", "missing")}
	for range 2 {
		if err := datastore.EnsureSeeds(ctx, st, spec.Collection, records); err != nil {
			t.Fatal(err)
		}
	}
	var existing map[string]any
	if found, err := col.FindOne(ctx, records[0].Filter, &existing); err != nil || !found || existing["label"] != "edited" || existing["_id"] != "legacy" {
		t.Fatal("logical seed replaced an existing record", existing, err)
	}
	if err := datastore.EnsureSeeds(ctx, st, spec.Collection, []datastore.SeedRecord{seed("legacy", "different")}); !errors.Is(err, datastore.ErrDuplicateKey) {
		t.Fatal("seed with conflicting physical ID", err)
	}
}
