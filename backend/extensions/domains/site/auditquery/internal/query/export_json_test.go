package query_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/query"
)

type stubAuditReader struct {
	facts []audit.Fact
}

func (s stubAuditReader) Query(context.Context, audit.QueryFilter) (audit.QueryPage, error) {
	return audit.QueryPage{Items: s.facts, Total: int64(len(s.facts))}, nil
}

func TestResolveReferenceSupportsNamedEntitiesAndJSONExport(t *testing.T) {
	gotSpace, err := query.ResolveReference("space:space-42")
	if err != nil {
		t.Fatal(err)
	}
	wantSpace := audit.Ref("space", "space-42").String()
	if gotSpace != wantSpace {
		t.Fatalf("ResolveReference(space:space-42) = %q, want %q", gotSpace, wantSpace)
	}
	// Already hashed reference stays unchanged (idempotent).
	gotAgain, err := query.ResolveReference(gotSpace)
	if err != nil || gotAgain != gotSpace {
		t.Fatalf("idempotent hashed reference failed: got=%q err=%v", gotAgain, err)
	}

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	reader := stubAuditReader{
		facts: []audit.Fact{
			{ID: "f1", Action: "spaces.create", Actor: audit.UUID("u1").String(), Object: wantSpace, Outcome: "succeeded", OccurredAt: now},
			{ID: "f2", Action: "spaces.archive", Actor: audit.UUID("u1").String(), Object: wantSpace, Outcome: "succeeded", OccurredAt: now},
		},
	}
	out, err := query.CollectExport(t.Context(), reader, query.ExportInput{
		Format: "json",
		Reason: "quarterly audit",
	}, policy.Config{
		DefaultWindowDays: 7,
		MaxWindowDays:     90,
		MaxPageSize:       100,
		MaxExportRecords:  1000,
	}, now, func(f audit.Fact) ([]byte, error) {
		return json.Marshal(map[string]any{"id": f.ID, "action": f.Action})
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Extension != "json" || !strings.HasPrefix(out.ContentType, "application/json") || out.Count != 2 {
		t.Fatalf("unexpected JSON export metadata: %+v", out)
	}
	var parsed []map[string]any
	if err := json.Unmarshal(out.Payload, &parsed); err != nil || len(parsed) != 2 {
		t.Fatalf("invalid JSON array export: %v body=%s", err, string(out.Payload))
	}
}
