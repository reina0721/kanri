package maintenance

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type stubStore struct{ missing bool }

func (s stubStore) ID() string                                               { return "stub" }
func (s stubStore) Driver() string                                           { return "stub" }
func (s stubStore) Collection(string) datastore.Collection                   { return nil }
func (s stubStore) WithinTx(context.Context, func(context.Context) error) error { return nil }
func (s stubStore) InTx(context.Context) bool                                { return false }
func (s stubStore) EnsureSchema(context.Context, datastore.SchemaSpec) error { return nil }
func (s stubStore) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	if s.missing {
		names := make([]string, 0, len(spec.Indexes))
		for _, idx := range spec.Indexes {
			names = append(names, idx.Name)
		}
		return datastore.SchemaReport{Collection: spec.Collection, OK: false, Missing: names}, nil
	}
	return datastore.SchemaReport{Collection: spec.Collection, OK: true}, nil
}
func (s stubStore) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
	return nil, nil
}
func (s stubStore) Ping(context.Context) error           { return nil }
func (s stubStore) Capabilities() datastore.Capabilities { return datastore.Capabilities{Driver: "stub"} }
func (s stubStore) Close(context.Context) error          { return nil }

type staticHandle struct{ st datastore.Store }

func (h staticHandle) OwnerID() string                 { return store.OwnerID }
func (h staticHandle) StoreID() string                 { return h.st.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

func TestInspectionOwnsItsIndexPlan(t *testing.T) {
	ctx := context.Background()
	wantIndexes := 0
	for _, spec := range store.Schemas() {
		wantIndexes += len(spec.Indexes)
	}
	missing, err := Inspection(staticHandle{st: stubStore{missing: true}}).Inspect(ctx)
	if err != nil || len(missing) != wantIndexes {
		t.Fatalf("expected %d missing index findings, got %v err=%v", wantIndexes, missing, err)
	}
	okFindings, err := Inspection(staticHandle{st: stubStore{missing: false}}).Inspect(ctx)
	if err != nil || len(okFindings) != 0 {
		t.Fatalf("expected 0 findings when healthy, got %v err=%v", okFindings, err)
	}
}
