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
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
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

// ScheduleLister is an optional QueueStore facet used to prime in-memory nextDueAt timestamps
// once on startup so idle interval schedules do not poll the datastore every tick.
type ScheduleLister interface {
	ListSchedules(ctx context.Context) ([]jobs.ScheduleRecord, error)
}

// ScheduleRegistrar is an optional QueueStore facet used to seed missing schedule metadata rows
// on fresh databases so ListSchedules and TriggerSchedule work immediately after boot.
type ScheduleRegistrar interface {
	RegisterMissingSchedules(ctx context.Context, specs []jobs.ScheduleSpec, nextRuns []time.Time, now time.Time) error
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
	Broker        realtime.Broker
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
	wakeCh      chan struct{}
	unsubWake   func()
	unsubCancel func()

	mu           sync.Mutex
	started      bool
	stopping     bool
	cancels      []context.CancelFunc
	activeCancel map[string]context.CancelCauseFunc
	remaining    atomic.Int32
	drained      chan struct{}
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
		observer:     observer,
		wakeCh:       make(chan struct{}, 1),
		activeCancel: make(map[string]context.CancelCauseFunc),
		drained:      make(chan struct{}),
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
		if p.cfg.Broker != nil {
			unsub, subErr := p.cfg.Broker.Subscribe(context.Background(), "jobs:wake:"+p.cfg.Queue, func(context.Context, []byte) {
				p.signalWake()
			})
			if subErr == nil {
				p.mu.Lock()
				p.unsubWake = unsub
				p.mu.Unlock()
			}
			unsubC, subCErr := p.cfg.Broker.Subscribe(context.Background(), "jobs:cancel:"+p.cfg.Queue, func(_ context.Context, payload []byte) {
				p.cancelActiveJob(string(payload))
			})
			if subCErr == nil {
				p.mu.Lock()
				p.unsubCancel = unsubC
				p.mu.Unlock()
			}
		}
		if err := launch(p.cfg.Queue+"-dispatcher", p.dispatcherLoop); err != nil {
			launchErr = err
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
	unsub := p.unsubWake
	p.unsubWake = nil
	unsubC := p.unsubCancel
	p.unsubCancel = nil
	p.mu.Unlock()
	if unsub != nil {
		unsub()
	}
	if unsubC != nil {
		unsubC()
	}
	for _, cancel := range cancels {
		cancel()
	}
	return started
}

func (p *pool) cancelActiveJob(jobID string) {
	if jobID == "" {
		return
	}
	p.mu.Lock()
	cancel := p.activeCancel[jobID]
	p.mu.Unlock()
	if cancel != nil {
		cancel(errLeaseLost)
	}
}

func (p *pool) signalWake() {
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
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

func (p *pool) idleBackoffCap() time.Duration {
	if p.cfg.PollInterval < 500*time.Millisecond {
		// Preserve tight polling cadence for short-interval unit tests.
		return min(p.cfg.PollInterval*4, 200*time.Millisecond)
	}
	return max(30*time.Second, p.cfg.PollInterval)
}

func (p *pool) waitOrWake(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.wakeCh:
		return nil
	default:
	}
	if p.waiter == nil {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.wakeCh:
			return nil
		case <-timer.C:
			return nil
		}
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	var wakeWG sync.WaitGroup
	wakeWG.Add(1)
	go func() {
		defer wakeWG.Done()
		select {
		case <-p.wakeCh:
			cancel()
		case <-done:
		case <-ctx.Done():
		}
	}()
	_ = clock.Wait(waitCtx, p.waiter, d)
	close(done)
	wakeWG.Wait()
	return ctx.Err()
}

// dispatcherLoop runs a single queue coordinator that claims jobs only when a worker
// slot is free, backs off exponentially while idle, and wakes immediately on Enqueue notices.
func (p *pool) dispatcherLoop(ctx context.Context) {
	sem := make(chan struct{}, p.cfg.Concurrency)
	var workersWG sync.WaitGroup
	defer workersWG.Wait()

	backoff := p.cfg.PollInterval
	maxBackoff := p.idleBackoffCap()

	for ctx.Err() == nil {
		// Reserve a worker slot before issuing a datastore Claim RTT.
		select {
		case <-ctx.Done():
			return
		case sem <- struct{}{}:
		}

		claimCtx, cancel := context.WithTimeout(ctx, p.cfg.ClaimTimeout)
		claim, found, err := p.store.Claim(claimCtx, p.cfg.Queue, p.cfg.DefaultLease, p.kindLeases)
		cancel()
		if err != nil {
			<-sem
			if ctx.Err() != nil {
				return
			}
			p.logWarn("job claim failed", "queue", p.cfg.Queue, "error", err)
			if waitErr := p.waitOrWake(ctx, backoff); waitErr != nil {
				return
			}
			backoff = min(backoff*2, maxBackoff)
			continue
		}
		if !found {
			<-sem
			if waitErr := p.waitOrWake(ctx, backoff); waitErr != nil {
				return
			}
			backoff = min(backoff*2, maxBackoff)
			continue
		}

		// Queue is active: reset backoff immediately and execute concurrently up to Concurrency.
		backoff = p.cfg.PollInterval
		workersWG.Add(1)
		go func(c queue.ClaimedJob) {
			defer workersWG.Done()
			defer func() {
				<-sem
				// Wake dispatcher in case slots were saturated and more work is waiting.
				p.signalWake()
			}()
			p.executeClaim(ctx, c)
		}(claim)
	}
}

func (p *pool) scheduleLoop(ctx context.Context) {
	nextDue := make([]time.Time, len(p.schedules))
	startNow := clock.Now(p.clock).UTC()

	// Prime persisted nextRunAt timestamps once at startup (1 RTT total) so idle
	// interval schedules do not issue repeated EnsureScheduleDue + duplicate-key writes.
	persisted := map[string]time.Time{}
	if lister, ok := p.store.(ScheduleLister); ok {
		listCtx, cancel := context.WithTimeout(ctx, p.cfg.ClaimTimeout)
		recs, err := lister.ListSchedules(listCtx)
		cancel()
		if err == nil {
			for _, rec := range recs {
				if !rec.NextRunAt.IsZero() {
					persisted[rec.ScheduleID] = rec.NextRunAt.UTC()
				}
			}
		}
	}

	var missingSpecs []jobs.ScheduleSpec
	var missingNextRuns []time.Time
	for i, entry := range p.schedules {
		if t, ok := persisted[entry.spec.ID]; ok {
			nextDue[i] = t
			continue
		}
		if entry.cron != nil {
			nextDue[i] = entry.cron.Next(startNow)
		} else if entry.spec.Interval >= time.Minute {
			// Short-interval schedules (< 1m, e.g. tests) run immediately; long housekeeping
			// intervals (>= 1m) wait briefly after cold boot so startup stays quiet.
			nextDue[i] = startNow.Add(min(entry.spec.Interval, 2*time.Minute))
		} else {
			nextDue[i] = startNow
		}
		if nextDue[i].After(startNow) {
			missingSpecs = append(missingSpecs, entry.spec)
			missingNextRuns = append(missingNextRuns, nextDue[i])
		}
	}
	if len(missingSpecs) > 0 {
		if reg, ok := p.store.(ScheduleRegistrar); ok {
			seedCtx, cancel := context.WithTimeout(ctx, p.cfg.ClaimTimeout)
			// Best-effort cold-boot schedule metadata seeding; schedules will still self-register on first run.
			_ = reg.RegisterMissingSchedules(seedCtx, missingSpecs, missingNextRuns, startNow)
			cancel()
		}
	}

	for ctx.Err() == nil {
		now := clock.Now(p.clock).UTC()
		earliestNext := now.Add(max(p.cfg.ScheduleTick, 30*time.Second))
		for i, entry := range p.schedules {
			if ctx.Err() != nil {
				return
			}
			if now.Before(nextDue[i]) {
				if nextDue[i].Before(earliestNext) {
					earliestNext = nextDue[i]
				}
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
				retryAt := now.Add(max(p.cfg.ScheduleTick, 5*time.Second))
				nextDue[i] = retryAt
				if retryAt.Before(earliestNext) {
					earliestNext = retryAt
				}
				continue
			}
			if entry.cron != nil {
				nextDue[i] = entry.cron.Next(now)
			} else if spec.Interval > 0 {
				nextDue[i] = now.Add(spec.Interval)
			} else {
				nextDue[i] = now.Add(p.cfg.ScheduleTick)
			}
			if nextDue[i].Before(earliestNext) {
				earliestNext = nextDue[i]
			}
			if triggered {
				p.signalWake()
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
		waitDur := earliestNext.Sub(clock.Now(p.clock).UTC())
		if p.waiter != nil {
			waitDur = p.cfg.ScheduleTick
		} else {
			if waitDur < p.cfg.ScheduleTick {
				waitDur = p.cfg.ScheduleTick
			}
			if waitDur > 30*time.Second {
				waitDur = 30 * time.Second
			}
		}
		if err := clock.Wait(ctx, p.waiter, waitDur); err != nil {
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

	var leaseLost atomic.Bool
	p.mu.Lock()
	p.activeCancel[claim.JobID] = func(cause error) {
		leaseLost.Store(true)
		cancelJob(cause)
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.activeCancel, claim.JobID)
		p.mu.Unlock()
	}()

	spanEnd := func(error) {}
	if p.observer != nil {
		jobCtx, spanEnd = p.observer.Start(jobCtx, "jobs."+claim.Queue+"."+claim.Kind)
	}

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
		JobID:      claim.JobID,
		Queue:      claim.Queue,
		Kind:       claim.Kind,
		Attempt:    claim.Attempt,
		Payload:    slices.Clone(claim.Payload),
		Checkpoint: slices.Clone(claim.Checkpoint),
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
		SaveCheckpoint: func(callCtx context.Context, value any) error {
			if callCtx == nil {
				callCtx = jobCtx
			}
			type checkpointWriter interface {
				SaveCheckpoint(ctx context.Context, jobID, leaseToken, checkpointJSON string) (bool, error)
			}
			cw, ok := p.store.(checkpointWriter)
			if !ok {
				return nil
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			okSaved, err := cw.SaveCheckpoint(callCtx, claim.JobID, claim.LeaseToken, string(raw))
			if err != nil {
				return err
			}
			if !okSaved {
				leaseLost.Store(true)
				cancelJob(errLeaseLost)
				return errLeaseLost
			}
			return nil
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
