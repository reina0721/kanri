package worker_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/queue"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/store"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/worker"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type testHandle struct{ ds datastore.Store }

func (h testHandle) OwnerID() string                 { return store.OwnerID }
func (h testHandle) StoreID() string                 { return h.ds.ID() }
func (h testHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h testHandle) OnSwitch(func()) func()          { return func() {} }

func TestLoadSettingsDefaultsAndValidation(t *testing.T) {
	ctx := t.Context()

	gen, err := worker.LoadGeneralSettings(ctx, config.Values{})
	if err != nil {
		t.Fatalf("default general settings: %v", err)
	}
	if !gen.Enabled || gen.Concurrency != 4 || gen.PollInterval != 2*time.Second {
		t.Fatalf("unexpected default general settings: %+v", gen)
	}

	gen, err = worker.LoadGeneralSettings(ctx, config.Values{
		"JOBS_GENERAL_WORKER_ENABLED": "false",
		"JOBS_GENERAL_CONCURRENCY":    "8",
		"JOBS_GENERAL_POLL_INTERVAL":  "250ms",
	})
	if err != nil {
		t.Fatalf("custom general settings: %v", err)
	}
	if gen.Enabled || gen.Concurrency != 8 || gen.PollInterval != 250*time.Millisecond {
		t.Fatalf("unexpected custom general settings: %+v", gen)
	}

	for _, tc := range []struct {
		key, val string
	}{
		{"JOBS_GENERAL_WORKER_ENABLED", "maybe"},
		{"JOBS_GENERAL_CONCURRENCY", "0"},
		{"JOBS_GENERAL_CONCURRENCY", "999"},
		{"JOBS_GENERAL_POLL_INTERVAL", "bad"},
		{"JOBS_GENERAL_POLL_INTERVAL", "500us"},
	} {
		_, err := worker.LoadGeneralSettings(ctx, config.Values{tc.key: tc.val})
		var fe *config.FieldError
		if !errors.As(err, &fe) || fe.Field != tc.key {
			t.Errorf("%s=%q -> err=%v, want FieldError(%s)", tc.key, tc.val, err, tc.key)
		}
	}

	media, err := worker.LoadMediaSettings(ctx, config.Values{})
	if err != nil {
		t.Fatalf("default media settings: %v", err)
	}
	if media.Concurrency != 2 || media.PollInterval != 2*time.Second {
		t.Fatalf("unexpected default media settings: %+v", media)
	}

	for _, tc := range []struct {
		key, val string
	}{
		{"JOBS_MEDIA_CONCURRENCY", "-1"},
		{"JOBS_MEDIA_CONCURRENCY", "100"},
		{"JOBS_MEDIA_POLL_INTERVAL", "0s"},
	} {
		_, err := worker.LoadMediaSettings(ctx, config.Values{tc.key: tc.val})
		var fe *config.FieldError
		if !errors.As(err, &fe) || fe.Field != tc.key {
			t.Errorf("%s=%q -> err=%v, want FieldError(%s)", tc.key, tc.val, err, tc.key)
		}
	}
}

