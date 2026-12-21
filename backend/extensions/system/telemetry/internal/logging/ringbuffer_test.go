package logging

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

func TestRingBufferCapturesRedactsAndStreamsLogs(t *testing.T) {
	var buf bytes.Buffer
	out := New(&buf, slog.LevelInfo)
	log := out.Logger()
	ins := out.Inspector()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, unsub := ins.Subscribe(ctx, telemetry.LogQueryFilter{MinLevel: "WARN"})
	defer unsub()

	log.Info("storage migration started", "space_id", "sp-1", "password", "super-secret-123")
	log.Warn("upstream slow response", "token", "kr_pat_abc123", "duration", 250*time.Millisecond, "detail", "Bearer secret-jwt")
	log.Error("blob checksum mismatch", "blob_hash", "abc123", "error", "sha256 mismatch")

	entries, latest := ins.Query(telemetry.LogQueryFilter{Limit: 10})
	if latest < 3 || len(entries) != 3 {
		t.Fatalf("expected 3 captured log entries, got len=%d latest=%d", len(entries), latest)
	}
	if entries[0].Message != "storage migration started" {
		t.Fatalf("expected real message preserved in diagnostic buffer, got %q", entries[0].Message)
	}
	if entries[0].Attrs["password"] != "[REDACTED]" {
		t.Fatalf("expected password redacted, got %#v", entries[0].Attrs["password"])
	}
	if entries[1].Attrs["token"] != "[REDACTED]" || entries[1].Attrs["detail"] != "[REDACTED]" {
		t.Fatalf("expected secret token/bearer redacted, got %#v", entries[1].Attrs)
	}
	if entries[2].Attrs["error"] != "sha256 mismatch" {
		t.Fatalf("expected non-secret error preserved, got %#v", entries[2].Attrs["error"])
	}

	// Verify live subscriber received only WARN and ERROR
	var streamed []telemetry.LogEntry
	for range 2 {
		select {
		case e := <-stream:
			streamed = append(streamed, e)
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for streamed log entry")
		}
	}
	if streamed[0].Level != "WARN" || streamed[1].Level != "ERROR" {
		t.Fatalf("unexpected streamed levels: %+v", streamed)
	}

	// Verify SetLevelWithTTL and ResetLevel
	stats, err := ins.SetLevelWithTTL("debug", 50*time.Millisecond)
	if err != nil || stats.CurrentLevel != "DEBUG" || stats.OverrideExpiresAt == nil {
		t.Fatalf("unexpected level override stats: %+v err=%v", stats, err)
	}
	time.Sleep(120 * time.Millisecond)
	if cur := ins.Stats().CurrentLevel; !strings.EqualFold(cur, "INFO") {
		t.Fatalf("expected level auto-reset to INFO after TTL, got %s", cur)
	}
}
