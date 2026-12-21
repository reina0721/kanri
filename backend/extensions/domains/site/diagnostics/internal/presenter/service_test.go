package presenter

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type stubProbes struct{}

func (stubProbes) Inspect(context.Context) []ProbeResult {
	return []ProbeResult{
		{ID: "datastore:data", Owner: "system.storage", OK: true, LatencyMs: 4},
		{ID: "search:bleve", Owner: "domains.search", OK: false, LatencyMs: 12, Error: "index warming"},
	}
}

type stubRealtime struct{}

func (stubRealtime) ActiveConnections() int { return 7 }

type stubLogInspector struct {
	entries []telemetry.LogEntry
	level   string
}

func (s *stubLogInspector) Query(f telemetry.LogQueryFilter) ([]telemetry.LogEntry, uint64) {
	var out []telemetry.LogEntry
	for _, e := range s.entries {
		if f.MinLevel == "ERROR" && e.Level != "ERROR" {
			continue
		}
		if f.MinLevel == "WARN" && e.Level != "WARN" && e.Level != "ERROR" {
			continue
		}
		out = append(out, e)
	}
	return out, uint64(len(s.entries))
}

func (s *stubLogInspector) Subscribe(context.Context, telemetry.LogQueryFilter) (<-chan telemetry.LogEntry, func()) {
	ch := make(chan telemetry.LogEntry, 4)
	return ch, func() { close(ch) }
}

func (s *stubLogInspector) Stats() telemetry.LogBufferStats {
	return telemetry.LogBufferStats{
		Capacity:      3000,
		Buffered:      len(s.entries),
		TotalCaptured: uint64(len(s.entries)),
		CurrentLevel:  s.level,
		BaseLevel:     "INFO",
	}
}

func (s *stubLogInspector) SetCapacity(int) {}

func (s *stubLogInspector) SetLevelWithTTL(level string, _ time.Duration) (telemetry.LogBufferStats, error) {
	s.level = strings.ToUpper(level)
	return s.Stats(), nil
}

func (s *stubLogInspector) ResetLevel() telemetry.LogBufferStats {
	s.level = "INFO"
	return s.Stats()
}

func TestDiagnosticsLogsCommandsAndBundle(t *testing.T) {
	logs := &stubLogInspector{
		level: "INFO",
		entries: []telemetry.LogEntry{
			{Seq: 1, Time: time.Now().UTC(), Level: "INFO", Category: "lifecycle", Message: "server booted", Attrs: map[string]any{"port": 8080}},
			{Seq: 2, Time: time.Now().UTC(), Level: "ERROR", Category: "application", Message: "database timeout", Attrs: map[string]any{"error": "context deadline exceeded", "password": "[REDACTED]"}},
		},
	}

	svc := New(Options{
		Logs:        logs,
		Probes:      stubProbes{},
		RealtimeHub: stubRealtime{},
	})
	principal := access.Principal{AccountID: "acc-admin", UID: 1}

	entries, latest, stats, err := svc.QueryLogs(t.Context(), telemetry.LogQueryFilter{MinLevel: "ERROR"})
	if err != nil {
		t.Fatalf("QueryLogs failed: %v", err)
	}
	if latest != 2 || len(entries) != 1 || entries[0].Attrs["password"] != "[REDACTED]" || stats.Buffered != 2 {
		t.Fatalf("unexpected query result: entries=%+v stats=%+v", entries, stats)
	}

	// Safe read-only diagnostic commands work
	res, err := svc.ExecCommand(t.Context(), principal, "runtime-stats", false)
	if err != nil || !res.OK || !strings.Contains(res.Output, "Goroutines:") {
		t.Fatalf("runtime-stats failed: res=%+v err=%v", res, err)
	}
	hRes, err := svc.ExecCommand(t.Context(), principal, "health", false)
	if err != nil || hRes.OK || !strings.Contains(hRes.Output, "index warming") {
		t.Fatalf("health failed: res=%+v err=%v", hRes, err)
	}

	// Unknown/shell commands are rejected (anti-RCE)
	if _, err := svc.ExecCommand(t.Context(), principal, "sh -c id", false); err != ErrUnknownCommand {
		t.Fatalf("expected ErrUnknownCommand for shell injection attempt, got %v", err)
	}

	// Mutating command blocked by default policy
	if _, err := svc.ExecCommand(t.Context(), principal, "logs level debug 60", true); err != ErrMutatingDisabled {
		t.Fatalf("expected ErrMutatingDisabled by default, got %v", err)
	}

	// Bundle export includes runtime, probes, and redacted error logs
	bundle, err := svc.GenerateBundle(t.Context(), BundleRequest{MinLevel: "WARN", Format: "markdown"})
	if err != nil {
		t.Fatalf("GenerateBundle failed: %v", err)
	}
	if !strings.Contains(bundle.Markdown, "Kanri Diagnostic Bundle") ||
		!strings.Contains(bundle.Markdown, "database timeout") {
		t.Fatalf("unexpected bundle output:\n%s", bundle.Markdown)
	}
}
