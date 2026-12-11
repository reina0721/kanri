package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/store"
)

type manualClock struct{ now time.Time }

type countingTxStore struct {
	datastore.Store
	transactions int
}

func (s *countingTxStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	s.transactions++
	return s.Store.WithinTx(ctx, fn)
}

func TestEmptyQueuePollNeedsNoWriteTransaction(t *testing.T) {
	ds := &countingTxStore{Store: memstore.New("jobs")}
	jobsStore := store.New(memstore.NewRouter(ds, nil).For(store.OwnerID), &manualClock{now: time.Now()})
	if err := jobsStore.EnsureIndexes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, found, err := jobsStore.Claim(t.Context(), "general", time.Minute, nil); err != nil || found || ds.transactions != 0 {
		t.Fatalf("empty poll: found=%t transactions=%d err=%v", found, ds.transactions, err)
	}
}

func (c *manualClock) Now() time.Time { return c.now }

func openTestStore(t *testing.T, clk *manualClock) (context.Context, *store.Store, *memstore.Store) {
	t.Helper()
	ctx := context.Background()
	ds := memstore.New("jobs-test")
	router := memstore.NewRouter(ds, nil)
	s := store.New(router.For(store.OwnerID), clk)
	if err := s.EnsureIndexes(ctx); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}
	return ctx, s, ds
}

func TestDescriptorCreatesAndInspectsRequiredIndexes(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("jobs-desc")
	desc := store.Descriptor()
	if err := desc.Prepare(ctx, ds); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	reps, err := desc.Inspect(ctx, ds)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	for _, r := range reps {
		if !r.OK {
			t.Fatalf("schema report not OK: %+v", r)
		}
	}
}

func TestEnqueueDedupeCancelClaimFailCompleteAndScheduleLifecycle(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)}
	ctx, s, _ := openTestStore(t, clk)

	// Dedupe rejects duplicate active job and EnqueueIdempotent returns existing ID.
	id1, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "mail.send", DedupeKey: "k1", MaxAttempts: 2})
	if err != nil || id1 == "" {
		t.Fatalf("Enqueue: id=%q err=%v", id1, err)
	}
	if _, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "mail.send", DedupeKey: "k1"}); !errors.Is(err, jobs.ErrDuplicateJob) {
		t.Fatalf("expected ErrDuplicateJob, got %v", err)
	}
	gotID, created, err := s.EnqueueIdempotent(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "mail.send", DedupeKey: "k1"})
	if err != nil || created || gotID != id1 {
		t.Fatalf("EnqueueIdempotent = (%q, %v, %v)", gotID, created, err)
	}

	// Claim -> Extend -> Release -> Reclaim -> Fail(retry) -> Claim -> Complete.
	claimed, ok, err := s.Claim(ctx, jobs.QueueGeneral, 30*time.Second, nil)
	if err != nil || !ok || claimed.JobID != id1 || claimed.Attempt != 1 {
		t.Fatalf("Claim #1: (%+v, %v, %v)", claimed, ok, err)
	}
	extended, err := s.ExtendLease(ctx, claimed.JobID, claimed.LeaseToken, 60*time.Second, 50, "sending")
	if err != nil || !extended {
		t.Fatalf("ExtendLease: (%v, %v)", extended, err)
	}
	released, err := s.ReleaseLease(ctx, claimed.JobID, claimed.LeaseToken)
	if err != nil || !released {
		t.Fatalf("ReleaseLease: (%v, %v)", released, err)
	}
	claimed2, ok, err := s.Claim(ctx, jobs.QueueGeneral, 30*time.Second, nil)
	if err != nil || !ok || claimed2.Attempt != 1 {
		t.Fatalf("re-claim after release: (%+v, %v, %v)", claimed2, ok, err)
	}
	// Fail with 10s backoff -> pending until clk advances.
	failed, err := s.Fail(ctx, claimed2.JobID, claimed2.LeaseToken, "transient", 10*time.Second, 2)
	if err != nil || !failed {
		t.Fatalf("Fail #1: (%v, %v)", failed, err)
	}
	if _, ok, err := s.Claim(ctx, jobs.QueueGeneral, 30*time.Second, nil); err != nil || ok {
		t.Fatalf("should not claim before backoff expires: ok=%v err=%v", ok, err)
	}
	clk.now = clk.now.Add(11 * time.Second)
	claimed3, ok, err := s.Claim(ctx, jobs.QueueGeneral, 30*time.Second, nil)
	if err != nil || !ok || claimed3.Attempt != 2 {
		t.Fatalf("Claim #3: (%+v, %v, %v)", claimed3, ok, err)
	}
	completed, err := s.Complete(ctx, claimed3.JobID, claimed3.LeaseToken)
	if err != nil || !completed {
		t.Fatalf("Complete: (%v, %v)", completed, err)
	}

	// After completion, dedupeKey k1 can be reused cleanly!
	id2, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueGeneral, Kind: "mail.send", DedupeKey: "k1"})
	if err != nil || id2 == "" || id2 == id1 {
		t.Fatalf("reuse dedupe after complete: id=%q err=%v", id2, err)
	}
	if err := s.CancelByDedupe(ctx, "k1"); err != nil {
		t.Fatalf("CancelByDedupe: %v", err)
	}
	rec, found, err := s.GetStatus(ctx, id2)
	if err != nil || !found || rec.State != jobs.StateCanceled {
		t.Fatalf("expected canceled state, got %+v found=%v err=%v", rec, found, err)
	}

	// Schedule firing & dedupe.
	schedSpec := jobs.ScheduleSpec{ID: "cleanup.tick", Queue: jobs.QueueHeavy, Kind: "cleanup", Interval: time.Hour}
	jID, fired, err := s.EnsureScheduleDue(ctx, schedSpec, clk.now)
	if err != nil || !fired || jID == "" {
		t.Fatalf("EnsureScheduleDue #1: (%q, %v, %v)", jID, fired, err)
	}
	if _, fired2, err := s.EnsureScheduleDue(ctx, schedSpec, clk.now.Add(10*time.Minute)); err != nil || fired2 {
		t.Fatalf("EnsureScheduleDue too early: fired=%v err=%v", fired2, err)
	}
}

