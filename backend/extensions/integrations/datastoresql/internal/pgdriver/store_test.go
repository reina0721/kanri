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

	// Verify OpIn string slices compile to = ANY($N::text[]) instead of OR chains.
	inWhere, inArgs, err := buildPGFilter(datastore.In("spaceId", "s1", "s2", "s3"))
	if err != nil {
		t.Fatalf("buildPGFilter(In): %v", err)
	}
	if !strings.Contains(inWhere, "= ANY($1::text[])") || len(inArgs) != 1 {
		t.Fatalf("expected = ANY($1::text[]), got sql=%q args=%v", inWhere, inArgs)
	}

	// Verify boolean partial filter matches pgCompareExpr so PG planner uses partial indexes.
	boolPartial, err := buildPGLiteralFilter(datastore.Eq("active", true))
	if err != nil {
		t.Fatalf("buildPGLiteralFilter(bool): %v", err)
	}
	if !strings.Contains(boolPartial, "jsonb_typeof") || !strings.Contains(boolPartial, "::boolean = true") {
		t.Fatalf("expected typed boolean partial filter, got %q", boolPartial)
	}

	// Verify typed index clauses emit double precision / boolean casts.
	clause, err := indexClause(datastore.IndexSpec{
		Name: "uid_unique",
		Keys: []datastore.IndexKey{
			{Field: "uid", KeyType: datastore.ValueNumber},
			{Field: "active", KeyType: datastore.ValueBool},
		},
	})
	if err != nil {
		t.Fatalf("indexClause: %v", err)
	}
	if !strings.Contains(clause, "::double precision") || !strings.Contains(clause, "::boolean") {
		t.Fatalf("expected typed index casts, got %q", clause)
	}

	// Verify projection pushdown compiles to jsonb_build_object with _id preserved.
	proj, err := pgProjectionExpr([]string{"spaceId", "name", "meta.author"})
	if err != nil {
		t.Fatalf("pgProjectionExpr: %v", err)
	}
	if !strings.Contains(proj, "jsonb_build_object") || !strings.Contains(proj, "'_id'") || !strings.Contains(proj, "'spaceId'") || !strings.Contains(proj, "'meta'") {
		t.Fatalf("unexpected projection expr: %q", proj)
	}

	// Verify fast-path JSONB update compiler handles Set + Unset + Inc and falls back on nested/array ops.
	var updArgs []any
	updExpr, ok, err := buildPGUpdateExpr("t.doc", datastore.NewUpdate().Set("status", "done").Unset("lease").Inc("versionNo", int64(1)), &updArgs)
	if err != nil || !ok {
		t.Fatalf("buildPGUpdateExpr fastpath failed: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(updExpr, "||") || !strings.Contains(updExpr, "- 'lease'") || !strings.Contains(updExpr, "jsonb_set") {
		t.Fatalf("unexpected fastpath update expr: %q", updExpr)
	}
	var fbArgs []any
	_, fbOK, fbErr := buildPGUpdateExpr("t.doc", datastore.NewUpdate().AddToSet("tags", "go"), &fbArgs)
	if fbErr != nil || fbOK {
		t.Fatalf("expected fallback for AddToSet, got ok=%v err=%v", fbOK, fbErr)
	}
}

func TestPGDialectHardeningIndexCollisionNULAndTypedGuards(t *testing.T) {
	// 1. safePGIndexName >60 char collision hash prevents silent truncation collisions.
	longTable := "col_very_long_collection_name_for_governance_records"
	a := safePGIndexName(longTable, "tenantId_1_spaceId_1_createdAt_desc_alpha")
	b := safePGIndexName(longTable, "tenantId_1_spaceId_1_createdAt_desc_beta")
	if len(a) > 60 || len(b) > 60 {
		t.Fatalf("expected index names <= 60 chars, got len(a)=%d len(b)=%d", len(a), len(b))
	}
	if a == b {
		t.Fatalf("expected distinct hashed index names for long colliding inputs, both=%q", a)
	}
	if a[51] != '_' || len(a) != 60 {
		t.Fatalf("expected 51-char prefix + '_' + 8-char sha256 hex, got %q (len=%d)", a, len(a))
	}

	// 2. PG JSONB NUL stripping removes U+0000 escapes while preserving literal \\u0000 text.
	raw, err := marshalPGJSON(map[string]any{
		"clean":   "hello\x00world\x00!",
		"literal": `\u0000keep`,
		"nested":  map[string]any{"x": "a\x00b"},
	})
	if err != nil {
		t.Fatalf("marshalPGJSON: %v", err)
	}
	var decoded map[string]any
	if err := datastore.DecodeJSON(raw, &decoded); err != nil {
		t.Fatalf("sanitized JSON must decode cleanly: %v (raw=%s)", err, string(raw))
	}
	if decoded["clean"] != "helloworld!" {
		t.Fatalf("expected NUL bytes stripped from clean string, got %q", decoded["clean"])
	}
	if decoded["literal"] != `\u0000keep` {
		t.Fatalf("expected literal escaped backslash sequence preserved, got %q", decoded["literal"])
	}
	if decoded["nested"].(map[string]any)["x"] != "ab" {
		t.Fatalf("expected nested NUL stripped, got %v", decoded["nested"])
	}

	// 3. Numeric and boolean expression indexes are guarded with jsonb_typeof CASE expressions.
	clause, err := indexClause(datastore.IndexSpec{
		Name: "typed_idx",
		Keys: []datastore.IndexKey{
			{Field: "orderNo", KeyType: datastore.ValueNumber},
			{Field: "enabled", KeyType: datastore.ValueBool},
		},
	})
	if err != nil {
		t.Fatalf("indexClause: %v", err)
	}
	if !strings.Contains(clause, "CASE WHEN jsonb_typeof(") || !strings.Contains(clause, "= 'number'") || !strings.Contains(clause, "= 'boolean'") {
		t.Fatalf("expected guarded jsonb_typeof CASE expressions in indexClause, got %q", clause)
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
