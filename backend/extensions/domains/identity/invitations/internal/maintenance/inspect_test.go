package maintenance

import (
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/testdata/memds"
)

func TestInspectionOwnsItsIndexPlan(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("inv")
	router := memds.NewRouter(st)
	missing, err := Inspection(router.For(store.OwnerID)).Inspect(ctx)
	if err != nil || len(missing) != 2 {
		t.Fatalf("expected 2 missing index findings, got %+v err=%v", missing, err)
	}
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	okFindings, err := Inspection(router.For(store.OwnerID)).Inspect(ctx)
	if err != nil || len(okFindings) != 0 {
		t.Fatalf("expected 0 findings after Prepare, got %+v err=%v", okFindings, err)
	}
}
