package pgdriver

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func TestGuardedInsertSharesGuardLockAndTransaction(t *testing.T) {
	s, _ := isolatedPostgres(t)
	ctx := t.Context()
	if err := s.EnsureSchemas(ctx, []datastore.SchemaSpec{{Collection: "guards"}, {Collection: "children"}}); err != nil {
		t.Fatal(err)
	}
	guards := s.Collection("guards")
	if err := guards.Insert(ctx, map[string]any{"_id": "g1", "version": "a"}); err != nil {
		t.Fatal(err)
	}
	insert := func(ctx context.Context, version string) (bool, error) {
		guard := datastore.And(datastore.Eq("_id", "g1"), datastore.Eq("version", version))
		return s.InsertIfPresent(ctx, "children", map[string]any{"parent": "g1"}, "guards", guard)
	}
	rollback := errors.New("rollback")
	err := s.WithinTx(ctx, func(tx context.Context) error {
		if inserted, err := insert(tx, "a"); err != nil || !inserted {
			t.Fatalf("valid guard: %v %v", inserted, err)
		}
		_, err := s.pool.Exec(ctx, "SELECT id FROM "+s.qualifiedTable("col_guards")+" FOR UPDATE NOWAIT")
		var lockErr *pgconn.PgError
		if !errors.As(err, &lockErr) || lockErr.Code != "55P03" {
			t.Fatalf("guard row was not locked: %v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	// An uncommitted rotation owns the guard lock. A competing insert must
	// observe the new guard value when the transaction releases it.
	type result struct {
		inserted bool
		err      error
	}
	done := make(chan result, 1)
	err = s.WithinTx(ctx, func(tx context.Context) error {
		_, err := guards.UpdateOne(tx, datastore.Eq("_id", "g1"), datastore.NewUpdate().Set("version", "b"))
		if err == nil {
			go func() {
				inserted, err := insert(ctx, "a")
				done <- result{inserted, err}
			}()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err != nil || got.inserted {
		t.Fatalf("stale guard created a child: %+v", got)
	}
	if inserted, err := insert(ctx, "b"); err != nil || !inserted {
		t.Fatalf("updated guard: %v %v", inserted, err)
	}
	if count, err := s.Collection("children").Count(ctx, datastore.All()); err != nil || count != 1 {
		t.Fatalf("children: %d %v", count, err)
	}
}
