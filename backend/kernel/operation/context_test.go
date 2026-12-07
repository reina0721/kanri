package operation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestOperationMetadataIsLocalToItsContext(t *testing.T) {
	root, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	declared := operation.Info{Owner: "index", Name: "prepare"}
	ctx := operation.With(root, declared)
	declared.Owner = "changed"
	got, ok := operation.From(ctx)
	if !ok || got.Owner != "index" {
		t.Fatalf("modified declaration leaked into execution: %+v", got)
	}
	child := operation.With(ctx, operation.Info{Owner: "jobs", Name: "resume"})
	if got, _ := operation.From(ctx); got.Owner != "index" {
		t.Fatal("child context changed its parent")
	}
	if _, ok := operation.From(root); ok {
		t.Fatal("execution metadata escaped to root")
	}
	why := errors.New("shutdown")
	cancel(why)
	if context.Cause(child) != why {
		t.Fatal("lost upstream cancellation")
	}
}
