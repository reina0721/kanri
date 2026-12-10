package pgdriver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func TestPGFilterNegationCoalesceAndNumericIn(t *testing.T) {
	// P0-3: OpNin (fastpath & fallback), OpNe (bool/number), OpNot must coalesce SQL NULL to FALSE
	// so missing JSONB fields match MongoDB/memstore semantics.
	for name, f := range map[string]datastore.Filter{
		"nin_strings": datastore.Nin("status", "gc_deleting", "deleted"),
		"nin_mixed":   datastore.Nin[any]("code", "a", int64(2)),
		"ne_bool":     datastore.Ne("disabled", true),
		"ne_number":   datastore.Ne("retries", int64(3)),
		"not_eq":      datastore.Not(datastore.Eq("archived", true)),
	} {
		where, _, err := buildPGFilter(f)
		if err != nil {
			t.Fatalf("%s: buildPGFilter error: %v", name, err)
		}
		if !strings.Contains(where, "NOT COALESCE(") {
			t.Fatalf("%s: expected NOT COALESCE(..., FALSE) to handle NULL missing fields, got %q", name, where)
		}
	}

	// Numeric OpIn compiles to = ANY($N::double precision[]) fast-path.
	inWhere, inArgs, err := buildPGFilter(datastore.In("uid", int64(10), int64(20), int64(30)))
	if err != nil {
		t.Fatalf("numeric OpIn: %v", err)
	}
	if !strings.Contains(inWhere, "= ANY($1::double precision[])") || len(inArgs) != 1 {
		t.Fatalf("expected numeric OpIn ANY fastpath, got sql=%q args=%v", inWhere, inArgs)
	}
}

func TestPGFastpathMultiIncLinearAndSetOnInsertIDAndProjection(t *testing.T) {
	// P1-10: Multi-field UpdInc must scale linearly O(k), never exponentially O(2^k).
	upd := datastore.NewUpdate()
	for i := 0; i < 16; i++ {
		upd = upd.Inc(fmt.Sprintf("c%d", i), int64(1))
	}
	var args []any
	expr, ok, err := buildPGUpdateExpr("doc", upd, &args)
	if err != nil || !ok {
		t.Fatalf("expected multi-UpdInc to stay on fastpath, ok=%v err=%v", ok, err)
	}
	if len(expr) > 8192 {
		t.Fatalf("expected linear SQL size for 16 Inc ops, got %d bytes (exponential blowup)", len(expr))
	}

	// P1-11: UpdSetOnInsert on "_id" must be accepted on fastpath (processed before _id rejection).
	upsertUpd := datastore.NewUpdate().Set("name", "alice").SetOnInsert("_id", "id-1")
	var upsertArgs []any
	if _, ok, err := buildPGUpdateExpr("doc", upsertUpd, &upsertArgs); err != nil || !ok {
		t.Fatalf("expected UpdSetOnInsert on _id to remain on fastpath during upsert, ok=%v err=%v", ok, err)
	}

	// P1-10: pgProjectionExpr must not use recursive jsonb_strip_nulls (which would delete nested explicit nulls).
	projSQL, err := pgProjectionExpr([]string{"nodeId", "meta"})
	if err != nil {
		t.Fatalf("pgProjectionExpr: %v", err)
	}
	if strings.Contains(projSQL, "jsonb_strip_nulls") {
		t.Fatalf("pgProjectionExpr must not emit recursive jsonb_strip_nulls: %q", projSQL)
	}
}
