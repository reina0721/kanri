package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/queue"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/robfig/cron/v3"
)

const (
	DefaultLease         = 30 * time.Second
	DefaultBaseBackoff   = 2 * time.Second
	DefaultMaxBackoff    = 5 * time.Minute
	DefaultClaimTimeout  = 5 * time.Second
	DefaultSettleTimeout = 5 * time.Second
)

var errLeaseLost = errors.New("job lease lost")

// QueueStore is the narrow persistence port required by background workers.
type QueueStore interface {
	Claim(ctx context.Context, targetQueue string, defaultLease time.Duration, kindLeases map[string]time.Duration) (queue.ClaimedJob, bool, error)
	ExtendLease(ctx context.Context, jobID, leaseToken string, leaseDur time.Duration, progressPct int, stage string) (bool, error)
	Complete(ctx context.Context, jobID, leaseToken string) (bool, error)
	Fail(ctx context.Context, jobID, leaseToken, errMsg string, backoff time.Duration, maxAttempts int) (bool, error)
	ReleaseLease(ctx context.Context, jobID, leaseToken string) (bool, error)
	EnsureScheduleDue(ctx context.Context, spec jobs.ScheduleSpec, now time.Time) (string, bool, error)
}

// Options configures a worker pool host unit.
type Options struct {
	UnitID        string
	Queue         string
	Enabled       bool
	Concurrency   int
	PollInterval  time.Duration
	DefaultLease  time.Duration
	BaseBackoff   time.Duration
	MaxBackoff    time.Duration
	ClaimTimeout  time.Duration
	SettleTimeout time.Duration
	ScheduleTick  time.Duration
}

type compiledSchedule struct {
	spec jobs.ScheduleSpec
	cron cron.Schedule
}

type pool struct {
	cfg        Options
	store      QueueStore
	handlers   map[string]jobs.HandlerSpec
	kindLeases map[string]time.Duration
	schedules  []compiledSchedule
	clock      clock.Source
	waiter     clock.Waiter
	logger     *slog.Logger
	observer   telemetry.Observer

	mu        sync.Mutex
	started   bool
	stopping  bool
	cancels   []context.CancelFunc
	remaining atomic.Int32
	drained   chan struct{}
}

// Unit constructs a host.Unit supervising worker goroutines and optional schedule ticking.
func Unit(
	opts Options,
	store QueueStore,
	handlers *Handlers,
	schedules *Schedules,
	clk clock.Source,
	logger *slog.Logger,
	observer telemetry.Observer,
) (host.Unit, error) {
	if store == nil {
		return host.Unit{}, errors.New("jobs worker requires queue store")
	}
	if opts.UnitID == "" || opts.Queue == "" {
		return host.Unit{}, errors.New("jobs worker requires unit ID and queue")
	}
	if opts.DefaultLease <= 0 {
		opts.DefaultLease = DefaultLease
	}
	if opts.BaseBackoff <= 0 {
		opts.BaseBackoff = DefaultBaseBackoff
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = DefaultMaxBackoff
	}
	if opts.MaxBackoff < opts.BaseBackoff {
		opts.MaxBackoff = opts.BaseBackoff
	}
	if opts.ClaimTimeout <= 0 {
		opts.ClaimTimeout = DefaultClaimTimeout
	}
	if opts.SettleTimeout <= 0 {
		opts.SettleTimeout = DefaultSettleTimeout
	}
	if opts.Enabled {
		if opts.Concurrency < 1 {
			return host.Unit{}, errors.New("jobs worker concurrency must be at least 1")
		}
		if opts.PollInterval < time.Millisecond {
			return host.Unit{}, errors.New("jobs worker poll interval must be at least 1ms")
		}
	}

	sealedHandlers := handlers.SealForQueue(opts.Queue)
	kindLeases := make(map[string]time.Duration, len(sealedHandlers))
	for kind, spec := range sealedHandlers {
		lease := spec.Lease
		if lease <= 0 {
			lease = opts.DefaultLease
		}
		kindLeases[kind] = lease
	}
	sealedSchedules := schedules.Seal()
	compiledSchedules := make([]compiledSchedule, 0, len(sealedSchedules))
	for _, s := range sealedSchedules {
		if s.Queue == "" {
			s.Queue = opts.Queue
		}
		var parsed cron.Schedule
		if s.CronExpr != "" {
			var err error
			parsed, err = cron.ParseStandard(s.CronExpr)
			if err != nil {
				return host.Unit{}, fmt.Errorf("invalid cron schedule %q: %w", s.ID, err)
			}
		}
		compiledSchedules = append(compiledSchedules, compiledSchedule{spec: s, cron: parsed})
	}

	if opts.ScheduleTick <= 0 && len(compiledSchedules) > 0 {
		tick := opts.PollInterval
		for _, entry := range compiledSchedules {
			if entry.cron == nil && entry.spec.Interval > 0 && entry.spec.Interval < tick {
				tick = entry.spec.Interval
			}
		}
		if tick < time.Millisecond {
			tick = time.Millisecond
		}
		opts.ScheduleTick = tick
	}

	var waiter clock.Waiter
	if clk != nil {
		waiter, _ = clk.(clock.Waiter)
	}

	p := &pool{
		cfg:        opts,
		store:      store,
		handlers:   sealedHandlers,
		kindLeases: kindLeases,
		schedules:  compiledSchedules,
		clock:      clk,
		waiter:     waiter,
		logger:     logger,
		observer:   observer,
		drained:    make(chan struct{}),
	}

	return host.Unit{
		ID:      opts.UnitID,
		Start:   p.start,
		Quiesce: p.quiesce,
	}, nil
}

