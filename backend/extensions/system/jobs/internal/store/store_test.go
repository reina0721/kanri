package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/store"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

func openTestStore(t *testing.T, timeout time.Duration) (context.Context, *store.Store) {
	t.Helper()
	ctx, db := mongotest.MongoDatabase(t, timeout)
	s := store.New(mongoadapters.ForDatabase(db).Connection(), nil)
	if err := s.EnsureIndexes(ctx); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}
	return ctx, s
}

func TestPreparationCreatesRequiredIndexes(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 15*time.Second)
	conn := mongoadapters.ForDatabase(db).Connection()
	prep := store.Preparation()
	if prep.ID != "jobs" {
		t.Fatalf("preparation ID = %q, want jobs", prep.ID)
	}
	if err := prep.Ensure(ctx, conn); err != nil {
		t.Fatalf("first Ensure failed: %v", err)
	}
	if err := prep.Ensure(ctx, conn); err != nil {
		t.Fatalf("idempotent Ensure failed: %v", err)
	}

	jobSpecs, err := db.Collection(store.JobsCollection).Indexes().ListSpecifications(ctx)
	if err != nil {
		t.Fatalf("list job indexes: %v", err)
	}
	jobNames := map[string]bool{}
	for _, spec := range jobSpecs {
		jobNames[spec.Name] = true
	}
	for _, want := range []string{
		"background_jobs_job_id_unique",
		"background_jobs_queue_status_run_priority",
		"background_jobs_active_dedupe_unique",
		"background_jobs_lease_expiry",
	} {
		if !jobNames[want] {
			t.Errorf("missing job index %q (got %v)", want, jobNames)
		}
	}

	schedSpecs, err := db.Collection(store.SchedulesCollection).Indexes().ListSpecifications(ctx)
	if err != nil {
		t.Fatalf("list schedule indexes: %v", err)
	}
	schedNames := map[string]bool{}
	for _, spec := range schedSpecs {
		schedNames[spec.Name] = true
	}
	if !schedNames["background_job_schedules_id_unique"] {
		t.Errorf("missing schedule unique index (got %v)", schedNames)
	}
}

func TestEnqueueDedupeAndCancelLifecycle(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	// Multiple non-deduped jobs coexist freely.
	idA, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "email.send", Payload: []byte("a")})
	if err != nil || idA == "" {
		t.Fatalf("enqueue A: id=%q err=%v", idA, err)
	}
	idB, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "email.send", Payload: []byte("b")})
	if err != nil || idB == "" || idB == idA {
		t.Fatalf("enqueue B: id=%q err=%v", idB, err)
	}

	// Active dedupeKey rejects duplicate Enqueue with jobs.ErrDuplicateJob.
	dedupID, err := s.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueMedia,
		Kind:      "video.transcode",
		DedupeKey: "video:42",
		Payload:   []byte(`{"videoId":42}`),
	})
	if err != nil {
		t.Fatalf("enqueue deduped: %v", err)
	}
	if _, err := s.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueMedia,
		Kind:      "video.transcode",
		DedupeKey: "video:42",
	}); !errors.Is(err, jobs.ErrDuplicateJob) {
		t.Fatalf("duplicate enqueue err = %v, want jobs.ErrDuplicateJob", err)
	}

	// EnqueueIdempotent returns the existing active job ID.
	gotID, created, err := s.EnqueueIdempotent(ctx, jobs.Request{
		Queue:     jobs.QueueMedia,
		Kind:      "video.transcode",
		DedupeKey: "video:42",
	})
	if err != nil || created || gotID != dedupID {
		t.Fatalf("EnqueueIdempotent = (%q, %v, %v), want (%q, false, nil)", gotID, created, err, dedupID)
	}

	// Claim transitions it to running; duplicate dedupeKey is still rejected.
	claimed, ok, err := s.Claim(ctx, jobs.QueueMedia, 5*time.Second, nil)
	if err != nil || !ok || claimed.JobID != dedupID {
		t.Fatalf("claim media: (%+v, %v, %v)", claimed, ok, err)
	}
	if _, err := s.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueMedia,
		Kind:      "video.transcode",
		DedupeKey: "video:42",
	}); !errors.Is(err, jobs.ErrDuplicateJob) {
		t.Fatalf("duplicate enqueue while running err = %v, want ErrDuplicateJob", err)
	}

	// CancelByDedupe fences out the active running lease and frees dedupeKey.
	if err := s.CancelByDedupe(ctx, "video:42"); err != nil {
		t.Fatalf("CancelByDedupe: %v", err)
	}
	rec, found, err := s.GetStatus(ctx, dedupID)
	if err != nil || !found || rec.State != jobs.StateCanceled || rec.FinishedAt == nil {
		t.Fatalf("status after cancel: rec=%+v found=%v err=%v", rec, found, err)
	}
	if extended, err := s.ExtendLease(ctx, claimed.JobID, claimed.LeaseToken, time.Second, 50, "half"); err != nil || extended {
		t.Fatalf("stale ExtendLease after cancel = (%v, %v), want (false, nil)", extended, err)
	}
	if completed, err := s.Complete(ctx, claimed.JobID, claimed.LeaseToken); err != nil || completed {
		t.Fatalf("stale Complete after cancel = (%v, %v), want (false, nil)", completed, err)
	}

	// Same dedupeKey can now be re-enqueued cleanly.
	reID, err := s.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueMedia,
		Kind:      "video.transcode",
		DedupeKey: "video:42",
	})
	if err != nil || reID == dedupID {
		t.Fatalf("re-enqueue after cancel: id=%q err=%v", reID, err)
	}

	// Missing job status returns (zero, false, nil).
	if _, found, err := s.GetStatus(ctx, "nonexistent-job-id"); err != nil || found {
		t.Fatalf("GetStatus missing = (%v, %v), want (false, nil)", found, err)
	}
}

