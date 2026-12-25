package locks

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/store"
)

type descSink struct{ items []storage.DomainDescriptor }

func (s *descSink) AddDescriptor(d storage.DomainDescriptor) error {
	s.items = append(s.items, d)
	return nil
}

type schemaSink struct{ items []runtimecfg.SchemaSpec }

func (s *schemaSink) AddSchema(spec runtimecfg.SchemaSpec) error {
	s.items = append(s.items, spec)
	return nil
}

type inspectSink struct{ items []maintenance.Inspection }

func (s *inspectSink) AddInspection(i maintenance.Inspection) error {
	s.items = append(s.items, i)
	return nil
}

type cleanupSink struct{ hooks []content.CleanupHook }

func (s *cleanupSink) AddCleanupHook(h content.CleanupHook) error {
	s.hooks = append(s.hooks, h)
	return nil
}

func TestExtensionWiringAndCoordinatorContract(t *testing.T) {
	db := memstore.New("locks-ext")
	for _, spec := range store.Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	router := memstore.NewRouter(db, nil)

	var ds descSink
	if err := RegisterSetup(SetupInputs{Descriptors: &ds}); err != nil {
		t.Fatal(err)
	}
	if len(ds.items) != 1 || ds.items[0].OwnerID != store.OwnerID {
		t.Fatalf("unexpected descriptors: %+v", ds.items)
	}

	var ss schemaSink
	if err := RegisterSchema(SchemaInputs{Schemas: &ss}); err != nil {
		t.Fatal(err)
	}
	if len(ss.items) != 1 || ss.items[0].Namespace != "library.collab" {
		t.Fatalf("unexpected schemas: %+v", ss.items)
	}

	chk, err := BindChecker(CheckerInputs{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	st, err := BindStore(StoreInputs{Router: router, Checker: chk})
	if err != nil {
		t.Fatal(err)
	}
	coord, err := BindCoordinator(CoordinatorInputs{Store: st})
	if err != nil {
		t.Fatal(err)
	}

	lease, err := coord.AcquireNodeLock(t.Context(), "sp1", "n1", api.LockKindExclusive, "checkout", 30, "alice", true)
	if err != nil {
		t.Fatal(err)
	}
	if lease.SpaceID != "sp1" || lease.NodeID != "n1" || lease.HolderID != "alice" || lease.Kind != api.LockKindExclusive {
		t.Fatalf("unexpected lease: %+v", lease)
	}
	renewed, err := coord.RenewNodeLock(t.Context(), "sp1", "n1", 45, "alice", true)
	if err != nil || renewed.ExpiresAt < lease.ExpiresAt {
		t.Fatalf("RenewNodeLock = %+v, %v", renewed, err)
	}
	if err := coord.ReleaseNodeLock(t.Context(), "sp1", "n1", false, "alice", true); err != nil {
		t.Fatal(err)
	}

	var is inspectSink
	if err := RegisterIndexInspections(IndexInspectionInputs{Router: router, Out: &is}); err != nil {
		t.Fatal(err)
	}
	if len(is.items) != 1 || is.items[0].ID != "locks" {
		t.Fatalf("unexpected inspections: %+v", is.items)
	}

	var cs cleanupSink
	if err := RegisterCleanup(CleanupInputs{Router: router, Checker: chk, Cleanup: &cs}); err != nil {
		t.Fatal(err)
	}
	if len(cs.hooks) != 1 || cs.hooks[0].ID != "locks" {
		t.Fatalf("unexpected cleanup hooks: %+v", cs.hooks)
	}
}