func (p *pool) start(_ context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
	p.mu.Lock()
	if p.stopping || p.started {
		p.mu.Unlock()
		return errors.New("jobs worker already started or stopped")
	}
	if !p.cfg.Enabled {
		p.mu.Unlock()
		return nil
	}
	if err := resources.Defer("jobs-"+p.cfg.Queue+"-drain", p.quiesce); err != nil {
		p.mu.Unlock()
		return err
	}
	p.started = true
	// Sentinel prevents p.drained from closing until all launches finish.
	p.remaining.Store(1)
	p.mu.Unlock()

	launch := func(name string, loop func(context.Context)) error {
		p.remaining.Add(1)
		err := tasks.Go(name, false, func(taskCtx context.Context) error {
			ctx, cancel := p.attachCancel(taskCtx)
			func() {
				defer func() {
					if p.remaining.Add(-1) == 0 {
						close(p.drained)
					}
				}()
				defer cancel()
				loop(ctx)
			}()
			// Quiesce drains before host cancels taskCtx; stay parked until teardown.
			<-taskCtx.Done()
			return nil
		})
		if err != nil {
			p.remaining.Add(-1)
			return err
		}
		return nil
	}

	var launchErr error
	if len(p.handlers) > 0 {
		for i := range p.cfg.Concurrency {
			if err := launch(fmt.Sprintf("%s-worker-%d", p.cfg.Queue, i), p.workerLoop); err != nil {
				launchErr = err
				break
			}
		}
	}
	if launchErr == nil && len(p.schedules) > 0 {
		if err := launch(p.cfg.Queue+"-scheduler", p.scheduleLoop); err != nil {
			launchErr = err
		}
	}

	if launchErr != nil {
		p.stopAll()
	}
	if p.remaining.Add(-1) == 0 {
		close(p.drained)
	}
	return launchErr
}

func (p *pool) attachCancel(taskCtx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(taskCtx)
	p.mu.Lock()
	if p.stopping {
		p.mu.Unlock()
		cancel()
		return ctx, cancel
	}
	p.cancels = append(p.cancels, cancel)
	p.mu.Unlock()
	return ctx, cancel
}

func (p *pool) stopAll() bool {
	p.mu.Lock()
	p.stopping = true
	cancels := p.cancels
	p.cancels = nil
	started := p.started
	p.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return started
}

func (p *pool) isStopping() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopping
}

