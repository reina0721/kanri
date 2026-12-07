// Package channel applies one adapter's budget, admission limit and breaker.
package channel

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	port "github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/sony/gobreaker/v2"
)

type Policy = port.Policy

type Gate struct {
	name     string
	timeout  time.Duration
	slots    chan struct{}
	breaker  *gobreaker.TwoStepCircuitBreaker[struct{}]
	observer telemetry.Observer
}

var (
	errLimited  = errors.New("dependency channel at capacity")
	errOpen     = errors.New("dependency circuit open")
	errUpstream = errors.New("dependency operation failed")
)

func New(name string, p Policy, observer telemetry.Observer) *Gate {
	g := &Gate{name: name, timeout: p.Timeout, observer: observer}
	if p.MaxInFlight > 0 {
		g.slots = make(chan struct{}, p.MaxInFlight)
	}
	if p.Failures > 0 {
		g.breaker = gobreaker.NewTwoStepCircuitBreaker[struct{}](gobreaker.Settings{
			Name: name, MaxRequests: 1, Timeout: p.OpenFor,
			ReadyToTrip: func(c gobreaker.Counts) bool { return c.ConsecutiveFailures >= p.Failures },
			// A caller leaving, including one in half-open state, says nothing about upstream health.
			IsExcluded: func(err error) bool { return err == context.Canceled },
		})
	}
	return g
}

func (g *Gate) Begin(parent context.Context) (context.Context, func(bool), error) {
	enforce := g.slots != nil || g.breaker != nil || g.timeout != 0
	if !enforce && g.observer == nil {
		return parent, ignore, nil
	}
	var start time.Time
	if g.observer != nil {
		start = time.Now()
	}
	if err := parent.Err(); err != nil && enforce {
		g.record(parent, start, contextOutcome(err))
		return parent, nil, err
	}
	if g.slots != nil {
		select {
		case g.slots <- struct{}{}:
		default:
			g.record(parent, start, "limited")
			return parent, nil, errLimited
		}
	}
	var report func(error)
	if g.breaker != nil {
		var err error
		report, err = g.breaker.Allow()
		if err != nil {
			g.release()
			g.record(parent, start, "open")
			return parent, nil, errOpen
		}
	}
	ctx := parent
	var cancel context.CancelFunc
	var budget error
	if g.timeout > 0 {
		// Each attempt has a distinct cause, including when an upstream caller
		// cancels with a custom cause after this channel's budget has already expired.
		budget = fmt.Errorf("dependency timeout: %w", context.DeadlineExceeded)
		ctx, cancel = context.WithTimeoutCause(parent, g.timeout, budget)
	}
	var finished atomic.Bool
	return ctx, func(failed bool) {
		if !finished.CompareAndSwap(false, true) {
			return
		}
		outcome := "ok"
		var verdict error
		switch {
		case failed && budget != nil && context.Cause(ctx) == budget:
			outcome, verdict = "timeout", errUpstream
		case parent.Err() != nil:
			outcome, verdict = contextOutcome(parent.Err()), context.Canceled
		case failed:
			outcome, verdict = "failed", errUpstream
		}
		if cancel != nil {
			cancel()
		}
		if report != nil {
			report(verdict)
		}
		g.release()
		g.record(parent, start, outcome)
	}, nil
}

func ignore(bool) {}

func contextOutcome(err error) string {
	if err == context.DeadlineExceeded {
		return "timeout"
	}
	return "canceled"
}

func (g *Gate) release() {
	if g.slots != nil {
		<-g.slots
	}
}

func (g *Gate) record(ctx context.Context, start time.Time, outcome string) {
	if g.observer != nil {
		g.observer.Record(ctx, telemetry.Sample{Signal: "dependency.gate", Operation: g.name, Outcome: outcome, Duration: time.Since(start)})
	}
}
