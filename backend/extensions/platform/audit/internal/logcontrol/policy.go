package logcontrol

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type control struct {
	apply    func(slog.Level) error
	base     slog.Level
	recorder audit.Recorder
	// Serialise operator decisions without holding the expiry lock during I/O.
	commands sync.Mutex
	timers   sync.WaitGroup
	mu       sync.Mutex
	closed   bool
	active   *lease
}

type lease struct {
	timer *time.Timer
	info  operation.Info
}

type Actuator interface {
	BindLevel(*slog.Logger) (func(slog.Level) error, slog.Level, bool)
}

func New(binding Actuator, logger *slog.Logger, recorder audit.Recorder) *control {
	c := &control{recorder: recorder}
	if binding != nil {
		apply, base, ok := binding.BindLevel(logger)
		if ok {
			c.apply, c.base = apply, base
		}
	}
	return c
}
func (c *control) Available() bool {
	if c.apply == nil || c.recorder == nil {
		return false
	}
	state, ok := c.recorder.(interface{ Enabled() bool })
	return !ok || state.Enabled()
}

func operationLevel(value string) (audit.Action, slog.Level, bool) {
	switch value {
	case "debug":
		return audit.Define("telemetry.level.debug"), slog.LevelDebug, true
	case "info":
		return audit.Define("telemetry.level.info"), slog.LevelInfo, true
	case "warn":
		return audit.Define("telemetry.level.warn"), slog.LevelWarn, true
	case "error":
		return audit.Define("telemetry.level.error"), slog.LevelError, true
	case "reset":
		return audit.Define("telemetry.level.reset"), 0, true
	}
	return audit.Action{}, 0, false
}
func (c *control) Change(ctx context.Context, actor audit.Reference, value string, ttl time.Duration) error {
	if !c.Available() {
		return audit.ErrDisabled
	}
	action, level, ok := operationLevel(value)
	if !ok || actor.String() == "" || (value == "reset" && ttl != 0) || (value != "reset" && (ttl <= 0 || ttl > time.Hour)) {
		return errors.New("invalid log level lease")
	}
	c.commands.Lock()
	defer c.commands.Unlock()
	if c.closed {
		return errors.New("log control closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info := operation.Info{Owner: "platform.audit.log-control", Name: "change", CorrelationID: operation.NewCorrelationID()}
	ctx = operation.With(ctx, info)
	event := audit.Event{Action: action, Actor: actor, Outcome: audit.Allowed}
	if err := audit.Confirm(ctx, c.recorder, event); err != nil {
		return err
	}
	c.mu.Lock()
	c.stopLease()
	if value == "reset" {
		level = c.base
	}
	if err := c.apply(level); err != nil {
		restoreErr := c.apply(c.base)
		c.mu.Unlock()
		event.Outcome = audit.Failed
		if restoreErr != nil {
			event.Outcome = audit.Unconfirmed
		}
		return errors.Join(err, restoreErr, audit.Confirm(ctx, c.recorder, event))
	}
	if value != "reset" {
		l := &lease{info: info}
		c.active = l
		c.timers.Add(1)
		l.timer = time.AfterFunc(ttl, func() { defer c.timers.Done(); c.expire(l) })
	}
	c.mu.Unlock()
	event.Outcome = audit.Succeeded
	if err := audit.Confirm(ctx, c.recorder, event); err != nil {
		c.mu.Lock()
		c.stopLease()
		restoreErr := c.apply(c.base)
		c.mu.Unlock()
		return errors.Join(err, restoreErr)
	}
	return nil
}

// stopLease requires mu. Each timer releases its slot exactly once.
func (c *control) stopLease() {
	if c.active != nil {
		if c.active.timer.Stop() {
			c.timers.Done()
		}
		c.active = nil
	}
}
func (c *control) expire(l *lease) {
	c.mu.Lock()
	if c.active != l {
		c.mu.Unlock()
		return
	}
	c.active = nil
	err := c.apply(c.base)
	c.mu.Unlock()
	ctx := operation.With(context.Background(), l.info)
	outcome := audit.Succeeded
	if err != nil {
		outcome = audit.Failed
	}
	audit.Emit(ctx, c.recorder, audit.Event{Action: audit.Define("telemetry.level.expire"), Outcome: outcome})
}
func (c *control) Close(ctx context.Context) error {
	c.commands.Lock()
	defer c.commands.Unlock()
	c.mu.Lock()
	c.closed = true
	l := c.active
	var restoreErr error
	if l != nil {
		c.stopLease()
		restoreErr = c.apply(c.base)
	}
	c.mu.Unlock()
	c.timers.Wait()
	if l != nil {
		outcome := audit.Succeeded
		if restoreErr != nil {
			outcome = audit.Failed
		}
		return errors.Join(restoreErr, audit.Confirm(operation.With(ctx, l.info), c.recorder, audit.Event{Action: audit.Define("telemetry.level.restore"), Outcome: outcome}))
	}
	return nil
}