func (p *pool) quiesce(ctx context.Context) error {
	if !p.stopAll() {
		return nil
	}
	select {
	case <-p.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pool) workerLoop(ctx context.Context) {
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, p.cfg.ClaimTimeout)
		claim, found, err := p.store.Claim(claimCtx, p.cfg.Queue, p.cfg.DefaultLease, p.kindLeases)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			p.logWarn("job claim failed", "queue", p.cfg.Queue, "error", err)
			if waitErr := clock.Wait(ctx, p.waiter, p.cfg.PollInterval); waitErr != nil {
				return
			}
			continue
		}
		if !found {
			if waitErr := clock.Wait(ctx, p.waiter, p.cfg.PollInterval); waitErr != nil {
				return
			}
			continue
		}
		p.executeClaim(ctx, claim)
	}
}

func (p *pool) scheduleLoop(ctx context.Context) {
	nextCron := make([]time.Time, len(p.schedules))
	startNow := clock.Now(p.clock).UTC()
	for i, entry := range p.schedules {
		if entry.cron != nil {
			nextCron[i] = entry.cron.Next(startNow)
		}
	}
	for ctx.Err() == nil {
		now := clock.Now(p.clock).UTC()
		for i, entry := range p.schedules {
			if ctx.Err() != nil {
				return
			}
			if entry.cron != nil && now.Before(nextCron[i]) {
				continue
			}
			callCtx, cancel := context.WithTimeout(ctx, p.cfg.ClaimTimeout)
			spec := entry.spec
			if spec.IntervalProvider != nil {
				if dynamicInterval := spec.IntervalProvider(callCtx); dynamicInterval >= time.Millisecond {
					spec.Interval = dynamicInterval
				}
			}
			jobID, triggered, err := p.store.EnsureScheduleDue(callCtx, spec, now)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				p.logWarn("schedule trigger failed", "scheduleId", entry.spec.ID, "kind", entry.spec.Kind, "error", err)
				continue
			}
			if entry.cron != nil {
				nextCron[i] = entry.cron.Next(now)
			}
			if triggered {
				p.logDebug("scheduled job enqueued", "scheduleId", entry.spec.ID, "jobId", jobID, "kind", entry.spec.Kind)
				if p.observer != nil {
					p.observer.Record(context.Background(), telemetry.Sample{
						Signal:    "jobs",
						Operation: "schedule." + entry.spec.ID,
						Outcome:   "triggered",
					})
				}
			}
		}
		if err := clock.Wait(ctx, p.waiter, p.cfg.ScheduleTick); err != nil {
			return
		}
	}
}

func (p *pool) executeClaim(workerCtx context.Context, claim queue.ClaimedJob) {
	spec, ok := p.handlers[claim.Kind]
	if !ok {
		settleCtx, cancel := context.WithTimeout(context.Background(), p.cfg.SettleTimeout)
		defer cancel()
		if _, err := p.store.Fail(settleCtx, claim.JobID, claim.LeaseToken, "no registered handler for job kind", 0, 1); err != nil {
			p.logWarn("job settlement failed for unknown kind", "jobId", claim.JobID, "kind", claim.Kind, "error", err)
		}
		return
	}

	lease := spec.Lease
	if lease <= 0 {
		lease = p.cfg.DefaultLease
	}
	hbInterval := max(lease/3, time.Millisecond)

	startTime := clock.Now(p.clock)
	if p.observer != nil {
		p.observer.Active(context.Background(), "jobs."+claim.Queue, 1)
		defer p.observer.Active(context.Background(), "jobs."+claim.Queue, -1)
	}

	jobCtx, cancelJob := context.WithCancelCause(workerCtx)
	defer cancelJob(nil)

	spanEnd := func(error) {}
	if p.observer != nil {
		jobCtx, spanEnd = p.observer.Start(jobCtx, "jobs."+claim.Queue+"."+claim.Kind)
	}

	var leaseLost atomic.Bool
	hbCtx, stopHB := context.WithCancel(workerCtx)
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		for {
			if err := clock.Wait(hbCtx, p.waiter, hbInterval); err != nil {
				return
			}
			extCtx, extCancel := context.WithTimeout(hbCtx, min(p.cfg.SettleTimeout, lease))
			extended, err := p.store.ExtendLease(extCtx, claim.JobID, claim.LeaseToken, lease, -1, "")
			extCancel()
			if err != nil {
				if hbCtx.Err() != nil {
					return
				}
				p.logWarn("job lease heartbeat failed", "jobId", claim.JobID, "kind", claim.Kind, "error", err)
				continue
			}
			if !extended {
				leaseLost.Store(true)
				cancelJob(errLeaseLost)
				return
			}
		}
	}()

	jctx := jobs.JobContext{
		JobID:   claim.JobID,
		Queue:   claim.Queue,
		Kind:    claim.Kind,
		Attempt: claim.Attempt,
		Payload: slices.Clone(claim.Payload),
		Heartbeat: func(callCtx context.Context, progressPct int, stage string) error {
			if callCtx == nil {
				callCtx = jobCtx
			}
			extended, err := p.store.ExtendLease(callCtx, claim.JobID, claim.LeaseToken, lease, progressPct, stage)
			if err != nil {
				return err
			}
			if !extended {
				leaseLost.Store(true)
				cancelJob(errLeaseLost)
				return errLeaseLost
			}
			return nil
		},
		SetResult: func(callCtx context.Context, value any) error {
			if callCtx == nil {
				callCtx = jobCtx
			}
			type resultWriter interface {
				SetResult(ctx context.Context, jobID, leaseToken, resultJSON string) (bool, error)
			}
			rw, ok := p.store.(resultWriter)
			if !ok {
				return nil
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			_, err = rw.SetResult(callCtx, claim.JobID, claim.LeaseToken, string(raw))
			return err
		},
	}

	handlerErr := invokeHandler(jobCtx, spec.Handle, jctx)

	// Stop and await the background heartbeat goroutine before any terminal write.
	stopHB()
	hbWG.Wait()
	spanEnd(handlerErr)

	outcome := p.settle(workerCtx, claim, handlerErr, leaseLost.Load())
	if p.observer != nil {
		p.observer.Record(context.Background(), telemetry.Sample{
			Signal:    "jobs",
			Operation: claim.Queue + "." + claim.Kind,
			Outcome:   outcome,
			Duration:  max(clock.Now(p.clock).Sub(startTime), time.Duration(0)),
		})
	}
}

