package pgdriver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func isolatedPostgres(t *testing.T) (*Store, storage.StoreSpec) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("KANRI_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set KANRI_TEST_POSTGRES_DSN to run PostgreSQL preparation tests")
	}
	schema := "kanri_test_" + randomID()
	spec := storage.StoreSpec{Kind: storage.KindDatastore, Driver: DriverName, Config: map[string]any{"dsn": dsn, "schema": schema}}
	s, err := Open(t.Context(), "test", spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`DROP SCHEMA "%s" CASCADE`, schema)); err != nil {
			t.Error(err)
		}
		if err := s.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	return s, spec
}

func TestPostgresSchemaFingerprint(t *testing.T) {
	spec := datastore.SchemaSpec{Collection: "records", Indexes: []datastore.IndexSpec{
		{Name: "name", Keys: []datastore.IndexKey{{Field: "label"}}, PartialFilter: datastore.Eq("status", "a")},
	}}
	a, err := compileSchemas([]datastore.SchemaSpec{spec, spec})
	if err != nil || len(a) != 1 {
		t.Fatalf("deduplicate same spec: %v", err)
	}
	spec.Indexes[0].PartialFilter = datastore.Eq("status", "b")
	b, err := compileSchemas([]datastore.SchemaSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	if a[0].fingerprint == b[0].fingerprint || a[0].indexes[0].fingerprint == b[0].indexes[0].fingerprint {
		t.Fatal("partial predicate did not invalidate table and index")
	}
}

func TestPostgresBatchAdoptsAndRepairs(t *testing.T) {
	s, _ := isolatedPostgres(t)
	ctx := t.Context()
	spec := datastore.SchemaSpec{Collection: "records", Indexes: []datastore.IndexSpec{
		{Name: "lookup", Keys: []datastore.IndexKey{{Field: "name"}}, Unique: true, PartialFilter: datastore.Eq("state", "enabled")},
		{Name: "expiry", Keys: []datastore.IndexKey{{Field: "expires"}}, TTL: true, ExpireAfter: time.Hour},
	}}
	cols, err := compileSchemas([]datastore.SchemaSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	col := cols[0]
	idx := col.indexes[0]
	table := s.qualifiedTable(col.table)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	readOID := func() uint32 {
		t.Helper()
		var oid uint32
		err := s.pool.QueryRow(ctx, "SELECT to_regclass($1)::oid", s.qualifiedTable(idx.name)).Scan(&oid)
		if err != nil {
			t.Fatal(err)
		}
		return oid
	}
	exec("CREATE TABLE " + table + " " + tableColumns)
	exec(idx.ddl(table, idx.name))
	legacyOID := readOID()
	other := datastore.SchemaSpec{Collection: "other", Indexes: []datastore.IndexSpec{
		{Name: "expires", Keys: []datastore.IndexKey{{Field: "end"}}, TTL: true},
	}}
	if err := s.EnsureSchemas(ctx, []datastore.SchemaSpec{spec, other}); err != nil {
		t.Fatal(err)
	}
	var shadows int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM pg_class WHERE relnamespace=(SELECT oid FROM pg_namespace WHERE nspname=$1) AND relname LIKE 'kanri_shadow_%'", s.schema).Scan(&shadows); err != nil || shadows != 0 {
		t.Fatalf("comparison relations left after adoption: %d %v", shadows, err)
	}
	if got := readOID(); got != legacyOID {
		t.Fatal("matching legacy index rebuilt")
	}
	if err := s.EnsureSchemas(ctx, []datastore.SchemaSpec{spec}); err != nil {
		t.Fatal(err)
	}
	if got := readOID(); got != legacyOID {
		t.Fatal("unchanged index rebuilt")
	}
	if len(s.ttlRules) != 2 {
		t.Fatal("subset changed unrelated TTL metadata")
	}
	spec.Indexes[0].PartialFilter = datastore.Eq("state", "disabled")
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	changed := readOID()
	if changed == legacyOID {
		t.Fatal("changed predicate left the old index")
	}
	exec("DROP INDEX " + s.qualifiedTable(idx.name))
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if readOID() == changed {
		t.Fatal("missing index was not recreated")
	}
	exec("DELETE FROM "+s.qualifiedTable("_kanri_ttl_specs")+" WHERE collection=$1", spec.Collection)
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	var ttl int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM "+s.qualifiedTable("_kanri_ttl_specs")).Scan(&ttl); err != nil || ttl != 2 {
		t.Fatalf("TTL restoration count=%d err=%v", ttl, err)
	}
	spec.Indexes = spec.Indexes[:1]
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if len(s.ttlRules) != 1 {
		t.Fatal("obsolete TTL rule still active")
	}
}

