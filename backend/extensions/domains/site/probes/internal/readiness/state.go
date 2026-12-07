package readiness

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

// Budget bounds each caller and each shared dependency check.
const Budget = 2 * time.Second

var errUnavailable = errors.New("readiness unavailable")
var errProbePanic = errors.New("readiness check panicked")

// Readiness belongs to a single registration. The host publishes its read-only
// view in Init; direct embedders can continue to use dependency-only readiness.
type Readiness struct {
	ping        func(context.Context) error
	requireHost bool
	observer    telemetry.Observer
	host        atomic.Pointer[func() bool]
	mu          sync.Mutex
	pending     *attempt
	work        chan *attempt
	stopped     chan struct{}
}

type attempt struct {
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	err       error
	waiters   int
	abandoned bool
}

func New(ping func(context.Context) error, requireHost bool, observer telemetry.Observer) *Readiness {
	return &Readiness{ping: ping, requireHost: requireHost, observer: observer, work: make(chan *attempt, 1), stopped: make(chan struct{})}
}

func (r *Readiness) Attach(hostReady func() bool) { r.host.Store(&hostReady) }

func (r *Readiness) Check(ctx context.Context) error {
	readyView := r.host.Load()
	if readyView == nil {
		return errUnavailable
	}
	var started time.Time
	if r.observer != nil {
		started = time.Now()
	}
	if r.requireHost && !(*readyView)() {
		r.record(ctx, started, "skipped_host_unready")
		return errUnavailable
	}
	err := r.dependencies(ctx)
	ready := (*readyView)() // The host may enter drain while the dependency runs.
	switch {
	case ready && err == nil:
		r.record(ctx, started, "both_ready")
	case ready:
		r.record(ctx, started, "host_only")
	case err == nil:
		r.record(ctx, started, "dependencies_only")
	default:
		r.record(ctx, started, "neither_ready")
	}
	if err == errProbePanic {
		panic(errProbePanic)
	}
	if r.requireHost && !ready {
		return errUnavailable
	}
	return err
}

func (r *Readiness) record(ctx context.Context, started time.Time, outcome string) {
	if r.observer != nil {
		r.observer.Record(ctx, telemetry.Sample{Signal: "readiness.compare", Operation: "check", Outcome: outcome, Duration: time.Since(started)})
	}
}

// The host supervises exactly one worker. A callback that ignores cancellation
// occupies that worker, while each HTTP caller can still leave on its own deadline.
func (r *Readiness) Run(hostCtx context.Context) error {
	defer close(r.stopped)
	for {
		select {
		case <-hostCtx.Done():
			return nil
		case f := <-r.work:
			stop := context.AfterFunc(hostCtx, f.cancel)
			err := errUnavailable
			if hostCtx.Err() == nil && f.ctx.Err() == nil {
				err = r.call(f.ctx)
			}
			stop()
			r.mu.Lock()
			if f.ctx.Err() != nil {
				err = f.ctx.Err()
			}
			f.err = err
			r.pending = nil
			close(f.done)
			f.cancel()
			r.mu.Unlock()
		}
	}
}

func (r *Readiness) call(ctx context.Context) (err error) {
	// The probe is contributed code. Its panic cannot terminate the worker or
	// expose the panic value to any caller.
	defer func() {
		if recover() != nil {
			err = errProbePanic
		}
	}()
	return r.ping(ctx)
}

func (r *Readiness) dependencies(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-r.stopped:
			return errUnavailable
		default:
		}
		r.mu.Lock()
		f := r.pending
		if f == nil {
			workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), Budget)
			f = &attempt{ctx: workCtx, cancel: cancel, done: make(chan struct{})}
			r.pending = f
			r.work <- f
		}
		retry := f.abandoned
		f.waiters++
		r.mu.Unlock()

		var err error
		select {
		case <-r.stopped:
			err = errUnavailable
		case <-ctx.Done():
			err = ctx.Err()
		case <-f.done:
			err = f.err
		}
		r.mu.Lock()
		f.waiters--
		if f.waiters == 0 && r.pending == f {
			f.abandoned = true
			f.cancel()
		}
		r.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !retry {
			return err
		}
	}
}
