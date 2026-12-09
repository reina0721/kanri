package registry

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func TestReadinessPingsIndependentStoresTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 3)
		release := make(chan struct{})
		fail := errors.New("offline")
		r := &Registry{opened: make(map[string]storage.OpenedStore)}
		for _, id := range []string{"config", "data", "audit"} {
			r.opened[id] = storage.OpenedStore{ID: id, Kind: storage.KindDatastore, Ping: func(context.Context) error {
				started <- id
				<-release
				if id == "data" {
					return fail
				}
				return nil
			}}
		}
		done := make(chan error, 1)
		go func() { done <- r.CheckReadiness(t.Context()) }()
		synctest.Wait()
		count := len(started)
		close(release)
		if err := <-done; count != 3 || !errors.Is(err, fail) {
			t.Fatalf("concurrent pings: %d, readiness error: %v", count, err)
		}
	})
}

type recordingSchemaStore struct {
	datastore.Store
	batches [][]string
	err     error
}

func (s *recordingSchemaStore) EnsureSchemas(_ context.Context, specs []datastore.SchemaSpec) error {
	names := make([]string, len(specs))
	for i, spec := range specs {
		names[i] = spec.Collection
	}
	s.batches = append(s.batches, names)
	return s.err
}

func TestPrepareBindingsBatchesPhysicalStoresBeforeSeeding(t *testing.T) {
	a, b := new(recordingSchemaStore), new(recordingSchemaStore)
	var calls []string
	callback := func(id string) func(context.Context, datastore.Store) error {
		return func(context.Context, datastore.Store) error {
			calls = append(calls, id)
			return nil
		}
	}
	descriptor := func(id string) storage.DomainDescriptor {
		return storage.DomainDescriptor{OwnerID: id}.WithSchemas([]datastore.SchemaSpec{{Collection: id}}, callback(id))
	}
	bindings := []boundDescriptor{
		{descriptor("accounts"), "a", a},
		{storage.DomainDescriptor{OwnerID: "legacy", Prepare: callback("legacy")}, "a", a},
		{descriptor("audit"), "b", b},
		{descriptor("permissions"), "a", a},
	}
	b.err = errors.New("index unavailable")
	if err := prepareBindings(t.Context(), bindings); !errors.Is(err, b.err) || len(calls) != 0 {
		t.Fatalf("failed schema batch ran a seed or lost cause: %v, %v", calls, err)
	}
	b.err, a.batches, b.batches = nil, nil, nil
	if err := prepareBindings(t.Context(), bindings); err != nil {
		t.Fatal(err)
	}
	if len(a.batches) != 1 || !slices.Equal(a.batches[0], []string{"accounts", "permissions"}) ||
		len(b.batches) != 1 || !slices.Equal(b.batches[0], []string{"audit"}) {
		t.Fatalf("unexpected batches: %v %v", a.batches, b.batches)
	}
	if !slices.Equal(calls, []string{"accounts", "legacy", "audit", "permissions"}) {
		t.Fatalf("unexpected seed order: %v", calls)
	}
}
