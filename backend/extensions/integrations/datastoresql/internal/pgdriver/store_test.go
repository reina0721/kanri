package pgdriver

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/conformance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func TestPGFilterAndPartialTranslation(t *testing.T) {
	f := datastore.And(
		datastore.Eq("spaceId", "sp1"),
		datastore.ContainsFold("name", "50%_test"),
		datastore.ArrayContains("tags", "arch"),
		datastore.Gt("count", int64(10)),
	)
	where, args, err := buildPGFilter(f)
	if err != nil {
		t.Fatalf("buildPGFilter: %v", err)
	}
	if !strings.Contains(where, "ILIKE") || !strings.Contains(where, "@>") || len(args) != 4 {
		t.Fatalf("unexpected postgres filter sql=%q args=%v", where, args)
	}

	partial, err := buildPGLiteralFilter(datastore.And(
		datastore.IsType("usernameLowerCase", datastore.ValueString),
		datastore.Gt("usernameLowerCase", ""),
	))
	if err != nil {
		t.Fatalf("buildPGLiteralFilter: %v", err)
	}
	if !strings.Contains(partial, "jsonb_typeof") {
		t.Fatalf("expected jsonb_typeof in partial filter, got %q", partial)
	}
}

func TestPostgresConformanceSuite(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("KANRI_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set KANRI_TEST_POSTGRES_DSN to run live PostgreSQL conformance tests")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("kanri_test_%d", time.Now().UnixNano())
	st, err := Open(ctx, "pg-test", storage.StoreSpec{
		Kind:   storage.KindDatastore,
		Driver: DriverName,
		Config: map[string]any{"dsn": dsn, "schema": schema},
	})
	if err != nil {
		t.Fatalf("Open postgres: %v", err)
	}
	t.Cleanup(func() {
		_, _ = st.pool.Exec(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema))
		_ = st.Close(context.Background())
	})
	conformance.RunSuite(t, st)
}
