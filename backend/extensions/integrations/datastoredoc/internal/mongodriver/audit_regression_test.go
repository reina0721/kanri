package mongodriver

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func TestMongoEnsureSchemaChecksContextBeforeCollection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer stop()
	spec := datastore.SchemaSpec{
		Collection: "col",
		Indexes:    []datastore.IndexSpec{{Name: "idx", Keys: []datastore.IndexKey{{Field: "k"}}}},
	}
	for _, done := range []context.Context{ctx, expired} {
		if err := (&Store{}).EnsureSchema(done, spec); !errors.Is(err, done.Err()) {
			t.Fatalf("EnsureSchema returned %v, want %v", err, done.Err())
		}
	}
}

func TestMongoEnsureSchemasCanceledContextNoDeadlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	s := &Store{}
	specs := make([]datastore.SchemaSpec, 12)
	for i := range specs {
		specs[i] = datastore.SchemaSpec{
			Collection: "col",
			Indexes:    []datastore.IndexSpec{{Name: "idx", Keys: []datastore.IndexKey{{Field: "k"}}}},
		}
	}

	done := make(chan error, 1)
	go func() {
		done <- s.EnsureSchemas(ctx, specs)
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("EnsureSchemas deadlocked on canceled context")
	}
}
