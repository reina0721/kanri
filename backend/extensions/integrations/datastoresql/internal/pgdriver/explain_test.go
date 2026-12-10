package pgdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func planHasIndexScan(node map[string]any) (hasIndex, hasSeq bool) {
	if nt, ok := node["Node Type"].(string); ok {
		switch nt {
		case "Index Scan", "Index Only Scan", "Bitmap Index Scan":
			hasIndex = true
		case "Seq Scan":
			hasSeq = true
		}
	}
	if sub, ok := node["Plans"].([]any); ok {
		for _, child := range sub {
			if m, ok := child.(map[string]any); ok {
				ci, cs := planHasIndexScan(m)
				hasIndex = hasIndex || ci
				hasSeq = hasSeq || cs
			}
		}
	}
	return hasIndex, hasSeq
}

// TestPGExplainHotPaths verifies PostgreSQL uses indexes (no Seq Scan) on hot-path
// JSONB expression, typed numeric, and partial-filter queries. Activated when
// KANRI_TEST_POSTGRES_DSN is configured.
func TestPGExplainHotPaths(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("KANRI_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set KANRI_TEST_POSTGRES_DSN to run live PostgreSQL EXPLAIN plan guards")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("kanri_explain_%d", time.Now().UnixNano())
	st, err := Open(ctx, "pg-explain", storage.StoreSpec{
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

	specs := []datastore.SchemaSpec{
		{
			Collection: "user_sessions",
			Indexes: []datastore.IndexSpec{
				{Name: "tokenHash_unique", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
			},
		},
		{
			Collection: "user-auths",
			Indexes: []datastore.IndexSpec{
				{Name: "uid_unique", Keys: []datastore.IndexKey{{Field: "uid", KeyType: datastore.ValueNumber}}, Unique: true},
			},
		},
		{
			Collection: "kb_nodes",
			Indexes: []datastore.IndexSpec{
				{
					Name: "active_sibling_casefold_unique",
					Keys: []datastore.IndexKey{
						{Field: "spaceId"},
						{Field: "parentId"},
						{Field: "normalizedName"},
					},
					Unique:        true,
					PartialFilter: datastore.Eq("active", true),
				},
			},
		},
		{
			Collection: "acl_rules",
			Indexes: []datastore.IndexSpec{
				{Name: "space_rules", Keys: []datastore.IndexKey{{Field: "spaceId"}}},
			},
		},
		{
			Collection: "background-jobs",
			Indexes: []datastore.IndexSpec{
				{Name: "queue_status_runAt", Keys: []datastore.IndexKey{{Field: "queue"}, {Field: "status"}, {Field: "runAt"}}},
			},
		},
	}
	if err := st.EnsureSchemas(ctx, specs); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}

	const rows = 400
	sessions := make([]any, rows)
	auths := make([]any, rows)
	nodes := make([]any, rows)
	rules := make([]any, rows)
	jobs := make([]any, rows)
	baseTime := datastore.FormatCanonicalTime(time.Now().UTC())
	for i := 0; i < rows; i++ {
		sessions[i] = map[string]any{"_id": fmt.Sprintf("s%d", i), "tokenHash": fmt.Sprintf("hash-%04d", i)}
		auths[i] = map[string]any{"_id": fmt.Sprintf("u%d", i), "uid": int64(i + 1), "email": fmt.Sprintf("u%d@example.com", i)}
		nodes[i] = map[string]any{
			"_id":            fmt.Sprintf("n%d", i),
			"spaceId":        fmt.Sprintf("sp-%02d", i%40),
			"parentId":       fmt.Sprintf("p-%02d", i%10),
			"normalizedName": fmt.Sprintf("file-%04d.md", i),
			"active":         true,
		}
		rules[i] = map[string]any{"_id": fmt.Sprintf("r%d", i), "spaceId": fmt.Sprintf("sp-%02d", i%40), "subjectId": "u1"}
		jobs[i] = map[string]any{
			"_id":    fmt.Sprintf("j%d", i),
			"queue":  fmt.Sprintf("q-%02d", i%10),
			"status": "succeeded",
			"runAt":  baseTime,
		}
	}
	for col, batch := range map[string][]any{
		"user_sessions":   sessions,
		"user-auths":      auths,
		"kb_nodes":        nodes,
		"acl_rules":       rules,
		"background-jobs": jobs,
	} {
		if err := st.InsertBatch(ctx, col, batch); err != nil {
			t.Fatalf("InsertBatch(%s): %v", col, err)
		}
		tbl, err := st.ensureTable(ctx, col)
		if err != nil {
			t.Fatalf("ensureTable(%s): %v", col, err)
		}
		if _, err := st.pool.Exec(ctx, fmt.Sprintf(`ANALYZE %s`, st.qualifiedTable(tbl))); err != nil {
			t.Fatalf("ANALYZE %s: %v", col, err)
		}
	}

	checks := []struct {
		name       string
		collection string
		filter     datastore.Filter
	}{
		{
			name:       "user_sessions.tokenHash",
			collection: "user_sessions",
			filter:     datastore.Eq("tokenHash", "hash-0042"),
		},
		{
			name:       "user-auths.uid",
			collection: "user-auths",
			filter:     datastore.Eq("uid", int64(42)),
		},
		{
			name:       "kb_nodes.(spaceId,parentId,active=true)",
			collection: "kb_nodes",
			filter: datastore.And(
				datastore.Eq("spaceId", "sp-01"),
				datastore.Eq("parentId", "p-01"),
				datastore.Eq("active", true),
			),
		},
		{
			name:       "acl_rules.spaceId",
			collection: "acl_rules",
			filter:     datastore.Eq("spaceId", "sp-01"),
		},
		{
			name:       "background-jobs.(queue,status,runAt)",
			collection: "background-jobs",
			filter: datastore.And(
				datastore.Eq("queue", "q-01"),
				datastore.Eq("status", "pending"),
				datastore.Lte("runAt", baseTime),
			),
		},
	}

	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			tbl, err := st.ensureTable(ctx, tc.collection)
			if err != nil {
				t.Fatalf("ensureTable: %v", err)
			}
			where, args, err := buildPGFilter(tc.filter)
			if err != nil {
				t.Fatalf("buildPGFilter: %v", err)
			}
			q := fmt.Sprintf(`EXPLAIN (FORMAT JSON) SELECT doc FROM %s%s`, st.qualifiedTable(tbl), where)
			var rawPlan []byte
			if err := st.pool.QueryRow(ctx, q, args...).Scan(&rawPlan); err != nil {
				t.Fatalf("EXPLAIN failed: %v (sql=%s)", err, q)
			}
			var plans []struct {
				Plan map[string]any `json:"Plan"`
			}
			if err := json.Unmarshal(rawPlan, &plans); err != nil || len(plans) == 0 {
				t.Fatalf("decode EXPLAIN JSON: %v (raw=%s)", err, string(rawPlan))
			}
			hasIdx, hasSeq := planHasIndexScan(plans[0].Plan)
			if !hasIdx || hasSeq {
				t.Fatalf("hot-path query %s fell back to sequential scan: hasIdx=%v hasSeq=%v plan=%s",
					tc.name, hasIdx, hasSeq, string(rawPlan))
			}
		})
	}
}
