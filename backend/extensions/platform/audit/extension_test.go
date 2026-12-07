package audit

import (
	"bytes"
	"context"
	"errors"
	port "github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }

type sinkFunc func(context.Context, port.Fact) error

func (f sinkFunc) Store(ctx context.Context, v port.Fact) error { return f(ctx, v) }

func TestBoundedDurableDecisionAfterDisconnect(t *testing.T) {
	var log bytes.Buffer
	var facts []port.Fact
	source := fixedClock{time.Date(2031, 1, 2, 3, 4, 5, 0, time.FixedZone("fixture", -5*3600))}
	r, err := BindClock(RecorderInputs{
		Sink: sinkFunc(func(ctx context.Context, f port.Fact) error {
			deadline, has := ctx.Deadline()
			if !has || ctx.Err() != nil || time.Until(deadline) > 2*time.Second || !f.Valid() {
				t.Fatal("bounded independent receipt")
			}
			if f.OccurredAt != source.at.UTC() {
				t.Fatal("audit event did not use its release clock in UTC")
			}
			facts = append(facts, f)
			return nil
		}),
		Logger: slog.New(slog.NewTextHandler(&log, nil)),
		Clock:  source,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(operation.With(t.Context(), operation.Info{CorrelationID: strings.Repeat("b", 32)}))
	cancel()
	e := port.Event{Action: port.Define("group.approve"), Actor: port.UUID("private-actor"), Outcome: port.Succeeded}
	for range 2 {
		if err := r.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if len(facts) != 2 || facts[0].ID == facts[1].ID || facts[0].CorrelationID != strings.Repeat("b", 32) || strings.Contains(facts[0].Actor, "private-actor") {
		t.Fatal("incorrect decision identity")
	}
	for _, s := range []sinkFunc{func(context.Context, port.Fact) error { panic("private-fault") }, func(context.Context, port.Fact) error { return errors.New("private-fault") }} {
		r, _ = Register(s, slog.New(slog.NewTextHandler(&log, nil)))
		if err := r.Record(ctx, e); !errors.Is(err, port.ErrUnconfirmed) {
			t.Fatal("missing safe failure")
		}
	}
	if strings.Contains(log.String(), "private-") || strings.Count(log.String(), "audit persistence unavailable") != 2 {
		t.Fatal("unexpected diagnostics")
	}
}
