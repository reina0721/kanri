package sqlitedriver

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/conformance"
)

func TestSQLiteConformanceSuite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(context.Background(), "sqlite-test", dbPath, 5000)
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close(context.Background()) })

	conformance.RunSuite(t, st)
}

func TestSQLiteManagedTTLSweeper(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ttl.db")
	st, err := Open(ctx, "sqlite-ttl", dbPath, 5000)
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close(ctx) })

	if err := st.EnsureSchema(ctx, datastore.SchemaSpec{
		Collection: "ephemeral_sessions",
		Indexes: []datastore.IndexSpec{
			{Name: "ttl_exp", Keys: []datastore.IndexKey{{Field: "expiresAt"}}, TTL: true, ExpireAfter: 0},
		},
	}); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	type sess struct {
		ID        string    `json:"_id"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	now := time.Now().UTC()
	col := st.Collection("ephemeral_sessions")
	_ = col.Insert(ctx, sess{ID: "expired", ExpiresAt: now.Add(-time.Minute)})
	_ = col.Insert(ctx, sess{ID: "alive", ExpiresAt: now.Add(time.Hour)})

	st.SweepTTLOnce(ctx, now)

	cnt, err := col.Count(ctx, datastore.All())
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if cnt != 1 {
		t.Fatalf("expected 1 surviving session after TTL sweep, got %d", cnt)
	}
}

func TestSQLiteOpNotAndBatchCapabilities(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "batch.db")
	st, err := Open(ctx, "sqlite-batch", dbPath, 5000)
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close(ctx) })

	// 1. EnsureTablesOnly creates table without adding secondary indexes or TTL rules.
	if err := st.EnsureTablesOnly(ctx, []string{"items", "items"}); err != nil {
		t.Fatalf("EnsureTablesOnly: %v", err)
	}
	if len(st.ttlRules) != 0 {
		t.Fatalf("EnsureTablesOnly must not modify TTL rules, got %d", len(st.ttlRules))
	}

	// Add a secondary index and verify InspectSchema reports OK.
	spec := datastore.SchemaSpec{
		Collection: "items",
		Indexes: []datastore.IndexSpec{
			{Name: "idx_items_kind", Keys: []datastore.IndexKey{{Field: "kind"}}},
		},
	}
	if err := st.EnsureSchema(ctx, spec); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	// 2. UpsertBatch inserts and replaces documents atomically by _id.
	if err := st.UpsertBatch(ctx, "items", []any{
		map[string]any{"_id": "a", "kind": "alpha", "v": 1},
		map[string]any{"_id": "b", "v": 2}, // missing "kind" field
	}); err != nil {
		t.Fatalf("UpsertBatch insert: %v", err)
	}
	if err := st.UpsertBatch(ctx, "items", []any{
		map[string]any{"_id": "a", "kind": "beta", "v": 10},
	}); err != nil {
		t.Fatalf("UpsertBatch replace: %v", err)
	}
	var docA map[string]any
	ok, err := st.Collection("items").FindOne(ctx, datastore.Eq("_id", "a"), &docA)
	if err != nil || !ok || docA["kind"] != "beta" {
		t.Fatalf("expected replaced doc a with kind=beta, got ok=%v doc=%v err=%v", ok, docA, err)
	}

	// 3. OpNot matches documents where the field is missing (SQL NULL coalesced to 0).
	cnt, err := st.Collection("items").Count(ctx, datastore.Not(datastore.Eq("kind", "beta")))
	if err != nil {
		t.Fatalf("Count OpNot: %v", err)
	}
	if cnt != 1 {
		t.Fatalf("expected OpNot to match missing-field doc b (count=1), got %d", cnt)
	}

	// 4. TruncateCollections clears rows and drops secondary indexes while skipping missing tables.
	if err := st.TruncateCollections(ctx, []string{"items", "nonexistent_col"}, true); err != nil {
		t.Fatalf("TruncateCollections: %v", err)
	}
	remaining, err := st.Collection("items").Count(ctx, datastore.All())
	if err != nil || remaining != 0 {
		t.Fatalf("expected 0 rows after TruncateCollections, got %d err=%v", remaining, err)
	}
	rep, err := st.InspectSchema(ctx, spec)
	if err != nil {
		t.Fatalf("InspectSchema: %v", err)
	}
	if rep.OK || len(rep.Missing) != 1 || rep.Missing[0] != "idx_items_kind" {
		t.Fatalf("expected secondary index dropped after TruncateCollections, got %+v", rep)
	}
}
