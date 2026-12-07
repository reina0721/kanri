package query

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
)

type fakeReader struct {
	facts []audit.Fact
	calls []audit.QueryFilter
	err   error
}

func (f *fakeReader) Query(_ context.Context, filter audit.QueryFilter) (audit.QueryPage, error) {
	f.calls = append(f.calls, filter)
	if f.err != nil {
		return audit.QueryPage{}, f.err
	}
	start := (filter.Page - 1) * filter.PageSize
	if start >= len(f.facts) {
		return audit.QueryPage{Items: []audit.Fact{}, Total: int64(len(f.facts))}, nil
	}
	end := min(start+filter.PageSize, len(f.facts))
	return audit.QueryPage{
		Items: append([]audit.Fact(nil), f.facts[start:end]...),
		Total: int64(len(f.facts)),
	}, nil
}

func TestResolveReferenceSupportsRawAndHashedRefs(t *testing.T) {
	uidRef := audit.UID(42).String()
	uuidRef := audit.UUID("acc-001").String()

	gotUID, err := ResolveReference("uid:42")
	if err != nil || gotUID != uidRef {
		t.Fatalf("uid helper mismatch: got %q err %v, want %q", gotUID, err, uidRef)
	}
	gotHashedUID, err := ResolveReference(uidRef)
	if err != nil || gotHashedUID != uidRef {
		t.Fatalf("already-hashed uid should pass through verbatim: got %q err %v", gotHashedUID, err)
	}
	gotUUID, err := ResolveReference("uuid:acc-001")
	if err != nil || gotUUID != uuidRef {
		t.Fatalf("uuid helper mismatch: got %q err %v, want %q", gotUUID, err, uuidRef)
	}
	gotHashedUUID, err := ResolveReference(uuidRef)
	if err != nil || gotHashedUUID != uuidRef {
		t.Fatalf("already-hashed uuid should pass through verbatim: got %q err %v", gotHashedUUID, err)
	}
	exact, err := ResolveReference("custom:exact-match")
	if err != nil || exact != "custom:exact-match" {
		t.Fatalf("exact ref mismatch: got %q err %v", exact, err)
	}
	for _, bad := range []string{"uid:-1", "uid:notanumber", "uid:", "uuid:"} {
		if _, err := ResolveReference(bad); !errors.Is(err, ErrInvalidActor) {
			t.Fatalf("expected ErrInvalidActor for %q, got %v", bad, err)
		}
	}
}

func TestResolveTimeWindowAndPagination(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	cfg := policy.DefaultConfig()

	from, to, err := ResolveTimeWindow("", "", cfg, now)
	if err != nil {
		t.Fatalf("default window failed: %v", err)
	}
	if !to.Equal(now) || !from.Equal(now.Add(-30*24*time.Hour)) {
		t.Fatalf("unexpected default window: from=%v to=%v", from, to)
	}

	// Unix millis and RFC3339 both accepted.
	fromMs := now.Add(-48 * time.Hour).UnixMilli()
	from2, to2, err := ResolveTimeWindow(
		time.UnixMilli(fromMs).UTC().Format(time.RFC3339),
		"1796558400000", // 2026-12-06T12:00:00Z
		cfg,
		now,
	)
	if err != nil || !from2.Equal(now.Add(-48*time.Hour)) || !to2.Equal(now) {
		t.Fatalf("unexpected parsed window: from=%v to=%v err=%v", from2, to2, err)
	}

	// Reversed range rejected.
	if _, _, err := ResolveTimeWindow(now.Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339), cfg, now); !errors.Is(err, ErrInvalidTimeRange) {
		t.Fatalf("expected ErrInvalidTimeRange for from > to, got %v", err)
	}

	// Window > maxWindowDays rejected.
	if _, _, err := ResolveTimeWindow(now.Add(-400*24*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), cfg, now); !errors.Is(err, ErrWindowTooLarge) {
		t.Fatalf("expected ErrWindowTooLarge, got %v", err)
	}

	// PageSize clamped to MaxPageSize.
	page, size, err := ParsePagination("2", "500", cfg)
	if err != nil || page != 2 || size != cfg.MaxPageSize {
		t.Fatalf("expected clamped pagination (2, %d), got (%d, %d, %v)", cfg.MaxPageSize, page, size, err)
	}
	if _, _, err := ParsePagination("0", "10", cfg); !errors.Is(err, ErrInvalidPagination) {
		t.Fatalf("expected ErrInvalidPagination for page=0, got %v", err)
	}
}

func TestCSVFormulaNeutralizationAndRFC4180(t *testing.T) {
	cases := map[string]string{
		"=CMD|' /C calc'!A0": "'=CMD|' /C calc'!A0",
		"+1+1":               "'+1+1",
		"-2+3":               "'-2+3",
		"@SUM(A1:A2)":        "'@SUM(A1:A2)",
		"\t=1":               "'\t=1",
		"  =HYPERLINK()":     "'  =HYPERLINK()",
		"normal.action":      "normal.action",
		"":                   "",
	}
	for in, want := range cases {
		if got := NeutralizeCSVCell(in); got != want {
			t.Errorf("NeutralizeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}

	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	raw, err := EncodeCSV([]audit.Fact{{
		ID:            "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Action:        "=evil.action",
		Actor:         "+actor",
		Object:        "-object,with\"quote",
		Outcome:       "@denied",
		OccurredAt:    now,
	}})
	if err != nil {
		t.Fatalf("EncodeCSV failed: %v", err)
	}
	if !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("expected RFC 4180 CRLF line endings")
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatalf("parse generated CSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected header + 1 row, got %d rows", len(rows))
	}
	if rows[1][2] != "'=evil.action" || rows[1][3] != "'+actor" || rows[1][4] != `'-object,with"quote` || rows[1][5] != "'@denied" {
		t.Fatalf("unexpected neutralized CSV cells: %#v", rows[1])
	}
}

func TestCollectExportPaginatesAndComputesSHA256(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	facts := make([]audit.Fact, 5)
	for i := range facts {
		facts[i] = audit.Fact{
			ID:            "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + string(rune('a'+i)),
			CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			Action:        "account.login",
			Actor:         audit.UID(int64(i + 1)).String(),
			Object:        audit.Ref("session", "s").String(),
			Outcome:       string(audit.Succeeded),
			OccurredAt:    now.Add(-time.Duration(i) * time.Minute),
		}
	}

	reader := &fakeReader{facts: facts}
	cfg := policy.Config{
		MaxPageSize:       2,
		MaxExportRecords:  4,
		DefaultWindowDays: 30,
		MaxWindowDays:     365,
	}
	out, err := CollectExport(t.Context(), reader, ExportInput{
		Format:     FormatNDJSON,
		MaxRecords: 10, // clamped to cfg.MaxExportRecords = 4
	}, cfg, now, func(f audit.Fact) ([]byte, error) {
		return json.Marshal(map[string]string{
			"id":     f.ID,
			"action": f.Action,
		})
	})
	if err != nil {
		t.Fatalf("CollectExport failed: %v", err)
	}
	if out.Count != 4 || len(reader.calls) != 2 {
		t.Fatalf("expected 4 records over 2 pages, got count=%d pages=%d", out.Count, len(reader.calls))
	}
	sum := sha256.Sum256(out.Payload)
	if out.SHA256Hex != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA256 mismatch: got %s, want %s", out.SHA256Hex, hex.EncodeToString(sum[:]))
	}
}