func invokeHandler(ctx context.Context, fn func(context.Context, jobs.JobContext) error, jctx jobs.JobContext) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("job handler panic (%T)", recovered)
		}
	}()
	return fn(ctx, jctx)
}

func (p *pool) settle(workerCtx context.Context, claim queue.ClaimedJob, handlerErr error, lost bool) string {
	if lost {
		return "lease_lost"
	}
	settleCtx, cancel := context.WithTimeout(context.Background(), p.cfg.SettleTimeout)
	defer cancel()

	if handlerErr == nil {
		if _, err := p.store.Complete(settleCtx, claim.JobID, claim.LeaseToken); err != nil {
			p.logWarn("job completion settlement failed", "jobId", claim.JobID, "kind", claim.Kind, "error", err)
			return "settle_error"
		}
		return "succeeded"
	}

	if p.isStopping() || workerCtx.Err() != nil {
		if _, err := p.store.ReleaseLease(settleCtx, claim.JobID, claim.LeaseToken); err != nil {
			p.logWarn("job lease release failed during quiesce", "jobId", claim.JobID, "kind", claim.Kind, "error", err)
			return "settle_error"
		}
		return "released"
	}

	delay := p.backoff(claim.Attempt)
	if _, err := p.store.Fail(settleCtx, claim.JobID, claim.LeaseToken, handlerErr.Error(), delay, claim.MaxAttempts); err != nil {
		p.logWarn("job failure settlement failed", "jobId", claim.JobID, "kind", claim.Kind, "error", err)
		return "settle_error"
	}
	if claim.Attempt >= claim.MaxAttempts {
		return "manual"
	}
	return "retry"
}

func (p *pool) backoff(attempt int) time.Duration {
	delay := min(p.cfg.BaseBackoff, p.cfg.MaxBackoff)
	for i := 1; i < attempt && delay < p.cfg.MaxBackoff; i++ {
		if delay > p.cfg.MaxBackoff/2 {
			return p.cfg.MaxBackoff
		}
		delay *= 2
	}
	return delay
}

func (p *pool) logWarn(msg string, args ...any) {
	if p.logger != nil {
		p.logger.Warn(msg, args...)
	}
}

func (p *pool) logDebug(msg string, args ...any) {
	if p.logger != nil {
		p.logger.Debug(msg, args...)
	}
}
