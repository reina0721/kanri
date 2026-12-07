package logcontrol

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type testLogger struct {
	logger *slog.Logger
	level  slog.LevelVar
}

func TestActuatorErrorRestoresLevelAndRecordsFailure(t *testing.T) {
	records := &recordLog{}
	c := &control{recorder: records, base: slog.LevelInfo}
	chosen := []slog.Level{}
	c.apply = func(level slog.Level) error {
		chosen = append(chosen, level)
		if level == slog.LevelDebug {
			return errors.New("unavailable actuator")
		}
		return nil
	}
	if err := c.Change(t.Context(), audit.Ref("operator", "fixture"), "debug", time.Minute); err == nil {
		t.Fatal("failed actuator acknowledged")
	}
	if len(chosen) != 2 || chosen[0] != slog.LevelDebug || chosen[1] != slog.LevelInfo || c.active != nil || len(records.facts) != 2 || records.facts[1].outcome != audit.Failed {
		t.Fatal(chosen, records.facts)
	}
}

func newTestLogger() *testLogger {
	l := &testLogger{}
	l.level.Set(slog.LevelWarn)
	l.logger = slog.New(slog.NewJSONHandler(io.Discard, &slog.HandlerOptions{Level: &l.level}))
	return l
}
func (l *testLogger) BindLevel(s *slog.Logger) (func(slog.Level) error, slog.Level, bool) {
	return func(v slog.Level) error { l.level.Set(v); return nil }, slog.LevelWarn, s == l.logger
}

type auditCall struct {
	action, correlation string
	outcome             audit.Outcome
	actor               audit.Reference
}
type recordLog struct {
	mu     sync.Mutex
	facts  []auditCall
	deny   audit.Outcome
	expiry chan struct{}
}

func (r *recordLog) Record(ctx context.Context, event audit.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if event.Outcome == r.deny {
		return errors.New("journal unavailable")
	}
	info, _ := operation.From(ctx)
	r.facts = append(r.facts, auditCall{event.Action.String(), info.CorrelationID, event.Outcome, event.Actor})
	if event.Action.String() == "telemetry.level.expire" {
		close(r.expiry)
	}
	return nil
}
func TestAuditedLeaseExpiryRollbackAndIsolation(t *testing.T) {
	base := newTestLogger()
	other := newTestLogger()
	records := &recordLog{expiry: make(chan struct{})}
	c := New(base, base.logger, records)
	actor := audit.Ref("operator", "private-client-cert")
	ctx := t.Context()
	if err := c.Change(ctx, audit.Reference{}, "debug", time.Second); err == nil {
		t.Fatal("anonymous control")
	}
	records.deny = audit.Allowed
	if err := c.Change(ctx, actor, "debug", time.Second); err == nil || base.logger.Enabled(ctx, slog.LevelDebug) {
		t.Fatal("unaudited change")
	}
	records.deny = ""
	if err := c.Change(ctx, actor, "debug", time.Hour); err != nil {
		t.Fatal(err)
	}
	if !base.logger.Enabled(ctx, slog.LevelDebug) || other.logger.Enabled(ctx, slog.LevelDebug) {
		t.Fatal("instance isolation")
	}
	if err := c.Change(ctx, actor, "info", 35*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	select {
	case <-records.expiry:
	case <-time.After(2 * time.Second):
		t.Fatal("missing automatic expiry")
	}
	if base.logger.Enabled(ctx, slog.LevelInfo) {
		t.Fatal("startup level not restored")
	}
	records.mu.Lock()
	if len(records.facts) != 5 || records.facts[2].correlation != records.facts[4].correlation || records.facts[0].actor != actor || records.facts[4].actor.String() != "" {
		t.Fatal("wrong expiry provenance")
	}
	records.mu.Unlock()
	records.deny = audit.Succeeded
	if err := c.Change(ctx, actor, "debug", time.Hour); err == nil || base.logger.Enabled(ctx, slog.LevelDebug) {
		t.Fatal("unconfirmed completion left debug on")
	}
	records.deny = ""
	if err := c.Change(ctx, actor, "debug", time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(ctx); err != nil || base.logger.Enabled(ctx, slog.LevelDebug) {
		t.Fatal("close left override active")
	}
	if err := c.Change(ctx, actor, "debug", time.Second); err == nil {
		t.Fatal("control after close")
	}
}