func TestAtomicClaimPriorityAndConcurrency(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	// Future job must not be claimed yet.
	if _, err := s.Enqueue(ctx, jobs.Request{
		Queue:    jobs.QueueGeneral,
		Kind:     "task.future",
		Priority: 100,
		RunAt:    time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// Media job must not be claimed by general queue.
	if _, err := s.Enqueue(ctx, jobs.Request{
		Queue:    jobs.QueueMedia,
		Kind:     "task.media",
		Priority: 50,
	}); err != nil {
		t.Fatal(err)
	}
	lowID, err := s.Enqueue(ctx, jobs.Request{
		Queue:    jobs.QueueGeneral,
		Kind:     "task.work",
		Priority: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	highID, err := s.Enqueue(ctx, jobs.Request{
		Queue:    jobs.QueueGeneral,
		Kind:     "task.work",
		Priority: 10,
	})
	if err != nil {
		t.Fatal(err)
	}

	first, ok, err := s.Claim(ctx, jobs.QueueGeneral, 5*time.Second, map[string]time.Duration{"task.work": 3 * time.Second})
	if err != nil || !ok || first.JobID != highID {
		t.Fatalf("first claim = (%+v, %v, %v), want high priority %q", first, ok, err, highID)
	}

	// Race 8 goroutines for the single remaining due job; exactly 1 must win.
	var wins atomic.Int32
	var winnerID atomic.Value
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c, claimed, claimErr := s.Claim(ctx, jobs.QueueGeneral, 5*time.Second, map[string]time.Duration{"task.work": 3 * time.Second})
			if claimErr != nil {
				t.Errorf("concurrent claim error: %v", claimErr)
				return
			}
			if claimed {
				wins.Add(1)
				winnerID.Store(c.JobID)
			}
		}()
	}
	close(start)
	wg.Wait()

	if wins.Load() != 1 || winnerID.Load() != lowID {
		t.Fatalf("concurrent wins = %d winner = %v, want 1 and %q", wins.Load(), winnerID.Load(), lowID)
	}
}

func TestLeaseExpiryTakeoverFencingAndManualExhaustion(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	id, err := s.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueMedia,
		Kind:        "video.transcode",
		DedupeKey:   "lease:takeover",
		MaxAttempts: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	c1, ok, err := s.Claim(ctx, jobs.QueueMedia, 120*time.Millisecond, nil)
	if err != nil || !ok || c1.JobID != id || c1.Attempt != 1 || c1.LeaseToken == "" {
		t.Fatalf("claim 1: (%+v, %v, %v)", c1, ok, err)
	}

	// Before lease expires, another claim sees nothing.
	if _, ok, err := s.Claim(ctx, jobs.QueueMedia, 120*time.Millisecond, nil); err != nil || ok {
		t.Fatalf("unexpected early takeover: (%v, %v)", ok, err)
	}

	// Wait until server $$NOW passes leaseUntil and reclaim on attempt 2.
	var c2JobID, c2Token string
	var c2Attempt int
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c2, found, claimErr := s.Claim(ctx, jobs.QueueMedia, 120*time.Millisecond, nil)
		if claimErr != nil {
			t.Fatal(claimErr)
		}
		if found {
			c2JobID, c2Token, c2Attempt = c2.JobID, c2.LeaseToken, c2.Attempt
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	if c2JobID != id || c2Attempt != 2 || c2Token == "" || c2Token == c1.LeaseToken {
		t.Fatalf("reclaim 2 = (id=%q attempt=%d token=%q), oldToken=%q", c2JobID, c2Attempt, c2Token, c1.LeaseToken)
	}

	// Stale worker 1 is completely fenced out of every state transition.
	if ok, err := s.ExtendLease(ctx, c1.JobID, c1.LeaseToken, time.Second, 90, "stale"); err != nil || ok {
		t.Fatalf("stale ExtendLease = (%v, %v), want (false, nil)", ok, err)
	}
	if ok, err := s.Complete(ctx, c1.JobID, c1.LeaseToken); err != nil || ok {
		t.Fatalf("stale Complete = (%v, %v), want (false, nil)", ok, err)
	}
	if ok, err := s.Fail(ctx, c1.JobID, c1.LeaseToken, "stale fail", time.Second, 2); err != nil || ok {
		t.Fatalf("stale Fail = (%v, %v), want (false, nil)", ok, err)
	}
	if ok, err := s.ReleaseLease(ctx, c1.JobID, c1.LeaseToken); err != nil || ok {
		t.Fatalf("stale ReleaseLease = (%v, %v), want (false, nil)", ok, err)
	}

	// Let attempt 2 (maxAttempts=2) also expire; next Claim transitions it to manual dead-letter.
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, found, claimErr := s.Claim(ctx, jobs.QueueMedia, 120*time.Millisecond, nil); claimErr != nil {
			t.Fatal(claimErr)
		} else if found {
			t.Fatal("exhausted job must not be claimed for attempt 3")
		}
		rec, found, statusErr := s.GetStatus(ctx, id)
		if statusErr != nil || !found {
			t.Fatalf("GetStatus: (%+v, %v, %v)", rec, found, statusErr)
		}
		if rec.State == jobs.StateManual {
			if rec.Attempts != 2 || rec.FinishedAt == nil {
				t.Fatalf("unexpected manual record: %+v", rec)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for expired final attempt to transition to manual")
}

func TestExtendLeasePreservesProgressAndBlocksTakeover(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	id, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueMedia, Kind: "media.pack"})
	if err != nil {
		t.Fatal(err)
	}
	c, ok, err := s.Claim(ctx, jobs.QueueMedia, 200*time.Millisecond, nil)
	if err != nil || !ok {
		t.Fatalf("claim: (%+v, %v, %v)", c, ok, err)
	}

	if extended, err := s.ExtendLease(ctx, c.JobID, c.LeaseToken, 2*time.Second, 45, "encoding"); err != nil || !extended {
		t.Fatalf("ExtendLease progress = (%v, %v)", extended, err)
	}
	if extended, err := s.ExtendLease(ctx, c.JobID, c.LeaseToken, 2*time.Second, -1, ""); err != nil || !extended {
		t.Fatalf("ExtendLease heartbeat = (%v, %v)", extended, err)
	}
	rec, found, err := s.GetStatus(ctx, id)
	if err != nil || !found || rec.ProgressPct != 45 || rec.Stage != "encoding" {
		t.Fatalf("unexpected status after heartbeat: %+v found=%v err=%v", rec, found, err)
	}
	if completed, err := s.Complete(ctx, c.JobID, c.LeaseToken); err != nil || !completed {
		t.Fatalf("Complete = (%v, %v)", completed, err)
	}
	rec, found, err = s.GetStatus(ctx, id)
	if err != nil || !found || rec.State != jobs.StateSucceeded || rec.ProgressPct != 100 || rec.FinishedAt == nil {
		t.Fatalf("unexpected completed record: %+v", rec)
	}
}

func TestFailRetryBackoffToManualDeadLetter(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	id, err := s.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "webhook.deliver",
		DedupeKey:   "hook:99",
		MaxAttempts: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	c1, ok, err := s.Claim(ctx, jobs.QueueGeneral, 2*time.Second, nil)
	if err != nil || !ok || c1.Attempt != 1 {
		t.Fatalf("claim 1: (%+v, %v, %v)", c1, ok, err)
	}
	if ok, err := s.Fail(ctx, c1.JobID, c1.LeaseToken, "upstream 503", 150*time.Millisecond, c1.MaxAttempts); err != nil || !ok {
		t.Fatalf("fail 1: (%v, %v)", ok, err)
	}

	rec, found, err := s.GetStatus(ctx, id)
	if err != nil || !found || rec.State != jobs.StatePending || rec.LastError != "upstream 503" {
		t.Fatalf("status after fail 1: %+v", rec)
	}
	// Must respect backoff window.
	if _, ok, err := s.Claim(ctx, jobs.QueueGeneral, 2*time.Second, nil); err != nil || ok {
		t.Fatalf("claimed before backoff elapsed: (%v, %v)", ok, err)
	}

	var c2Token string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c2, claimed, claimErr := s.Claim(ctx, jobs.QueueGeneral, 2*time.Second, nil)
		if claimErr != nil {
			t.Fatal(claimErr)
		}
		if claimed {
			if c2.JobID != id || c2.Attempt != 2 {
				t.Fatalf("unexpected claim 2: %+v", c2)
			}
			c2Token = c2.LeaseToken
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	if c2Token == "" {
		t.Fatal("timed out waiting for backoff retry claim")
	}

	if ok, err := s.Fail(ctx, id, c2Token, "permanent 400", 150*time.Millisecond, 2); err != nil || !ok {
		t.Fatalf("fail 2: (%v, %v)", ok, err)
	}
	rec, found, err = s.GetStatus(ctx, id)
	if err != nil || !found || rec.State != jobs.StateManual || rec.LastError != "permanent 400" || rec.FinishedAt == nil {
		t.Fatalf("status after fail 2: %+v", rec)
	}

	// Dead-lettered manual job releases its active dedupeKey.
	if _, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "webhook.deliver", DedupeKey: "hook:99"}); err != nil {
		t.Fatalf("re-enqueue after manual failed: %v", err)
	}
}

func TestReleaseLeaseAllowsImmediateTakeover(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	id, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "cleanup.run", MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	c1, ok, err := s.Claim(ctx, jobs.QueueGeneral, 10*time.Second, nil)
	if err != nil || !ok || c1.Attempt != 1 {
		t.Fatalf("claim 1: (%+v, %v, %v)", c1, ok, err)
	}
	if released, err := s.ReleaseLease(ctx, c1.JobID, c1.LeaseToken); err != nil || !released {
		t.Fatalf("ReleaseLease = (%v, %v)", released, err)
	}
	rec, found, err := s.GetStatus(ctx, id)
	if err != nil || !found || rec.State != jobs.StatePending || rec.Attempts != 0 {
		t.Fatalf("status after release: %+v", rec)
	}
	c2, ok, err := s.Claim(ctx, jobs.QueueGeneral, 10*time.Second, nil)
	if err != nil || !ok || c2.JobID != id || c2.Attempt != 1 {
		t.Fatalf("immediate reclaim after release: (%+v, %v, %v)", c2, ok, err)
	}
}

func TestEnsureScheduleDueAtomicityAndNoPileup(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	spec := jobs.ScheduleSpec{
		ID:       "sessions.prune",
		Queue:    jobs.QueueGeneral,
		Kind:     "sessions.prune",
		Interval: 5 * time.Minute,
		Payload:  []byte(`{"batch":100}`),
	}
	t0 := time.Now().UTC().Add(-time.Hour)

	// Concurrent replicas calling EnsureScheduleDue at t0 must fire exactly once.
	var triggeredCount atomic.Int32
	var firstJobID atomic.Value
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			jid, fired, err := s.EnsureScheduleDue(ctx, spec, t0)
			if err != nil {
				t.Errorf("EnsureScheduleDue error: %v", err)
				return
			}
			if fired {
				triggeredCount.Add(1)
				firstJobID.Store(jid)
			}
		}()
	}
	close(start)
	wg.Wait()

	if triggeredCount.Load() != 1 {
		t.Fatalf("concurrent schedule triggers = %d, want 1", triggeredCount.Load())
	}

	// Before interval elapses, does not trigger.
	if _, fired, err := s.EnsureScheduleDue(ctx, spec, t0.Add(2*time.Minute)); err != nil || fired {
		t.Fatalf("early schedule trigger = (%v, %v), want (false, nil)", fired, err)
	}

	// After interval elapses while job 1 is still pending, does not pile up duplicate run.
	if _, fired, err := s.EnsureScheduleDue(ctx, spec, t0.Add(5*time.Minute)); err != nil || fired {
		t.Fatalf("overlapping schedule trigger while pending = (%v, %v), want (false, nil)", fired, err)
	}

	// Claim and complete job 1.
	c1, ok, err := s.Claim(ctx, jobs.QueueGeneral, 5*time.Second, nil)
	if err != nil || !ok || c1.JobID != firstJobID.Load() {
		t.Fatalf("claim scheduled job 1: (%+v, %v, %v)", c1, ok, err)
	}
	if ok, err := s.Complete(ctx, c1.JobID, c1.LeaseToken); err != nil || !ok {
		t.Fatalf("complete job 1: (%v, %v)", ok, err)
	}

	// Next interval triggers job 2 cleanly.
	jid2, fired, err := s.EnsureScheduleDue(ctx, spec, t0.Add(10*time.Minute))
	if err != nil || !fired || jid2 == "" || jid2 == c1.JobID {
		t.Fatalf("second schedule trigger = (%q, %v, %v)", jid2, fired, err)
	}
}

