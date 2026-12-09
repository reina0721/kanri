package pgdriver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/conformance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func TestPostgresExecutionMode(t *testing.T) {
	t.Setenv("PGSERVICE", "")
	base := "postgres://example@127.0.0.1/example?sslmode=disable"
	for _, tc := range []struct {
		dsn  string
		mode pgx.QueryExecMode
	}{
		{base, pgx.QueryExecModeExec},
		{base + "&application_name=default_query_exec_mode%3Dcache_statement", pgx.QueryExecModeExec},
		{base + "&default_query_exec_mode=cache_statement", pgx.QueryExecModeCacheStatement},
		{"host=127.0.0.1 sslmode=disable default_query_exec_mode='describe_exec'", pgx.QueryExecModeDescribeExec},
	} {
		cfg, err := parsePoolConfig(tc.dsn)
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.ConnConfig.DefaultQueryExecMode; got != tc.mode {
			t.Fatalf("execution mode: got %s, want %s", got, tc.mode)
		}
	}
	file := filepath.Join(t.TempDir(), "services.conf")
	if err := os.WriteFile(file, []byte("[pool]\nhost=127.0.0.1\nsslmode=disable\ndefault_query_exec_mode=cache_statement\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGSERVICEFILE", file)
	t.Setenv("PGSERVICE", "pool")
	cfg, err := parsePoolConfig("dbname=example")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeCacheStatement {
		t.Fatal("lost explicit execution mode from service")
	}
	cfg, err = parsePoolConfig("dbname=example default_query_exec_mode=simple_protocol")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeSimpleProtocol {
		t.Fatal("explicit DSN did not override service")
	}
}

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