func TestHandlersAndSchedulesRegistries(t *testing.T) {
	noop := func(context.Context, jobs.JobContext) error { return nil }
	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{ID: "h1", Queue: jobs.QueueGeneral, Kind: "k1", Handle: noop}); err != nil {
		t.Fatalf("add h1: %v", err)
	}
	if err := h.AddHandler(jobs.HandlerSpec{ID: "h2", Queue: jobs.QueueMedia, Kind: "k1", Handle: noop}); err != nil {
		t.Fatalf("add h2 on media queue: %v", err)
	}
	if err := h.AddHandler(jobs.HandlerSpec{ID: "h1", Queue: jobs.QueueGeneral, Kind: "k2", Handle: noop}); err == nil {
		t.Fatal("expected duplicate handler ID rejection")
	}
	if err := h.AddHandler(jobs.HandlerSpec{ID: "h3", Queue: jobs.QueueGeneral, Kind: "k1", Handle: noop}); err == nil {
		t.Fatal("expected duplicate (queue, kind) rejection")
	}
	if h.HandlerID(jobs.HandlerSpec{ID: "h1"}) != "h1" {
		t.Fatal("unexpected HandlerID")
	}
	general := h.SealForQueue(jobs.QueueGeneral)
	if len(general) != 1 || general["k1"].ID != "h1" {
		t.Fatalf("unexpected sealed general handlers: %+v", general)
	}
	if err := h.AddHandler(jobs.HandlerSpec{ID: "late", Queue: jobs.QueueGeneral, Kind: "k3", Handle: noop}); err == nil {
		t.Fatal("expected post-seal handler addition to fail")
	}

	s := worker.NewSchedules()
	if err := s.AddSchedule(jobs.ScheduleSpec{ID: "s2", Queue: jobs.QueueGeneral, Kind: "k2", Interval: time.Minute}); err != nil {
		t.Fatalf("add s2: %v", err)
	}
	if err := s.AddSchedule(jobs.ScheduleSpec{ID: "s1", Queue: jobs.QueueGeneral, Kind: "k1", Interval: time.Second}); err != nil {
		t.Fatalf("add s1: %v", err)
	}
	if err := s.AddSchedule(jobs.ScheduleSpec{ID: "s1", Queue: jobs.QueueGeneral, Kind: "k3", Interval: time.Second}); err == nil {
		t.Fatal("expected duplicate schedule ID rejection")
	}
	if s.ScheduleID(jobs.ScheduleSpec{ID: "s1"}) != "s1" {
		t.Fatal("unexpected ScheduleID")
	}
	sealed := s.Seal()
	if len(sealed) != 2 || sealed[0].ID != "s1" || sealed[1].ID != "s2" {
		t.Fatalf("unexpected sealed schedules order: %+v", sealed)
	}
	if err := s.AddSchedule(jobs.ScheduleSpec{ID: "late", Queue: jobs.QueueGeneral, Kind: "k4", Interval: time.Second}); err == nil {
		t.Fatal("expected post-seal schedule addition to fail")
	}
}

type fakeStore struct {
	mu           sync.Mutex
	claims       []queue.ClaimedJob
	claimCalls   int
	extendCalls  int
	activeExtend atomic.Int32
	extendRace   atomic.Bool
	completed    []string
	failed       []struct {
		id      string
		errMsg  string
		backoff time.Duration
	}
	released    []string
	onExtend    func()
	onComplete  func()
	onFail      func()
	onRelease   func()
	scheduleHit func(spec jobs.ScheduleSpec)
}

func (f *fakeStore) Claim(_ context.Context, _ string, _ time.Duration, _ map[string]time.Duration) (queue.ClaimedJob, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimCalls++
	if len(f.claims) == 0 {
		return queue.ClaimedJob{}, false, nil
	}
	c := f.claims[0]
	f.claims = f.claims[1:]
	return c, true, nil
}

func (f *fakeStore) ExtendLease(_ context.Context, _, _ string, _ time.Duration, _ int, _ string) (bool, error) {
	f.activeExtend.Add(1)
	defer f.activeExtend.Add(-1)
	f.mu.Lock()
	f.extendCalls++
	cb := f.onExtend
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true, nil
}

func (f *fakeStore) Complete(_ context.Context, jobID, _ string) (bool, error) {
	if f.activeExtend.Load() != 0 {
		f.extendRace.Store(true)
	}
	f.mu.Lock()
	f.completed = append(f.completed, jobID)
	cb := f.onComplete
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true, nil
}

func (f *fakeStore) Fail(_ context.Context, jobID, _, errMsg string, backoff time.Duration, _ int) (bool, error) {
	if f.activeExtend.Load() != 0 {
		f.extendRace.Store(true)
	}
	f.mu.Lock()
	f.failed = append(f.failed, struct {
		id      string
		errMsg  string
		backoff time.Duration
	}{jobID, errMsg, backoff})
	cb := f.onFail
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true, nil
}