func TestEnsureScheduleDueCronValidationWithoutDB(t *testing.T) {
	s := store.New(nil, nil)
	if _, _, err := s.EnsureScheduleDue(t.Context(), jobs.ScheduleSpec{
		ID:       "bad-cron",
		Queue:    jobs.QueueHeavy,
		Kind:     "rollup",
		CronExpr: "invalid cron",
	}, time.Now().UTC()); err == nil {
		t.Fatal("expected invalid cron expression error")
	}
	if _, _, err := s.EnsureScheduleDue(t.Context(), jobs.ScheduleSpec{
		ID:       "valid-cron-no-db",
		Queue:    jobs.QueueHeavy,
		Kind:     "rollup",
		CronExpr: "*/5 * * * *",
	}, time.Now().UTC()); !errors.Is(err, jobs.ErrUnavailable) {
		t.Fatalf("valid cron without db err = %v, want jobs.ErrUnavailable", err)
	}
}

func TestEnsureScheduleDueCronPersistence(t *testing.T) {
	ctx, s := openTestStore(t, 15*time.Second)

	spec := jobs.ScheduleSpec{
		ID:       "heavy.nightly",
		Queue:    jobs.QueueHeavy,
		Kind:     "metrics.rollup",
		CronExpr: "*/5 * * * *",
	}
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	jid1, fired, err := s.EnsureScheduleDue(ctx, spec, t0)
	if err != nil || !fired || jid1 == "" {
		t.Fatalf("first cron trigger = (%q, %v, %v)", jid1, fired, err)
	}
	// Before next 5-minute cron boundary (12:05:00), does not fire.
	if _, fired, err := s.EnsureScheduleDue(ctx, spec, t0.Add(4*time.Minute+59*time.Second)); err != nil || fired {
		t.Fatalf("early cron trigger = (%v, %v), want (false, nil)", fired, err)
	}
	// Complete first job, then fire at 12:05:00.
	c1, ok, err := s.Claim(ctx, jobs.QueueHeavy, 5*time.Second, nil)
	if err != nil || !ok || c1.JobID != jid1 {
		t.Fatalf("claim heavy cron job 1: (%+v, %v, %v)", c1, ok, err)
	}
	if ok, err := s.Complete(ctx, c1.JobID, c1.LeaseToken); err != nil || !ok {
		t.Fatalf("complete heavy cron job 1: (%v, %v)", ok, err)
	}
	jid2, fired, err := s.EnsureScheduleDue(ctx, spec, t0.Add(5*time.Minute))
	if err != nil || !fired || jid2 == "" || jid2 == jid1 {
		t.Fatalf("second cron trigger = (%q, %v, %v)", jid2, fired, err)
	}
}
