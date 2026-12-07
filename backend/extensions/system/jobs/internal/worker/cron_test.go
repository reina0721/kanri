package worker_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/queue"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/worker"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestLoadHeavySettingsDefaultsAndValidation(t *testing.T) {
	ctx := t.Context()

	heavy, err := worker.LoadHeavySettings(ctx, config.Values{})
	if err != nil {
		t.Fatalf("default heavy settings: %v", err)
	}
	if !heavy.Enabled || heavy.Concurrency != 2 || heavy.PollInterval != 2*time.Second {
		t.Fatalf("unexpected default heavy settings: %+v", heavy)
	}

	heavy, err = worker.LoadHeavySettings(ctx, config.Values{
		"JOBS_HEAVY_ENABLED":       "false",
		"JOBS_HEAVY_CONCURRENCY":   "6",
		"JOBS_HEAVY_POLL_INTERVAL": "500ms",
	})
	if err != nil {
		t.Fatalf("custom heavy settings: %v", err)
	}
	if heavy.Enabled || heavy.Concurrency != 6 || heavy.PollInterval != 500*time.Millisecond {
		t.Fatalf("unexpected custom heavy settings: %+v", heavy)
	}

	for _, tc := range []struct {
		key, val string
	}{
		{"JOBS_HEAVY_ENABLED", "sometimes"},
		{"JOBS_HEAVY_CONCURRENCY", "0"},
		{"JOBS_HEAVY_CONCURRENCY", "65"},
		{"JOBS_HEAVY_POLL_INTERVAL", "bad"},
		{"JOBS_HEAVY_POLL_INTERVAL", "100us"},
	} {
		_, err := worker.LoadHeavySettings(ctx, config.Values{tc.key: tc.val})
		var fe *config.FieldError
		if !errors.As(err, &fe) || fe.Field != tc.key {
			t.Errorf("%s=%q -> err=%v, want FieldError(%s)", tc.key, tc.val, err, tc.key)
		}
	}
}

func TestCronScheduleParsingAndValidation(t *testing.T) {
	s := worker.NewSchedules()
	for _, spec := range []jobs.ScheduleSpec{
		{ID: "cron-five-min", Queue: jobs.QueueHeavy, Kind: "report.rollup", CronExpr: "*/5 * * * *"},
		{ID: "cron-nightly", Queue: jobs.QueueHeavy, Kind: "archive.compact", CronExpr: "0 3 * * *"},
		{ID: "cron-descriptor", Queue: jobs.QueueGeneral, Kind: "digest.hourly", CronExpr: "@hourly"},
		{ID: "cron-overrides-interval", Queue: jobs.QueueHeavy, Kind: "cleanup.cron", CronExpr: "15 2 * * *", Interval: 5 * time.Second},
	} {
		if err := s.AddSchedule(spec); err != nil {
			t.Fatalf("AddSchedule(%s): %v", spec.ID, err)
		}
	}

	for _, bad := range []jobs.ScheduleSpec{
		{ID: "bad-fields", Queue: jobs.QueueHeavy, Kind: "k", CronExpr: "* * *"},
		{ID: "bad-minute", Queue: jobs.QueueHeavy, Kind: "k", CronExpr: "60 * * * *"},
		{ID: "bad-six-fields", Queue: jobs.QueueHeavy, Kind: "k", CronExpr: "0 */5 * * * *"},
		{ID: "bad-word", Queue: jobs.QueueHeavy, Kind: "k", CronExpr: "not-a-cron"},
		{ID: "neither-cron-nor-interval", Queue: jobs.QueueHeavy, Kind: "k"},
	} {
		if err := s.AddSchedule(bad); err == nil {
			t.Errorf("AddSchedule(%s) unexpectedly succeeded", bad.ID)
		}
	}

	sealed := s.Seal()
	if len(sealed) != 4 {
		t.Fatalf("sealed count = %d, want 4", len(sealed))
	}
}

type steppedClock struct {
	mu      sync.Mutex
	now     time.Time
	waited  chan time.Duration
	proceed chan struct{}
}

func newSteppedClock(start time.Time) *steppedClock {
	return &steppedClock{
		now:     start,
		waited:  make(chan time.Duration, 16),
		proceed: make(chan struct{}),
	}
}