func TestPostgresBatchRollsBack(t *testing.T) {
	s, _ := isolatedPostgres(t)
	ctx := t.Context()
	spec := datastore.SchemaSpec{Collection: "new", Indexes: []datastore.IndexSpec{
		{Name: "expire", Keys: []datastore.IndexKey{{Field: "until"}}, TTL: true},
	}}
	abort := errors.New("abort caller transaction")
	err := s.WithinTx(ctx, func(txCtx context.Context) error {
		if err := s.EnsureSchema(txCtx, spec); err != nil {
			return err
		}
		failed := s.EnsureSeeds(txCtx, "new", []datastore.SeedRecord{{Filter: datastore.Eq("name", "one"), Document: map[string]any{"name": "one"}}})
		if failed != nil {
			return failed
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if s.ensured["col_new"] || len(s.ttlRules) != 0 {
		t.Fatal("rollback polluted store cache")
	}
	var count int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM "+s.qualifiedTable("_kanri_schema_objects")).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rolled-back marker count=%d err=%v", count, err)
	}
	if _, err := s.pool.Exec(ctx, "SELECT 1 FROM "+s.qualifiedTable("col_new")); err == nil {
		t.Fatal("rolled-back table exists")
	}
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2"} {
		if err := s.Collection("new").Insert(ctx, map[string]any{"_id": id, "collision": "duplicate"}); err != nil {
			t.Fatal(err)
		}
	}
	spec.Indexes = append(spec.Indexes, datastore.IndexSpec{Name: "unique", Keys: []datastore.IndexKey{{Field: "collision"}}, Unique: true})
	if err := s.EnsureSchema(ctx, spec); err == nil {
		t.Fatal("unique index accepted duplicate data")
	}
	var marked bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+s.qualifiedTable("_kanri_schema_objects")+" WHERE name=$1)", safePGIndexName("col_new", "unique")).Scan(&marked); err != nil || marked {
		t.Fatalf("failed DDL marker=%t err=%v", marked, err)
	}
}

