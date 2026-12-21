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
		{base, pgx.QueryExecModeCacheDescribe},
		{base + "&application_name=default_query_exec_mode%3Dcache_statement", pgx.QueryExecModeCacheDescribe},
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
	wantBoolExpr := pgTypedBoolExpr("active")
	if boolPartial != "("+wantBoolExpr+" = true)" {
		t.Fatalf("expected typed boolean partial filter %q, got %q", "("+wantBoolExpr+" = true)", boolPartial)
	}

	// Verify translatePGFilter inlines bool literals and uses identical expression.
	boolWhere, boolArgs, err := buildPGFilter(datastore.Eq("active", true))
	if err != nil {
		t.Fatalf("buildPGFilter(bool): %v", err)
	}
	if boolWhere != " WHERE ("+wantBoolExpr+" = true)" || len(boolArgs) != 0 {
		t.Fatalf("expected inline bool filter with 0 args, got sql=%q args=%v", boolWhere, boolArgs)
	}

	// Verify numeric OpEq, OpIn, buildPGLiteralFilter, and indexClause all emit identical pgTypedNumberExpr.
	wantNumExpr := pgTypedNumberExpr("uid")
	numWhere, numArgs, err := buildPGFilter(datastore.Eq("uid", int64(42)))
	if err != nil {
		t.Fatalf("buildPGFilter(num): %v", err)
	}
	if numWhere != " WHERE ("+wantNumExpr+" = $1)" || len(numArgs) != 1 {
		t.Fatalf("expected typed numeric Eq %q, got sql=%q args=%v", wantNumExpr, numWhere, numArgs)
	}
	numInWhere, numInArgs, err := buildPGFilter(datastore.In("uid", int64(1), int64(2)))
	if err != nil {
		t.Fatalf("buildPGFilter(num In): %v", err)
	}
	if numInWhere != " WHERE ("+wantNumExpr+" = ANY($1::double precision[]))" || len(numInArgs) != 1 {
		t.Fatalf("expected typed numeric In with %q, got sql=%q args=%v", wantNumExpr, numInWhere, numInArgs)
	}
	numPartial, err := buildPGLiteralFilter(datastore.Gt("uid", int64(0)))
	if err != nil {
		t.Fatalf("buildPGLiteralFilter(num Gt): %v", err)
	}
	if numPartial != "("+wantNumExpr+" > 0)" {
		t.Fatalf("expected typed numeric partial filter %q, got %q", "("+wantNumExpr+" > 0)", numPartial)
	}

	// Verify OpArrayContainsAny compiles homogeneous string slices to single GIN ?| operator.
	anyWhere, anyArgs, err := buildPGFilter(datastore.ArrayContainsAny("tags", "a", "b"))
	if err != nil {
		t.Fatalf("buildPGFilter(ArrayContainsAny): %v", err)
	}
	if !strings.Contains(anyWhere, "?| $1::text[]") || len(anyArgs) != 1 {
		t.Fatalf("expected GIN ?| $1::text[] with 1 arg, got sql=%q args=%v", anyWhere, anyArgs)
	}

	// Verify typed index clauses emit identical pgTypedNumberExpr / pgTypedBoolExpr.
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
	if clause != "("+wantNumExpr+", "+wantBoolExpr+")" {
		t.Fatalf("expected exact typed index clause, got %q", clause)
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

func TestPGPoolDefaultMaxConnsAndHelpers(t *testing.T) {
	t.Setenv("PGSERVICE", "")
	base := "postgres://example@127.0.0.1/example?sslmode=disable"

	cfg, err := parsePoolConfig(base)
	if err != nil {
		t.Fatalf("parsePoolConfig: %v", err)
	}
	if cfg.MaxConns != 25 {
		t.Fatalf("expected default MaxConns=25 when unset in DSN, got %d", cfg.MaxConns)
	}

	cfgExplicit, err := parsePoolConfig(base + "&pool_max_conns=12")
	if err != nil {
		t.Fatalf("parsePoolConfig explicit: %v", err)
	}
	if cfgExplicit.MaxConns != 12 {
		t.Fatalf("expected explicit pool_max_conns=12 preserved, got %d", cfgExplicit.MaxConns)
	}

	// Verify replaceFast and UpsertBatch use EXCLUDED.doc (single JSONB payload).
	replaceSQL := buildReplaceOnConflictSQL(`"public"."col_items"`)
	if !strings.Contains(replaceSQL, "EXCLUDED.doc") || strings.Contains(replaceSQL, "$3") {
		t.Fatalf("expected single-payload EXCLUDED.doc in replaceFast SQL, got %q", replaceSQL)
	}
	upsertSQL := buildUpsertBatchSQL(`"public"."col_items"`)
	if !strings.Contains(upsertSQL, "unnest($1::text[], $2::text[])") || !strings.Contains(upsertSQL, "EXCLUDED.doc") {
		t.Fatalf("unexpected UpsertBatch SQL: %q", upsertSQL)
	}

	// Verify legacyTruncatedPGIndexName vs safePGIndexName for >60 char names.
	longTbl := "col_very_long_collection_name_for_governance_records"
	idxName := "tenantId_1_spaceId_1_createdAt_desc_alpha"
	legacy := legacyTruncatedPGIndexName(longTbl, idxName)
	hashed := safePGIndexName(longTbl, idxName)
	if len(legacy) != 60 || legacy == hashed {
		t.Fatalf("expected distinct 60-char legacy=%q and hashed=%q", legacy, hashed)
	}

	// Verify buildPGOrder uses single-key typed expression for known fields and dual-key fallback for unknown fields.
	ft := map[string]datastore.ValueType{
		"priority":  datastore.ValueNumber,
		"active":    datastore.ValueBool,
		"createdAt": "",
		"name":      datastore.ValueString,
	}
	ordNum, err := buildPGOrder([]datastore.SortKey{{Field: "priority", Desc: true}}, ft)
	if err != nil || ordNum != " ORDER BY "+pgTypedNumberExpr("priority")+" DESC" {
		t.Fatalf("unexpected numeric ORDER BY: %q err=%v", ordNum, err)
	}
	ordBool, err := buildPGOrder([]datastore.SortKey{{Field: "active"}}, ft)
	if err != nil || ordBool != " ORDER BY "+pgTypedBoolExpr("active")+" ASC" {
		t.Fatalf("unexpected bool ORDER BY: %q err=%v", ordBool, err)
	}
	ordStr, err := buildPGOrder([]datastore.SortKey{{Field: "createdAt", Desc: true}}, ft)
	if err != nil || ordStr != " ORDER BY ("+pgTextPath("createdAt")+") DESC" {
		t.Fatalf("unexpected string/untyped-indexed ORDER BY: %q err=%v", ordStr, err)
	}
	ordUnknown, err := buildPGOrder([]datastore.SortKey{{Field: "adHocField", Desc: true}}, ft)
	if err != nil || !strings.Contains(ordUnknown, pgTypedNumberExpr("adHocField")+" DESC, ("+pgTextPath("adHocField")+") DESC") {
		t.Fatalf("expected safe dual-key fallback for undeclared field, got %q err=%v", ordUnknown, err)
	}

	// Empty inputs on new batch/lifecycle methods are safe no-ops without pool access.
	var emptyStore Store
	if err := emptyStore.UpsertBatch(context.Background(), "items", nil); err != nil {
		t.Fatalf("UpsertBatch empty: %v", err)
	}
	if err := emptyStore.EnsureTablesOnly(context.Background(), nil); err != nil {
		t.Fatalf("EnsureTablesOnly empty: %v", err)
	}
	if err := emptyStore.TruncateCollections(context.Background(), nil, true); err != nil {
		t.Fatalf("TruncateCollections empty: %v", err)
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
