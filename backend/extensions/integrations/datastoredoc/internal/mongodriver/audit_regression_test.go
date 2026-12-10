package mongodriver

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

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