func (f *fakeStore) ReleaseLease(_ context.Context, jobID, _ string) (bool, error) {
	if f.activeExtend.Load() != 0 {
		f.extendRace.Store(true)
	}
	f.mu.Lock()
	f.released = append(f.released, jobID)
	cb := f.onRelease
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true, nil
}

func (f *fakeStore) EnsureScheduleDue(_ context.Context, spec jobs.ScheduleSpec, _ time.Time) (string, bool, error) {
	f.mu.Lock()
	cb := f.scheduleHit
	f.mu.Unlock()
	if cb != nil {
		cb(spec)
	}
	return "sched-job", true, nil
}

func TestWorkerDisabledDoesNotPoll(t *testing.T) {
	fs := &fakeStore{}
	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "h", Queue: jobs.QueueGeneral, Kind: "k",
		Handle: func(context.Context, jobs.JobContext) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.general-worker",
		Queue:        jobs.QueueGeneral,
		Enabled:      false,
		Concurrency:  2,
		PollInterval: 5 * time.Millisecond,
	}, fs, h, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{u}}, host.Options{ShutdownTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	calls := fs.claimCalls
	fs.mu.Unlock()
	if calls != 0 {
		t.Fatalf("disabled worker called Claim %d times", calls)
	}
}

func TestWorkerHeartbeatAwaitedBeforeCompleteAndPanicRecovered(t *testing.T) {
	hbSeen := make(chan struct{})
	var hbOnce sync.Once
	completedCh := make(chan struct{}, 1)
	failedCh := make(chan struct{}, 1)

	fs := &fakeStore{
		claims: []queue.ClaimedJob{
			{JobID: "j-ok", Queue: jobs.QueueMedia, Kind: "long", Attempt: 1, MaxAttempts: 3, LeaseToken: "tok1"},
			{JobID: "j-panic", Queue: jobs.QueueMedia, Kind: "panic", Attempt: 2, MaxAttempts: 3, LeaseToken: "tok2"},
		},
		onExtend: func() {
			hbOnce.Do(func() { close(hbSeen) })
		},
		onComplete: func() { completedCh <- struct{}{} },
		onFail:     func() { failedCh <- struct{}{} },
	}

	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "h-long", Queue: jobs.QueueMedia, Kind: "long", Lease: 30 * time.Millisecond,
		Handle: func(ctx context.Context, _ jobs.JobContext) error {
			select {
			case <-hbSeen:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "h-panic", Queue: jobs.QueueMedia, Kind: "panic", Lease: 30 * time.Millisecond,
		Handle: func(context.Context, jobs.JobContext) error {
			panic("boom")
		},
	}); err != nil {
		t.Fatal(err)
	}

	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.media-worker",
		Queue:        jobs.QueueMedia,
		Enabled:      true,
		Concurrency:  1,
		PollInterval: 5 * time.Millisecond,
		BaseBackoff:  100 * time.Millisecond,
		MaxBackoff:   time.Second,
	}, fs, h, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	app, err := host.New(host.Plan{Units: []host.Unit{u}}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()

	waitCh := func(ch <-chan struct{}, label string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}
	waitCh(completedCh, "j-ok completion")
	waitCh(failedCh, "j-panic failure settlement")

	if fs.extendRace.Load() {
		t.Fatal("heartbeat ExtendLease raced concurrently with terminal settlement")
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.completed) != 1 || fs.completed[0] != "j-ok" {
		t.Fatalf("unexpected completed: %v", fs.completed)
	}
	if len(fs.failed) != 1 || fs.failed[0].id != "j-panic" || fs.failed[0].backoff != 200*time.Millisecond {
		t.Fatalf("unexpected failed settlement: %+v", fs.failed)
	}
}

