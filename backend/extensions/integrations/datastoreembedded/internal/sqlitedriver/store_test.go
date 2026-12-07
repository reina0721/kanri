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
