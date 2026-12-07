// Package audit records owner decisions using the selected instance's durable sink.
package audit

import (
	"context"
	"errors"
	"log/slog"
	"time"

	port "github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type recorder struct {
	sink  port.Sink
	log   *slog.Logger
	clock clock.Source
}

func Register(sink port.Sink, log *slog.Logger) (port.Recorder, error) {
	return BindClock(RecorderInputs{Sink: sink, Logger: log})
}

type RecorderInputs struct {
	Sink   port.Sink
	Logger *slog.Logger
	Clock  clock.Source
}

func BindClock(in RecorderInputs) (result port.Recorder, err error) {
	if in.Sink == nil || in.Logger == nil {
		return nil, errors.New("missing audit recorder dependencies")
	}
	return &recorder{sink: in.Sink, log: in.Logger, clock: in.Clock}, nil
}

func (r *recorder) Enabled() bool {
	state, ok := r.sink.(interface{ Enabled() bool })
	return !ok || state.Enabled()
}

func (r *recorder) Record(ctx context.Context, event port.Event) (err error) {
	defer func() {
		if recover() != nil {
			r.log.ErrorContext(ctx, "audit persistence unavailable")
			err = port.ErrUnconfirmed
		}
	}()
	if !r.Enabled() {
		return port.ErrDisabled
	}
	info, _ := operation.From(ctx)
	correlation := info.CorrelationID
	if !port.HexID(correlation) {
		correlation = operation.NewCorrelationID()
	}
	fact := port.Fact{ID: operation.NewCorrelationID(), CorrelationID: correlation,
		Action: event.Action.String(), Actor: event.Actor.String(), Object: event.Object.String(),
		Outcome: string(event.Outcome), OccurredAt: clock.Now(r.clock).UTC()}
	if !fact.Valid() {
		r.log.ErrorContext(ctx, "audit persistence unavailable")
		return port.ErrUnconfirmed
	}
	// A disconnected client may already have committed a mutation. Give its
	// audit decision an independent bounded window to obtain a durable receipt.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	err = r.sink.Store(writeCtx, fact)
	if err == nil || err == port.ErrDisabled || err == port.ErrUnconfirmed {
		return err
	}
	if !fault.Is(err, port.ErrUnconfirmed) {
		r.log.ErrorContext(ctx, "audit persistence unavailable")
	}
	return unconfirmed{err}
}

// The driver follows Unwrap to decide transaction retries. Keep the public
// message finite while leaving the cause available to that internal caller.
type unconfirmed struct{ cause error }

func (unconfirmed) Error() string        { return port.ErrUnconfirmed.Error() }
func (unconfirmed) Is(target error) bool { return target == port.ErrUnconfirmed }
func (e unconfirmed) Unwrap() error {
	return e.cause
}