func TestWorkerQuiesceCancelsActiveJobAndReleasesLease(t *testing.T) {
	entered := make(chan struct{})
	releaseHandler := make(chan struct{})
	releasedCh := make(chan struct{}, 1)

	fs := &fakeStore{
		claims: []queue.ClaimedJob{
			{JobID: "j-drain", Queue: jobs.QueueGeneral, Kind: "slow", Attempt: 1, MaxAttempts: 3, LeaseToken: "tok1"},
		},
		onRelease: func() { releasedCh <- struct{}{} },
	}
	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "h-slow", Queue: jobs.QueueGeneral, Kind: "slow", Lease: time.Second,
		Handle: func(ctx context.Context, _ jobs.JobContext) error {
			close(entered)
			<-ctx.Done()
			<-releaseHandler
			return ctx.Err()
		},
	}); err != nil {
		t.Fatal(err)
	}

	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.general-worker",
		Queue:        jobs.QueueGeneral,
		Enabled:      true,
		Concurrency:  1,
		PollInterval: 5 * time.Millisecond,
	}, fs, h, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{u}}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("handler never started")
	}

	// Negative control: while handler ignores cancellation, Quiesce must time out
	// instead of returning prematurely before workers settle.
	shortCtx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	qErr := u.Quiesce(shortCtx)
	cancel()
	if !errors.Is(qErr, context.DeadlineExceeded) {
		t.Fatalf("Quiesce while handler stuck = %v, want DeadlineExceeded", qErr)
	}

	close(releaseHandler)
	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}

	select {
	case <-releasedCh:
	default:
		t.Fatal("expected ReleaseLease to run before Quiesce/Stop returned")
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.released) != 1 || fs.released[0] != "j-drain" {
		t.Fatalf("released = %v, want [j-drain]", fs.released)
	}
}