func (c *steppedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *steppedClock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func (c *steppedClock) Wait(ctx context.Context, d time.Duration) error {
	select {
	case c.waited <- d:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-c.proceed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type cronRecordingStore struct {
	mu   sync.Mutex
	hits []struct {
		spec jobs.ScheduleSpec
		now  time.Time
	}
	hitCh chan jobs.ScheduleSpec
}

func (s *cronRecordingStore) Claim(context.Context, string, time.Duration, map[string]time.Duration) (queue.ClaimedJob, bool, error) {
	return queue.ClaimedJob{}, false, nil
}
func (s *cronRecordingStore) ExtendLease(context.Context, string, string, time.Duration, int, string) (bool, error) {
	return true, nil
}
func (s *cronRecordingStore) Complete(context.Context, string, string) (bool, error) {
	return true, nil
}
func (s *cronRecordingStore) Fail(context.Context, string, string, string, time.Duration, int) (bool, error) {
	return true, nil
}
func (s *cronRecordingStore) ReleaseLease(context.Context, string, string) (bool, error) {
	return true, nil
}
func (s *cronRecordingStore) EnsureScheduleDue(_ context.Context, spec jobs.ScheduleSpec, now time.Time) (string, bool, error) {
	s.mu.Lock()
	s.hits = append(s.hits, struct {
		spec jobs.ScheduleSpec
		now  time.Time
	}{spec: spec, now: now})
	s.mu.Unlock()
	s.hitCh <- spec
	return "cron-job", true, nil
}

func TestCronScheduleFiringOnHeavyWorkerWithFakeClock(t *testing.T) {
	start := time.Date(2026, 6, 1, 12, 0, 30, 0, time.UTC)
	clk := newSteppedClock(start)
	rec := &cronRecordingStore{hitCh: make(chan jobs.ScheduleSpec, 8)}

	scheds := worker.NewSchedules()
	if err := scheds.AddSchedule(jobs.ScheduleSpec{
		ID:       "heavy.cron.rollup",
		Kind:     "analytics.rollup",
		CronExpr: "*/5 * * * *",
	}); err != nil {
		t.Fatalf("AddSchedule: %v", err)
	}

	u, err := worker.Unit(worker.Options{
		UnitID:       "system.jobs.heavy-worker",
		Queue:        jobs.QueueHeavy,
		Enabled:      true,
		Concurrency:  2,
		PollInterval: 2 * time.Second,
	}, rec, worker.NewHandlers(), scheds, clk, nil, nil)
	if err != nil {
		t.Fatalf("worker.Unit: %v", err)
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

	awaitWait := func() time.Duration {
		t.Helper()
		select {
		case d := <-clk.waited:
			return d
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for scheduler tick")
			return 0
		}
	}

	// Tick 1 at 12:00:30: not due yet; ScheduleTick must stay at PollInterval (2s), not collapse to 1ms.
	if d := awaitWait(); d != 2*time.Second {
		t.Fatalf("ScheduleTick = %v, want 2s (cron with zero Interval must not clamp tick to 1ms)", d)
	}
	select {
	case spec := <-rec.hitCh:
		t.Fatalf("cron fired early at 12:00:30: %+v", spec)
	default:
	}

	// Tick 2 at 12:04:59: still before 12:05:00 -> must not fire.
	clk.Set(time.Date(2026, 6, 1, 12, 4, 59, 0, time.UTC))
	clk.proceed <- struct{}{}
	awaitWait()
	select {
	case spec := <-rec.hitCh:
		t.Fatalf("cron fired early at 12:04:59: %+v", spec)
	default:
	}

	// Tick 3 at 12:05:00: MUST fire once and resolve empty Queue to QueueHeavy.
	clk.Set(time.Date(2026, 6, 1, 12, 5, 0, 0, time.UTC))
	clk.proceed <- struct{}{}
	select {
	case spec := <-rec.hitCh:
		if spec.ID != "heavy.cron.rollup" || spec.Queue != jobs.QueueHeavy || spec.Kind != "analytics.rollup" {
			t.Fatalf("unexpected triggered spec: %+v", spec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cron did not fire at 12:05:00")
	}
	awaitWait()

	// Tick 4 at 12:05:02: must NOT double-fire before 12:10:00.
	clk.Set(time.Date(2026, 6, 1, 12, 5, 2, 0, time.UTC))
	clk.proceed <- struct{}{}
	awaitWait()
	select {
	case spec := <-rec.hitCh:
		t.Fatalf("cron double-fired at 12:05:02: %+v", spec)
	default:
	}

	// Tick 5 at 12:10:00: MUST fire a second time.
	clk.Set(time.Date(2026, 6, 1, 12, 10, 0, 0, time.UTC))
	clk.proceed <- struct{}{}
	select {
	case <-rec.hitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("cron did not fire second time at 12:10:00")
	}
	awaitWait()

	rec.mu.Lock()
	count := len(rec.hits)
	rec.mu.Unlock()
	if count != 2 {
		t.Fatalf("total cron triggers = %d, want 2", count)
	}
}
