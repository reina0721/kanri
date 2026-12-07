// Package conformance provides a reusable cross-engine test matrix that every
// datastore.Store driver (SQLite, PostgreSQL, MongoDB) must pass identically.
package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type sampleRecord struct {
	ID        string    `json:"_id,omitempty"`
	SpaceID   string    `json:"spaceId"`
	ParentID  string    `json:"parentId"`
	Name      string    `json:"name"`
	NormName  string    `json:"normalizedName"`
	Active    bool      `json:"active"`
	Count     int64     `json:"count"`
	Tags      []string  `json:"tags,omitempty"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
	Note      string    `json:"note,omitempty"`
}

type seqRecord struct {
	ID    string `json:"_id"`
	Value int64  `json:"value"`
}

// RunSuite executes the full behavioral conformance matrix against store.
// Callers should supply a fresh isolated store/database per test run.
func RunSuite(t *testing.T, store datastore.Store) {
	t.Helper()
	ctx := context.Background()

	t.Run("PingAndCapabilities", func(t *testing.T) {
		if err := store.Ping(ctx); err != nil {
			t.Fatalf("Ping failed: %v", err)
		}
		caps := store.Capabilities()
		if caps.Driver == "" {
			t.Fatalf("expected non-empty Capabilities.Driver")
		}
		if !caps.NativeTransactions {
			t.Fatalf("expected NativeTransactions=true for driver %s", caps.Driver)
		}
	})

	t.Run("SchemaPartialUniqueAndInspect", func(t *testing.T) {
		spec := datastore.SchemaSpec{
			Collection: "conf_nodes",
			Indexes: []datastore.IndexSpec{
				{
					Name:   "uniq_id_field",
					Keys:   []datastore.IndexKey{{Field: "spaceId"}, {Field: "name"}},
					Unique: false,
				},
				{
					Name:   "partial_active_sibling",
					Keys:   []datastore.IndexKey{{Field: "spaceId"}, {Field: "parentId"}, {Field: "normalizedName"}},
					Unique: true,
					PartialFilter: datastore.And(
						datastore.Eq("active", true),
					),
				},
				{
					Name:     "tags_multikey",
					Keys:     []datastore.IndexKey{{Field: "tags"}},
					Multikey: true,
				},
			},
		}
		if err := store.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("EnsureSchema failed: %v", err)
		}
		// Idempotent re-run must succeed.
		if err := store.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("second EnsureSchema failed: %v", err)
		}
		rep, err := store.InspectSchema(ctx, spec)
		if err != nil {
			t.Fatalf("InspectSchema failed: %v", err)
		}
		if !rep.OK {
			t.Fatalf("InspectSchema not OK: missing=%v drifted=%v", rep.Missing, rep.Drifted)
		}

		col := store.Collection("conf_nodes")
		// Insert two inactive siblings with identical keys -> must succeed.
		if err := col.Insert(ctx, sampleRecord{ID: "n1", SpaceID: "s1", ParentID: "p1", Name: "Doc", NormName: "doc", Active: false}); err != nil {
			t.Fatalf("insert inactive #1: %v", err)
		}
		if err := col.Insert(ctx, sampleRecord{ID: "n2", SpaceID: "s1", ParentID: "p1", Name: "Doc", NormName: "doc", Active: false}); err != nil {
			t.Fatalf("insert inactive #2: %v", err)
		}
		// Insert active sibling #1 -> must succeed.
		if err := col.Insert(ctx, sampleRecord{ID: "n3", SpaceID: "s1", ParentID: "p1", Name: "Doc", NormName: "doc", Active: true}); err != nil {
			t.Fatalf("insert active #1: %v", err)
		}
		// Insert active sibling #2 with same key -> must fail with ErrDuplicateKey.
		err = col.Insert(ctx, sampleRecord{ID: "n4", SpaceID: "s1", ParentID: "p1", Name: "Doc", NormName: "doc", Active: true})
		if !errors.Is(err, datastore.ErrDuplicateKey) {
			t.Fatalf("expected ErrDuplicateKey on partial unique conflict, got %v", err)
		}
	})

	t.Run("CRUDPredicatesSortingAndArrays", func(t *testing.T) {
		col := store.Collection("conf_items")
		t1 := time.Date(2026, 1, 10, 12, 0, 0, 123000000, time.UTC)
		t2 := time.Date(2026, 2, 10, 12, 0, 0, 456000000, time.UTC)
		t3 := time.Date(2026, 3, 10, 12, 0, 0, 789000000, time.UTC)
		rows := []sampleRecord{
			{ID: "a", SpaceID: "sp1", Name: "Alpha_Guide%", NormName: "alpha", Active: true, Count: 10, Tags: []string{"go", "arch"}, ExpiresAt: t1, Note: "first"},
			{ID: "b", SpaceID: "sp1", Name: "Beta Handbook", NormName: "beta", Active: true, Count: 25, Tags: []string{"rust", "arch"}, ExpiresAt: t2},
			{ID: "c", SpaceID: "sp2", Name: "Gamma Spec", NormName: "gamma", Active: false, Count: 50, Tags: []string{"sql"}, ExpiresAt: t3, Note: "third"},
		}
		for _, r := range rows {
			if err := col.Insert(ctx, r); err != nil {
				t.Fatalf("insert %s: %v", r.ID, err)
			}
		}

		// ContainsFold with SQL wildcard chars (% and _) must be escaped.
		matched, err := datastore.FindAll[sampleRecord](ctx, col, datastore.ContainsFold("name", "_guide%"))
		if err != nil {
			t.Fatalf("ContainsFold: %v", err)
		}
		if len(matched) != 1 || matched[0].ID != "a" {
			t.Fatalf("ContainsFold expected [a], got %+v", matched)
		}

		// ArrayContains + sorting + skip/limit.
		archItems, err := datastore.FindAll[sampleRecord](ctx, col,
			datastore.ArrayContains("tags", "arch"),
			datastore.WithSort(datastore.Desc("count")),
			datastore.WithLimit(1),
		)
		if err != nil {
			t.Fatalf("ArrayContains: %v", err)
		}
		if len(archItems) != 1 || archItems[0].ID != "b" {
			t.Fatalf("ArrayContains expected [b], got %+v", archItems)
		}

		// Time range comparison.
		afterT1, err := col.Count(ctx, datastore.Gt("expiresAt", t1))
		if err != nil {
			t.Fatalf("Count Gt time: %v", err)
		}
		if afterT1 != 2 {
			t.Fatalf("expected 2 records after t1, got %d", afterT1)
		}

		// Exists + UpdateOne (Set, Inc, Unset).
		n, err := col.UpdateOne(ctx, datastore.Eq("_id", "a"),
			datastore.NewUpdate().Set("name", "Alpha Renamed").Inc("count", int64(5)).Unset("note"),
		)
		if err != nil || n != 1 {
			t.Fatalf("UpdateOne: matched=%d err=%v", n, err)
		}
		var got sampleRecord
		found, err := col.FindOne(ctx, datastore.Eq("_id", "a"), &got)
		if err != nil || !found {
			t.Fatalf("FindOne a: found=%v err=%v", found, err)
		}
		if got.Name != "Alpha Renamed" || got.Count != 15 || got.Note != "" {
			t.Fatalf("unexpected updated doc: %+v", got)
		}

		// Replace with Upsert.
		n, err = col.Replace(ctx, datastore.Eq("_id", "d"), sampleRecord{ID: "d", SpaceID: "sp2", Name: "Delta", Count: 1}, datastore.WithUpsert(true))
		if err != nil || n != 1 {
			t.Fatalf("Replace upsert: matched=%d err=%v", n, err)
		}

		// DeleteOne + CollectionStats.
		del, err := col.DeleteOne(ctx, datastore.Eq("_id", "d"))
		if err != nil || del != 1 {
			t.Fatalf("DeleteOne: deleted=%d err=%v", del, err)
		}
		stats, err := store.CollectionStats(ctx, []string{"conf_items", "conf_nonexistent"})
		if err != nil {
			t.Fatalf("CollectionStats: %v", err)
		}
		if len(stats) != 2 || stats[0].EstimatedCount != 3 {
			t.Fatalf("unexpected CollectionStats: %+v", stats)
		}
	})

	t.Run("FindOneAndUpdateSequenceAndUpsert", func(t *testing.T) {
		col := store.Collection("conf_sequences")
		for expected := int64(1); expected <= 3; expected++ {
			var seq seqRecord
			found, err := col.FindOneAndUpdate(ctx,
				datastore.Eq("_id", "user"),
				datastore.NewUpdate().Inc("value", int64(1)).SetOnInsert("_id", "user"),
				&seq,
				datastore.WithFAUUpsert(true),
				datastore.WithReturnAfter(true),
			)
			if err != nil || !found {
				t.Fatalf("step %d: found=%v err=%v", expected, found, err)
			}
			if seq.Value != expected {
				t.Fatalf("step %d: expected value %d, got %d", expected, expected, seq.Value)
			}
		}
	})

	t.Run("TransactionsCommitRollbackAndLock", func(t *testing.T) {
		col := store.Collection("conf_tx")
		if err := col.Insert(ctx, sampleRecord{ID: "base", SpaceID: "s", Count: 100}); err != nil {
			t.Fatalf("insert base: %v", err)
		}

		// Rollback on returned error.
		sentinel := errors.New("abort tx")
		err := store.WithinTx(ctx, func(txCtx context.Context) error {
			if !store.InTx(txCtx) {
				t.Fatalf("expected InTx=true inside WithinTx")
			}
			if err := col.LockForUpdate(txCtx, datastore.Eq("_id", "base")); err != nil {
				return err
			}
			if _, err := col.UpdateOne(txCtx, datastore.Eq("_id", "base"), datastore.NewUpdate().Inc("count", int64(50))); err != nil {
				return err
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected sentinel error, got %v", err)
		}
		var afterRollback sampleRecord
		_, err = col.FindOne(ctx, datastore.Eq("_id", "base"), &afterRollback)
		if err != nil || afterRollback.Count != 100 {
			t.Fatalf("expected count=100 after rollback, got %+v err=%v", afterRollback, err)
		}

		// Commit on nil error.
		err = store.WithinTx(ctx, func(txCtx context.Context) error {
			if err := col.LockForUpdate(txCtx, datastore.Eq("_id", "base")); err != nil {
				return err
			}
			_, err := col.UpdateOne(txCtx, datastore.Eq("_id", "base"), datastore.NewUpdate().Inc("count", int64(25)))
			return err
		})
		if err != nil {
			t.Fatalf("commit tx: %v", err)
		}
		var afterCommit sampleRecord
		_, err = col.FindOne(ctx, datastore.Eq("_id", "base"), &afterCommit)
		if err != nil || afterCommit.Count != 125 {
			t.Fatalf("expected count=125 after commit, got %+v err=%v", afterCommit, err)
		}
	})
}