func TestMediaWorkerHeartbeatKeepsLongRunningJobAlive(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := store.New(testHandle{ds: memstore.New("jobs-media")}, nil)
	if err := s.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}

	jobID, err := s.Enqueue(ctx, jobs.Request{
		Queue:   jobs.QueueMedia,
		Kind:    "video.transcode",
		Payload: []byte("720p"),
	})
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	allowFinish := make(chan struct{})
	var runs atomic.Int32

	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID:    "media.transcode",
		Queue: jobs.QueueMedia,
		Kind:  "video.transcode",
		Lease: 180 * time.Millisecond,
		Handle: func(jobCtx context.Context, j jobs.JobContext) error {
			runs.Add(1)
			close(started)
			if err := j.Heartbeat(jobCtx, 50, "encoding"); err != nil {
				return err
			}
			select {
			case <-allowFinish:
				return nil
			case <-jobCtx.Done():
				return jobCtx.Err()
			}
		},
	}); err != nil {
		t.Fatal(err)
	}

	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.media-worker",
		Queue:        jobs.QueueMedia,
		Enabled:      true,
		Concurrency:  2,
		PollInterval: 10 * time.Millisecond,
	}, s, h, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	app, err := host.New(host.Plan{Units: []host.Unit{u}}, host.Options{ShutdownTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()

	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	// Hold job active for > 2.5x its 180ms lease; background heartbeat must prevent takeover.
	holdUntil := time.Now().Add(480 * time.Millisecond)
	for time.Now().Before(holdUntil) {
		if _, stolen, err := s.Claim(ctx, jobs.QueueMedia, time.Second, nil); err != nil || stolen {
			t.Fatalf("lease was not kept alive by heartbeat: stolen=%v err=%v", stolen, err)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(40 * time.Millisecond):
		}
	}
	close(allowFinish)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec, found, err := s.GetStatus(ctx, jobID)
		if err != nil {
			t.Fatal(err)
		}
		if found && rec.State == jobs.StateSucceeded {
			if rec.Attempts != 1 || rec.ProgressPct != 100 || rec.Stage != "encoding" || runs.Load() != 1 {
				t.Fatalf("unexpected final record: %+v runs=%d", rec, runs.Load())
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for media job completion")
}

func TestGeneralWorkerScheduleAndRetryToManualEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := store.New(testHandle{ds: memstore.New("jobs-general")}, nil)
	if err := s.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}

	schedExecuted := make(chan struct{}, 2)
	var failCount atomic.Int32

	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "general.tick", Queue: jobs.QueueGeneral, Kind: "housekeeping.tick", Lease: time.Second,
		Handle: func(_ context.Context, _ jobs.JobContext) error {
			select {
			case schedExecuted <- struct{}{}:
			default:
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "general.failing", Queue: jobs.QueueGeneral, Kind: "failing.task", Lease: time.Second,
		Handle: func(_ context.Context, _ jobs.JobContext) error {
			failCount.Add(1)
			return errors.New("broken downstream")
		},
	}); err != nil {
		t.Fatal(err)
	}

	scheds := worker.NewSchedules()
	if err := scheds.AddSchedule(jobs.ScheduleSpec{
		ID:       "housekeeping",
		Queue:    jobs.QueueGeneral,
		Kind:     "housekeeping.tick",
		Interval: 80 * time.Millisecond,
	}); err != nil {
		t.Fatal(err)
	}

	failJobID, err := s.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "failing.task",
		MaxAttempts: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.general-worker",
		Queue:        jobs.QueueGeneral,
		Enabled:      true,
		Concurrency:  2,
		PollInterval: 15 * time.Millisecond,
		BaseBackoff:  30 * time.Millisecond,
		MaxBackoff:   60 * time.Millisecond,
		ScheduleTick: 25 * time.Millisecond,
	}, s, h, scheds, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	app, err := host.New(host.Plan{Units: []host.Unit{u}}, host.Options{ShutdownTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()

	// Verify recurring schedule fires at least twice end-to-end.
	for i := range 2 {
		select {
		case <-schedExecuted:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for scheduled run #%d", i+1)
		}
	}

	// Verify failing job retries with backoff and dead-letters to manual.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec, found, err := s.GetStatus(ctx, failJobID)
		if err != nil {
			t.Fatal(err)
		}
		if found && rec.State == jobs.StateManual {
			if rec.Attempts != 2 || rec.LastError != "broken downstream" || failCount.Load() != 2 {
				t.Fatalf("unexpected manual record: %+v failCount=%d", rec, failCount.Load())
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for failing job to reach manual state")
}

func TestRealHostQuiesceDrainsAndReleasesLeaseForTakeover(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := store.New(testHandle{ds: memstore.New("jobs-quiesce")}, nil)
	if err := s.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}

	jobID, err := s.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "interruptible.work",
		MaxAttempts: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	var dbClosed atomic.Bool
	h := worker.NewHandlers()
	if err := h.AddHandler(jobs.HandlerSpec{
		ID: "general.interruptible", Queue: jobs.QueueGeneral, Kind: "interruptible.work", Lease: 10 * time.Second,
		Handle: func(jobCtx context.Context, _ jobs.JobContext) error {
			close(entered)
			<-jobCtx.Done()
			return jobCtx.Err()
		},
	}); err != nil {
		t.Fatal(err)
	}

	workerUnit, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.general-worker",
		Queue:        jobs.QueueGeneral,
		Enabled:      true,
		Concurrency:  1,
		PollInterval: 10 * time.Millisecond,
	}, s, h, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate prerequisite database resource to confirm P0-3 shutdown order.
	dbUnit := host.Unit{
		ID: "system.database.pool",
		Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
			return res.Defer("db-pool", func(context.Context) error {
				dbClosed.Store(true)
				return nil
			})
		},
	}

	app, err := host.New(host.Plan{
		Units: []host.Unit{dbUnit, workerUnit},
		Edges: []host.Edge{{From: "system.database.pool", To: "system.jobs.general-worker", Reason: "requires database"}},
	}, host.Options{ShutdownTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}
	if !dbClosed.Load() {
		t.Fatal("expected db prerequisite to close after worker drained")
	}

	// Interrupted job must be back in pending state for immediate takeover.
	rec, found, err := s.GetStatus(ctx, jobID)
	if err != nil || !found || rec.State != jobs.StatePending {
		t.Fatalf("status after clean quiesce = %+v found=%v err=%v, want pending", rec, found, err)
	}
	claim, ok, err := s.Claim(ctx, jobs.QueueGeneral, time.Second, nil)
	if err != nil || !ok || claim.JobID != jobID {
		t.Fatalf("reclaim after quiesce = (%+v, %v, %v)", claim, ok, err)
	}
}