func TestPostgresConcurrentPreparationAndSeeds(t *testing.T) {
	a, storeSpec := isolatedPostgres(t)
	ctx := t.Context()
	b, err := Open(ctx, "peer", storeSpec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close(context.Background()) })
	spec := datastore.SchemaSpec{Collection: "catalog", Indexes: []datastore.IndexSpec{
		{Name: "logical", Keys: []datastore.IndexKey{{Field: "code"}}, Unique: true},
	}}
	natural := []datastore.SeedRecord{
		{Filter: datastore.Eq("code", "A"), Document: map[string]any{"_id": "a", "code": "A", "label": "default"}},
		{Filter: datastore.Eq("code", "B"), Document: map[string]any{"_id": "b", "code": "B", "label": "default"}},
	}
	var wg sync.WaitGroup
	for _, s := range []*Store{a, b} {
		wg.Go(func() {
			if err := s.EnsureSchema(ctx, spec); err != nil {
				t.Error(err)
				return
			}
			if err := s.EnsureSeeds(ctx, "catalog", natural); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	col := a.Collection("catalog")
	if _, err := col.DeleteOne(ctx, natural[0].Filter); err != nil {
		t.Fatal(err)
	}
	if err := col.Insert(ctx, map[string]any{"_id": "legacy", "code": "A", "label": "custom"}); err != nil {
		t.Fatal(err)
	}
	if _, err := col.DeleteOne(ctx, natural[1].Filter); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureSeeds(ctx, "catalog", natural); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{a, b} {
		if err := s.EnsureSeeds(ctx, "catalog", natural); err != nil {
			t.Fatal(err)
		}
	}
	var saved map[string]any
	ok, err := col.FindOne(ctx, natural[0].Filter, &saved)
	if err != nil || !ok || saved["_id"] != "legacy" || saved["label"] != "custom" {
		t.Fatalf("existing logical record changed: %v %v", saved, err)
	}
	if count, err := col.Count(ctx, datastore.All()); err != nil || count != 2 {
		t.Fatalf("restored record count %d: %v", count, err)
	}
}

func TestPostgresFailedIndexMigrationLeavesLegacyIndex(t *testing.T) {
	s, _ := isolatedPostgres(t)
	ctx := t.Context()
	spec := datastore.SchemaSpec{Collection: "records", Indexes: []datastore.IndexSpec{
		{Name: "key", Keys: []datastore.IndexKey{{Field: "key"}}},
	}}
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := s.Collection("records").Insert(ctx, map[string]any{"_id": id, "key": "same"}); err != nil {
			t.Fatal(err)
		}
	}
	spec.Indexes[0].Unique = true
	err := s.WithinTx(ctx, func(txCtx context.Context) error {
		if err := s.EnsureSchema(txCtx, spec); err == nil {
			return errors.New("invalid unique replacement succeeded")
		}
		// The caller can still perform unrelated work and commit its own transaction.
		return s.Collection("records").Insert(txCtx, map[string]any{"_id": "c", "key": "same"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var shadowCount int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM pg_class WHERE relnamespace=(SELECT oid FROM pg_namespace WHERE nspname=$1) AND relname LIKE 'kanri_shadow_%'", s.schema).Scan(&shadowCount); err != nil || shadowCount != 0 {
		t.Fatalf("incomplete migration left %d comparison objects: %v", shadowCount, err)
	}
	var retained bool
	err = s.pool.QueryRow(ctx, "SELECT NOT i.indisunique FROM pg_index i JOIN "+s.qualifiedTable("_kanri_schema_objects")+" m ON i.indexrelid=m.object_oid WHERE m.name=$1", safePGIndexName("col_records", "key")).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("rollback lost index or its marker: %t, %v", retained, err)
	}
}

func TestPostgresSeedConflictingUnrelatedLogicalKey(t *testing.T) {
	s, _ := isolatedPostgres(t)
	ctx := t.Context()
	schema := datastore.SchemaSpec{Collection: "catalog", Indexes: []datastore.IndexSpec{{Name: "code", Keys: []datastore.IndexKey{{Field: "code"}}, Unique: true}}}
	if err := s.EnsureSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}
	if err := s.Collection("catalog").Insert(ctx, map[string]any{"_id": "occupied", "code": "operator"}); err != nil {
		t.Fatal(err)
	}
	records := []datastore.SeedRecord{
		{Filter: datastore.Eq("code", "first"), Document: map[string]any{"code": "first"}},
		{Filter: datastore.Eq("code", "missing"), Document: map[string]any{"_id": "occupied", "code": "missing"}},
	}
	if err := s.EnsureSeeds(ctx, "catalog", records); !errors.Is(err, datastore.ErrDuplicateKey) {
		t.Fatalf("unexpected collision result: %v", err)
	}
	count, err := s.Collection("catalog").Count(ctx, datastore.All())
	if err != nil || count != 1 {
		t.Fatalf("seed batch partially applied: %d %v", count, err)
	}
}

func TestPostgresCompletedPreparationIsReadOnly(t *testing.T) {
	s, storeSpec := isolatedPostgres(t)
	ctx := t.Context()
	spec := datastore.SchemaSpec{Collection: "warm", Indexes: []datastore.IndexSpec{
		{Name: "code", Keys: []datastore.IndexKey{{Field: "code"}}, Unique: true},
		{Name: "ttl", Keys: []datastore.IndexKey{{Field: "until"}}, TTL: true},
	}}
	seeds := []datastore.SeedRecord{{Filter: datastore.Eq("code", "ready"), Document: map[string]any{"code": "ready"}}}
	if err := s.EnsureSchema(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSeeds(ctx, "warm", seeds); err != nil {
		t.Fatal(err)
	}
	storeSpec.Config["maxConns"] = 1
	peer, err := Open(ctx, "reopen", storeSpec)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close(context.Background())
	if _, err := peer.pool.Exec(ctx, "SET default_transaction_read_only=on"); err != nil {
		t.Fatal(err)
	}
	if err := peer.EnsureSchema(ctx, spec); err != nil {
		t.Fatalf("warm schema needed write access: %v", err)
	}
	if err := peer.EnsureSeeds(ctx, "warm", seeds); err != nil {
		t.Fatalf("existing seed needed write access: %v", err)
	}
}