func TestCheckpointCancelAndRetryLifecycle(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)}
	ctx, s, _ := openTestStore(t, clk)

	jobID, err := s.Enqueue(ctx, jobs.Request{Queue: jobs.QueueHeavy, Kind: "storage.mobility", MaxAttempts: 1})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	claimed, ok, err := s.Claim(ctx, jobs.QueueHeavy, time.Minute, nil)
	if err != nil || !ok {
		t.Fatalf("Claim: ok=%v err=%v", ok, err)
	}
	saved, err := s.SaveCheckpoint(ctx, claimed.JobID, claimed.LeaseToken, `{"cursor":"sha256:abc","copied":12}`)
	if err != nil || !saved {
		t.Fatalf("SaveCheckpoint: saved=%v err=%v", saved, err)
	}
	// Wrong lease token must be rejected.
	if wrong, err := s.SaveCheckpoint(ctx, claimed.JobID, "bad-token", `{"cursor":"bad"}`); err != nil || wrong {
		t.Fatalf("SaveCheckpoint with bad token should fail: wrong=%v err=%v", wrong, err)
	}
	// Cancel running job.
	canceled, err := s.CancelJob(ctx, jobID)
	if err != nil || canceled.State != jobs.StateCanceled || string(canceled.Checkpoint) != `{"cursor":"sha256:abc","copied":12}` {
		t.Fatalf("CancelJob: %+v err=%v", canceled, err)
	}
	// Canceling an already canceled job must fail with ErrInvalidState.
	if _, err := s.CancelJob(ctx, jobID); !errors.Is(err, jobs.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState on double cancel, got %v", err)
	}
	// Retry resets attempts and preserves checkpoint on re-claim.
	retried, err := s.RetryJob(ctx, jobID, true)
	if err != nil || retried.State != jobs.StatePending || retried.Attempts != 0 {
		t.Fatalf("RetryJob: %+v err=%v", retried, err)
	}
	reclaimed, ok, err := s.Claim(ctx, jobs.QueueHeavy, time.Minute, nil)
	if err != nil || !ok || string(reclaimed.Checkpoint) != `{"cursor":"sha256:abc","copied":12}` {
		t.Fatalf("re-claim checkpoint mismatch: %+v ok=%v err=%v", reclaimed, ok, err)
	}
	if _, err := s.Complete(ctx, reclaimed.JobID, reclaimed.LeaseToken); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if _, err := s.RetryJob(ctx, jobID, false); !errors.Is(err, jobs.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState retrying succeeded job, got %v", err)
	}
}
