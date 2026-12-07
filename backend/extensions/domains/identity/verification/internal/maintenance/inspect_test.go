package maintenance

import (
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

func TestInspectionOwnsItsIndexPlan(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("verif")
	router := memds.NewRouter(st)
	wantIndexes := 0
	for _, spec := range store.Schemas() {
		wantIndexes += len(spec.Indexes)
	}
	missing, err := Inspection(router.For(store.OwnerID)).Inspect(ctx)
	if err != nil || len(missing) != wantIndexes {
		t.Fatalf("expected %d missing findings, got %+v err=%v", wantIndexes, missing, err)
	}
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	okFindings, err := Inspection(router.For(store.OwnerID)).Inspect(ctx)
	if err != nil || len(okFindings) != 0 {
		t.Fatalf("expected 0 findings after Prepare, got %+v err=%v", okFindings, err)
	}
}
