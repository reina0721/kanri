package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/queue"
	"github.com/robfig/cron/v3"
)

const (
	DefaultMaxAttempts = 5
	maxErrorRunes      = 2048
	maxManualSkipLoops = 16
)

var (
	errInvalidRequest   = errors.New("invalid job request")
	errInvalidDedupeKey = errors.New("dedupe key is required")
	errInvalidSchedule  = errors.New("invalid job schedule")
	errInvalidLease     = errors.New("lease duration must be positive")
)

type jobDocument struct {
	JobID       string     `json:"jobId"`
	Queue       string     `json:"queue"`
	Kind        string     `json:"kind"`
	DedupeKey   string     `json:"dedupeKey,omitempty"`
	Payload     []byte     `json:"payload,omitempty"`
	Status      string     `json:"status"`
	Priority    int        `json:"priority"`
	Attempts    int        `json:"attempts"`
	MaxAttempts int        `json:"maxAttempts"`
	ProgressPct int        `json:"progressPct"`
	Stage          string     `json:"stage,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	ResultJSON     string     `json:"resultJson,omitempty"`
	CheckpointJSON string     `json:"checkpointJson,omitempty"`
	LeaseToken     string     `json:"leaseToken,omitempty"`
	LeaseUntil  *time.Time `json:"leaseUntil,omitempty"`
	RunAt       time.Time  `json:"runAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

type scheduleDocument struct {
	ScheduleID string     `json:"scheduleId"`
	Queue      string     `json:"queue"`
	Kind       string     `json:"kind"`
	IntervalMs int64      `json:"intervalMs"`
	CronExpr   string     `json:"cronExpr,omitempty"`
	LastRunAt  *time.Time `json:"lastRunAt,omitempty"`
	NextRunAt  time.Time  `json:"nextRunAt"`
	LastJobID  string     `json:"lastJobId,omitempty"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// Store implements durable engine-agnostic job queuing, leasing, and scheduling.
type Store struct {
	handle             datastore.Handle
	clock              clock.Source
	broker             realtime.Broker
	defaultMaxAttempts int
}

// New creates a job store bound to handle.
func New(handle datastore.Handle, clk clock.Source) *Store {
	return NewWithBroker(handle, clk, nil)
}

// NewWithBroker creates a job store that broadcasts queue wakeup notices over broker on Enqueue.
func NewWithBroker(handle datastore.Handle, clk clock.Source, broker realtime.Broker) *Store {
	return &Store{
		handle:             handle,
		clock:              clk,
		broker:             broker,
		defaultMaxAttempts: DefaultMaxAttempts,
	}
}

// WakeChannel returns the pub/sub channel used to wake workers for targetQueue.
func WakeChannel(targetQueue string) string {
	return "jobs:wake:" + targetQueue
}

// CancelChannel returns the pub/sub channel used to signal running workers that a job was canceled.
func CancelChannel(targetQueue string) string {
	return "jobs:cancel:" + targetQueue
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, jobs.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, jobs.ErrUnavailable
	}
	return st, nil
}

func (s *Store) now() time.Time {
	return clock.Now(s.clock).UTC()
}

func newRandomToken() string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func truncateError(msg string) string {
	runes := []rune(msg)
	if len(runes) <= maxErrorRunes {
		return msg
	}
	return string(runes[:maxErrorRunes])
}

func (s *Store) EnsureIndexes(ctx context.Context) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	return EnsureIndexes(ctx, st)
}

// Enqueue inserts a new durable pending job, returning jobs.ErrDuplicateJob when
// another pending or running job holds the same non-empty dedupeKey.
func (s *Store) Enqueue(ctx context.Context, req jobs.Request) (string, error) {
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		return "", errInvalidRequest
	}
	targetQueue := strings.TrimSpace(req.Queue)
	if targetQueue == "" {
		targetQueue = jobs.QueueGeneral
	}
	dedupeKey := strings.TrimSpace(req.DedupeKey)
	maxAttempts := req.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = s.defaultMaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = DefaultMaxAttempts
		}
	}
	st, err := s.ds()
	if err != nil {
		return "", err
	}
	now := s.now()
	runAt := req.RunAt.UTC()
	if req.RunAt.IsZero() {
		runAt = now
	}
	doc := jobDocument{
		JobID:       newRandomToken(),
		Queue:       targetQueue,
		Kind:        kind,
		DedupeKey:   dedupeKey,
		Payload:     slices.Clone(req.Payload),
		Status:      string(jobs.StatePending),
		Priority:    req.Priority,
		Attempts:    0,
		MaxAttempts: maxAttempts,
		ProgressPct: 0,
		RunAt:       runAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := st.Collection(JobsCollection).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) && dedupeKey != "" {
			return "", jobs.ErrDuplicateJob
		}
		return "", err
	}
	if s.broker != nil && !runAt.After(now.Add(250*time.Millisecond)) {
		// Best-effort event-driven wakeup so idle workers claim immediately without waiting for poll backoff.
		_ = s.broker.Publish(ctx, WakeChannel(targetQueue), []byte("1"))
	}
	return doc.JobID, nil
}

// EnqueueIdempotent inserts a job or returns the active job's ID when the
// dedupeKey already maps to a pending or running job.
func (s *Store) EnqueueIdempotent(ctx context.Context, req jobs.Request) (string, bool, error) {
	dedupeKey := strings.TrimSpace(req.DedupeKey)
	for attempt := 0; attempt < 2; attempt++ {
		id, err := s.Enqueue(ctx, req)
		if err == nil {
			return id, true, nil
		}
		if !errors.Is(err, jobs.ErrDuplicateJob) || dedupeKey == "" {
			return "", false, err
		}
		st, stErr := s.ds()
		if stErr != nil {
			return "", false, stErr
		}
		var existing jobDocument
		found, findErr := st.Collection(JobsCollection).FindOne(ctx, datastore.And(
			datastore.Eq("dedupeKey", dedupeKey),
			datastore.In("status", string(jobs.StatePending), string(jobs.StateRunning)),
		), &existing, datastore.WithOnePrimaryRead())
		if findErr != nil {
			return "", false, findErr
		}
		if found {
			return existing.JobID, false, nil
		}
	}
	return "", false, jobs.ErrDuplicateJob
}

// CancelByDedupe cancels any pending or running job matching dedupeKey.
func (s *Store) CancelByDedupe(ctx context.Context, dedupeKey string) error {
	dedupeKey = strings.TrimSpace(dedupeKey)
	if dedupeKey == "" {
		return errInvalidDedupeKey
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	now := s.now()
	_, err = st.Collection(JobsCollection).UpdateMany(ctx,
		datastore.And(
			datastore.Eq("dedupeKey", dedupeKey),
			datastore.In("status", string(jobs.StatePending), string(jobs.StateRunning)),
		),
		datastore.NewUpdate().
			Set("status", string(jobs.StateCanceled)).
			Set("leaseToken", "").
			Unset("leaseUntil").
			Set("finishedAt", now).
			Set("updatedAt", now),
	)
	return err
}

// GetStatus returns the current durable record for jobID.
func (s *Store) GetStatus(ctx context.Context, jobID string) (jobs.Record, bool, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return jobs.Record{}, false, nil
	}
	st, err := s.ds()
	if err != nil {
		return jobs.Record{}, false, err
	}
	var doc jobDocument
	found, err := st.Collection(JobsCollection).FindOne(ctx, datastore.Eq("jobId", jobID), &doc, datastore.WithOnePrimaryRead())
	if err != nil || !found {
		return jobs.Record{}, false, err
	}
	return toRecord(doc), true, nil
}

// GetJob implements jobs.Inspector.
func (s *Store) GetJob(ctx context.Context, jobID string) (jobs.Record, bool, error) {
	return s.GetStatus(ctx, jobID)
}

// CancelJob cancels a pending or running job by ID and signals workers to abort active leases.
func (s *Store) CancelJob(ctx context.Context, jobID string) (jobs.Record, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return jobs.Record{}, jobs.ErrJobNotFound
	}
	st, err := s.ds()
	if err != nil {
		return jobs.Record{}, err
	}
	col := st.Collection(JobsCollection)
	var updated jobDocument
	var invalidState bool
	var notFound bool
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := col.LockForUpdate(txCtx, datastore.Eq("jobId", jobID)); err != nil {
			return err
		}
		var doc jobDocument
		found, err := col.FindOne(txCtx, datastore.Eq("jobId", jobID), &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			notFound = true
			return nil
		}
		switch jobs.State(doc.Status) {
		case jobs.StatePending, jobs.StateRunning:
		default:
			invalidState = true
			return nil
		}
		now := s.now()
		_, err = col.UpdateOne(txCtx, datastore.Eq("jobId", jobID),
			datastore.NewUpdate().
				Set("status", string(jobs.StateCanceled)).
				Set("leaseToken", "").
				Unset("leaseUntil").
				Set("finishedAt", now).
				Set("updatedAt", now),
		)
		if err != nil {
			return err
		}
		doc.Status = string(jobs.StateCanceled)
		doc.LeaseToken = ""
		doc.LeaseUntil = nil
		doc.FinishedAt = &now
		doc.UpdatedAt = now
		updated = doc
		return nil
	})
	if err != nil {
		return jobs.Record{}, err
	}
	if notFound {
		return jobs.Record{}, jobs.ErrJobNotFound
	}
	if invalidState {
		return jobs.Record{}, jobs.ErrInvalidState
	}
	if s.broker != nil {
		// Best-effort cancellation broadcast; active workers also detect cancellation on the next lease heartbeat.
		_ = s.broker.Publish(ctx, CancelChannel(updated.Queue), []byte(updated.JobID))
	}
	return toRecord(updated), nil
}

// RetryJob requeues a terminal non-succeeded job (manual, failed, or canceled) for immediate execution.
func (s *Store) RetryJob(ctx context.Context, jobID string, resetAttempts bool) (jobs.Record, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return jobs.Record{}, jobs.ErrJobNotFound
	}
	st, err := s.ds()
	if err != nil {
		return jobs.Record{}, err
	}
	col := st.Collection(JobsCollection)
	var updated jobDocument
	var invalidState bool
	var notFound bool
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := col.LockForUpdate(txCtx, datastore.Eq("jobId", jobID)); err != nil {
			return err
		}
		var doc jobDocument
		found, err := col.FindOne(txCtx, datastore.Eq("jobId", jobID), &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			notFound = true
			return nil
		}
		switch jobs.State(doc.Status) {
		case jobs.StateManual, jobs.StateFailed, jobs.StateCanceled:
		default:
			invalidState = true
			return nil
		}
		now := s.now()
		nextAttempts := doc.Attempts
		nextMax := doc.MaxAttempts
		if resetAttempts {
			nextAttempts = 0
		} else if nextAttempts >= nextMax {
			nextMax = nextAttempts + 1
		}
		upd := datastore.NewUpdate().
			Set("status", string(jobs.StatePending)).
			Set("attempts", nextAttempts).
			Set("maxAttempts", nextMax).
			Set("lastError", "").
			Set("leaseToken", "").
			Unset("leaseUntil").
			Unset("finishedAt").
			Set("runAt", now).
			Set("updatedAt", now)
		if _, err := col.UpdateOne(txCtx, datastore.Eq("jobId", jobID), upd); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) && doc.DedupeKey != "" {
				return jobs.ErrDuplicateJob
			}
			return err
		}
		doc.Status = string(jobs.StatePending)
		doc.Attempts = nextAttempts
		doc.MaxAttempts = nextMax
		doc.LastError = ""
		doc.LeaseToken = ""
		doc.LeaseUntil = nil
		doc.FinishedAt = nil
		doc.RunAt = now
		doc.UpdatedAt = now
		updated = doc
		return nil
	})
	if err != nil {
		return jobs.Record{}, err
	}
	if notFound {
		return jobs.Record{}, jobs.ErrJobNotFound
	}
	if invalidState {
		return jobs.Record{}, jobs.ErrInvalidState
	}
	if s.broker != nil {
		// Best-effort worker wakeup; idle pollers still claim the pending job if broadcast drops.
		_ = s.broker.Publish(ctx, WakeChannel(updated.Queue), []byte("1"))
	}
	return toRecord(updated), nil
}

func toRecord(doc jobDocument) jobs.Record {
	var finished *time.Time
	if doc.FinishedAt != nil {
		t := doc.FinishedAt.UTC()
		finished = &t
	}
	var result json.RawMessage
	if strings.TrimSpace(doc.ResultJSON) != "" {
		result = json.RawMessage(doc.ResultJSON)
	}
	var checkpoint json.RawMessage
	if strings.TrimSpace(doc.CheckpointJSON) != "" {
		checkpoint = json.RawMessage(doc.CheckpointJSON)
	}
	return jobs.Record{
		ID:          doc.JobID,
		Queue:       doc.Queue,
		Kind:        doc.Kind,
		DedupeKey:   doc.DedupeKey,
		State:       jobs.State(doc.Status),
		Attempts:    doc.Attempts,
		MaxAttempts: doc.MaxAttempts,
		ProgressPct: doc.ProgressPct,
		Stage:       doc.Stage,
		LastError:   doc.LastError,
		Result:      result,
		Checkpoint:  checkpoint,
		RunAt:       doc.RunAt.UTC(),
		CreatedAt:   doc.CreatedAt.UTC(),
		UpdatedAt:   doc.UpdatedAt.UTC(),
		FinishedAt:  finished,
	}
}

// Claim atomically claims the highest-priority due pending job or reclaims an expired running lease.
func (s *Store) Claim(ctx context.Context, targetQueue string, defaultLease time.Duration, kindLeases map[string]time.Duration) (queue.ClaimedJob, bool, error) {
	targetQueue = strings.TrimSpace(targetQueue)
	if targetQueue == "" {
		return queue.ClaimedJob{}, false, errInvalidRequest
	}
	if defaultLease <= 0 {
		return queue.ClaimedJob{}, false, errInvalidLease
	}
	st, err := s.ds()
	if err != nil {
		return queue.ClaimedJob{}, false, err
	}
	col := st.Collection(JobsCollection)

	for range maxManualSkipLoops {
		now := s.now()
		conds := []datastore.Filter{
			datastore.Eq("queue", targetQueue),
			datastore.Or(
				datastore.And(
					datastore.Eq("status", string(jobs.StatePending)),
					datastore.Lte("runAt", now),
				),
				datastore.And(
					datastore.Eq("status", string(jobs.StateRunning)),
					datastore.Exists("leaseUntil", true),
					datastore.Lte("leaseUntil", now),
				),
			),
		}
		if len(kindLeases) > 0 {
			kinds := slices.Sorted(maps.Keys(kindLeases))
			conds = append(conds, datastore.In("kind", kinds...))
		}
		filter := datastore.And(conds...)

		var candidate struct {
			JobID string `ds:"jobId"`
		}
		found, err := col.FindOne(ctx, filter, &candidate,
			datastore.WithOneSort(datastore.Desc("priority"), datastore.Asc("runAt"), datastore.Asc("createdAt")),
			datastore.WithOnePrimaryRead(),
		)
		if err != nil || !found {
			return queue.ClaimedJob{}, false, err
		}
		var claimed queue.ClaimedJob
		var gotClaim, transitionedManual bool
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			if err := col.LockForUpdate(txCtx, datastore.Eq("jobId", candidate.JobID)); err != nil {
				return err
			}
			// Re-read under lock to verify no concurrent worker claimed it first.
			var locked jobDocument
			ok, err := col.FindOne(txCtx, datastore.And(datastore.Eq("jobId", candidate.JobID), filter), &locked, datastore.WithOnePrimaryRead())
			if err != nil || !ok {
				return err
			}
			if locked.Attempts >= locked.MaxAttempts {
				_, err = col.UpdateOne(txCtx, datastore.Eq("jobId", locked.JobID),
					datastore.NewUpdate().
						Set("status", string(jobs.StateManual)).
						Set("leaseToken", "").
						Unset("leaseUntil").
						Set("lastError", "lease expired after max attempts").
						Set("finishedAt", now).
						Set("updatedAt", now),
				)
				if err != nil {
					return err
				}
				transitionedManual = true
				return nil
			}
			leaseDur := defaultLease
			if kd := kindLeases[locked.Kind]; kd > 0 {
				leaseDur = kd
			}
			token := newRandomToken()
			leaseUntil := now.Add(leaseDur)
			nextAttempts := locked.Attempts + 1
			_, err = col.UpdateOne(txCtx, datastore.Eq("jobId", locked.JobID),
				datastore.NewUpdate().
					Set("status", string(jobs.StateRunning)).
					Set("leaseToken", token).
					Set("leaseUntil", leaseUntil).
					Set("attempts", nextAttempts).
					Unset("finishedAt").
					Set("updatedAt", now),
			)
			if err != nil {
				return err
			}
			var cp json.RawMessage
			if strings.TrimSpace(locked.CheckpointJSON) != "" {
				cp = json.RawMessage(locked.CheckpointJSON)
			}
			claimed = queue.ClaimedJob{
				JobID:       locked.JobID,
				Queue:       locked.Queue,
				Kind:        locked.Kind,
				DedupeKey:   locked.DedupeKey,
				Payload:     slices.Clone(locked.Payload),
				Checkpoint:  cp,
				Attempt:     nextAttempts,
				MaxAttempts: locked.MaxAttempts,
				LeaseToken:  token,
				LeaseUntil:  leaseUntil,
			}
			gotClaim = true
			return nil
		})
		if err != nil {
			return queue.ClaimedJob{}, false, err
		}
		if gotClaim {
			return claimed, true, nil
		}
		if transitionedManual {
			continue
		}
		return queue.ClaimedJob{}, false, nil
	}
	return queue.ClaimedJob{}, false, nil
}

func (s *Store) activeLeaseFilter(jobID, leaseToken string, now time.Time) datastore.Filter {
	return datastore.And(
		datastore.Eq("jobId", jobID),
		datastore.Eq("status", string(jobs.StateRunning)),
		datastore.Eq("leaseToken", leaseToken),
		datastore.Exists("leaseUntil", true),
		datastore.Gt("leaseUntil", now),
	)
}

func (s *Store) ExtendLease(ctx context.Context, jobID, leaseToken string, leaseDur time.Duration, progressPct int, stage string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	if leaseDur <= 0 {
		return false, errInvalidLease
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	now := s.now()
	upd := datastore.NewUpdate().
		Set("leaseUntil", now.Add(leaseDur)).
		Set("updatedAt", now)
	if progressPct >= 0 {
		if progressPct > 100 {
			progressPct = 100
		}
		upd = upd.Set("progressPct", progressPct)
	}
	if stage != "" {
		upd = upd.Set("stage", stage)
	}
	matched, err := st.Collection(JobsCollection).UpdateOne(ctx, s.activeLeaseFilter(jobID, leaseToken, now), upd)
	return matched == 1, err
}

const (
	maxResultBytes     = 16 * 1024
	maxCheckpointBytes = 32 * 1024
)

func (s *Store) SetResult(ctx context.Context, jobID, leaseToken, resultJSON string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	trimmed := strings.TrimSpace(resultJSON)
	if len(trimmed) > maxResultBytes {
		trimmed = trimmed[:maxResultBytes]
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	now := s.now()
	matched, err := st.Collection(JobsCollection).UpdateOne(ctx, s.activeLeaseFilter(jobID, leaseToken, now),
		datastore.NewUpdate().
			Set("resultJson", trimmed).
			Set("updatedAt", now),
	)
	return matched == 1, err
}

// SaveCheckpoint persists a resumable JSON checkpoint guarded by the active worker lease.
func (s *Store) SaveCheckpoint(ctx context.Context, jobID, leaseToken, checkpointJSON string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	trimmed := strings.TrimSpace(checkpointJSON)
	if len(trimmed) > maxCheckpointBytes {
		return false, errInvalidRequest
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	now := s.now()
	matched, err := st.Collection(JobsCollection).UpdateOne(ctx, s.activeLeaseFilter(jobID, leaseToken, now),
		datastore.NewUpdate().
			Set("checkpointJson", trimmed).
			Set("updatedAt", now),
	)
	return matched == 1, err
}

func (s *Store) Complete(ctx context.Context, jobID, leaseToken string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	now := s.now()
	matched, err := st.Collection(JobsCollection).UpdateOne(ctx, s.activeLeaseFilter(jobID, leaseToken, now),
		datastore.NewUpdate().
			Set("status", string(jobs.StateSucceeded)).
			Set("progressPct", 100).
			Set("leaseToken", "").
			Unset("leaseUntil").
			Set("lastError", "").
			Set("finishedAt", now).
			Set("updatedAt", now),
	)
	return matched == 1, err
}

func (s *Store) Fail(ctx context.Context, jobID, leaseToken, errMsg string, backoff time.Duration, maxAttempts int) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	col := st.Collection(JobsCollection)
	var updated bool
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		now := s.now()
		f := s.activeLeaseFilter(jobID, leaseToken, now)
		var doc jobDocument
		found, err := col.FindOne(txCtx, f, &doc, datastore.WithOnePrimaryRead())
		if err != nil || !found {
			return err
		}
		limit := doc.MaxAttempts
		if maxAttempts > 0 {
			limit = maxAttempts
		}
		upd := datastore.NewUpdate().
			Set("leaseToken", "").
			Unset("leaseUntil").
			Set("lastError", truncateError(errMsg)).
			Set("updatedAt", now)
		if doc.Attempts >= limit {
			upd = upd.Set("status", string(jobs.StateManual)).Set("finishedAt", now)
		} else {
			nextRun := now
			if backoff > 0 {
				nextRun = now.Add(backoff)
			}
			upd = upd.Set("status", string(jobs.StatePending)).Set("runAt", nextRun).Unset("finishedAt")
		}
		matched, err := col.UpdateOne(txCtx, f, upd)
		updated = matched == 1
		return err
	})
	return updated, err
}

func (s *Store) ReleaseLease(ctx context.Context, jobID, leaseToken string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	st, err := s.ds()
	if err != nil {
		return false, err
	}
	col := st.Collection(JobsCollection)
	var released bool
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		now := s.now()
		f := datastore.And(
			datastore.Eq("jobId", jobID),
			datastore.Eq("status", string(jobs.StateRunning)),
			datastore.Eq("leaseToken", leaseToken),
		)
		var doc jobDocument
		found, err := col.FindOne(txCtx, f, &doc, datastore.WithOnePrimaryRead())
		if err != nil || !found {
			return err
		}
		nextAttempts := max(0, doc.Attempts-1)
		matched, err := col.UpdateOne(txCtx, f,
			datastore.NewUpdate().
				Set("status", string(jobs.StatePending)).
				Set("leaseToken", "").
				Unset("leaseUntil").
				Set("runAt", now).
				Set("attempts", nextAttempts).
				Set("updatedAt", now),
		)
		released = matched == 1
		return err
	})
	return released, err
}

func (s *Store) EnsureScheduleDue(ctx context.Context, spec jobs.ScheduleSpec, now time.Time) (string, bool, error) {
	id := strings.TrimSpace(spec.ID)
	kind := strings.TrimSpace(spec.Kind)
	cronExpr := strings.TrimSpace(spec.CronExpr)
	if id == "" || kind == "" {
		return "", false, errInvalidSchedule
	}
	var cronSched cron.Schedule
	if cronExpr != "" {
		parsed, err := cron.ParseStandard(cronExpr)
		if err != nil {
			return "", false, errInvalidSchedule
		}
		cronSched = parsed
	} else if spec.Interval < time.Millisecond {
		return "", false, errInvalidSchedule
	}
	targetQueue := strings.TrimSpace(spec.Queue)
	if targetQueue == "" {
		targetQueue = jobs.QueueGeneral
	}
	if now.IsZero() {
		now = s.now()
	}
	now = now.UTC()
	var nextRunAt time.Time
	var intervalMs int64
	if cronSched != nil {
		nextRunAt = cronSched.Next(now)
	} else {
		intervalMs = spec.Interval.Milliseconds()
		nextRunAt = now.Add(spec.Interval)
	}

	st, err := s.ds()
	if err != nil {
		return "", false, err
	}
	schedulesCol := st.Collection(SchedulesCollection)

	var prev scheduleDocument
	found, err := schedulesCol.FindOneAndUpdate(ctx,
		datastore.And(datastore.Eq("scheduleId", id), datastore.Lte("nextRunAt", now)),
		datastore.NewUpdate().
			Set("queue", targetQueue).
			Set("kind", kind).
			Set("intervalMs", intervalMs).
			Set("cronExpr", cronExpr).
			Set("lastRunAt", now).
			Set("nextRunAt", nextRunAt).
			Set("updatedAt", now),
		&prev,
		datastore.WithReturnAfter(false),
	)
	if err != nil {
		return "", false, err
	}
	claimed := found
	if !claimed {
		insErr := schedulesCol.Insert(ctx, scheduleDocument{
			ScheduleID: id,
			Queue:      targetQueue,
			Kind:       kind,
			IntervalMs: intervalMs,
			CronExpr:   cronExpr,
			LastRunAt:  &now,
			NextRunAt:  nextRunAt,
			UpdatedAt:  now,
		})
		if insErr == nil {
			claimed = true
		} else if !errors.Is(insErr, datastore.ErrDuplicateKey) {
			return "", false, insErr
		}
	}
	if !claimed {
		return "", false, nil
	}

	runAt := now
	if wallNow := s.now(); runAt.After(wallNow) {
		runAt = wallNow
	}
	jobID, err := s.Enqueue(ctx, jobs.Request{
		Queue:     targetQueue,
		Kind:      kind,
		DedupeKey: "schedule:" + id,
		Payload:   spec.Payload,
		RunAt:     runAt,
	})
	if errors.Is(err, jobs.ErrDuplicateJob) {
		return "", false, nil
	}
	if err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = schedulesCol.UpdateOne(rollbackCtx,
			datastore.And(datastore.Eq("scheduleId", id), datastore.Eq("nextRunAt", nextRunAt)),
			datastore.NewUpdate().Set("nextRunAt", now),
		)
		return "", false, err
	}
	_, _ = schedulesCol.UpdateOne(ctx,
		datastore.And(datastore.Eq("scheduleId", id), datastore.Eq("nextRunAt", nextRunAt)),
		datastore.NewUpdate().Set("lastJobId", jobID),
	)
	return jobID, true, nil
}

func (s *Store) ListSchedules(ctx context.Context) ([]jobs.ScheduleRecord, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[scheduleDocument](
		ctx,
		st.Collection(SchedulesCollection),
		datastore.All(),
		datastore.WithSort(datastore.Asc("scheduleId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]jobs.ScheduleRecord, 0, len(docs))
	for _, d := range docs {
		var lastRun *time.Time
		if d.LastRunAt != nil {
			t := d.LastRunAt.UTC()
			lastRun = &t
		}
		out = append(out, jobs.ScheduleRecord{
			ScheduleID: d.ScheduleID,
			Queue:      d.Queue,
			Kind:       d.Kind,
			IntervalMs: d.IntervalMs,
			CronExpr:   d.CronExpr,
			LastRunAt:  lastRun,
			NextRunAt:  d.NextRunAt.UTC(),
			LastJobID:  d.LastJobID,
			UpdatedAt:  d.UpdatedAt.UTC(),
		})
	}
	return out, nil
}

func (s *Store) ListJobs(ctx context.Context, filter jobs.ListJobsFilter) ([]jobs.Record, int64, error) {
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var conds []datastore.Filter
	if q := strings.TrimSpace(filter.Queue); q != "" {
		conds = append(conds, datastore.Eq("queue", q))
	}
	if k := strings.TrimSpace(filter.Kind); k != "" {
		conds = append(conds, datastore.Eq("kind", k))
	}
	if stVal := strings.TrimSpace(string(filter.State)); stVal != "" {
		conds = append(conds, datastore.Eq("status", stVal))
	}
	f := datastore.And(conds...)
	col := st.Collection(JobsCollection)
	total, err := col.Count(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[jobDocument](
		ctx,
		col,
		f,
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("jobId")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]jobs.Record, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRecord(d))
	}
	return out, total, nil
}

// RegisterMissingSchedules inserts initial schedule metadata rows in a single batch
// for any registered schedule IDs not yet persisted, making them immediately visible
// to ListSchedules and TriggerSchedule on fresh installs without running them prematurely.
func (s *Store) RegisterMissingSchedules(ctx context.Context, specs []jobs.ScheduleSpec, nextRuns []time.Time, now time.Time) error {
	if len(specs) == 0 || len(specs) != len(nextRuns) {
		return nil
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	docs := make([]any, 0, len(specs))
	for i, spec := range specs {
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			continue
		}
		docs = append(docs, scheduleDocument{
			ScheduleID: id,
			Queue:      spec.Queue,
			Kind:       spec.Kind,
			IntervalMs: spec.Interval.Milliseconds(),
			CronExpr:   strings.TrimSpace(spec.CronExpr),
			NextRunAt:  nextRuns[i].UTC(),
			UpdatedAt:  now.UTC(),
		})
	}
	if len(docs) == 0 {
		return nil
	}
	if err := datastore.InsertBatch(ctx, st, SchedulesCollection, docs); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			// Concurrent replica raced on cold boot; insert any still-missing rows individually.
			col := st.Collection(SchedulesCollection)
			for _, d := range docs {
				if insErr := col.Insert(ctx, d); insErr != nil && !errors.Is(insErr, datastore.ErrDuplicateKey) {
					return insErr
				}
			}
			return nil
		}
		return err
	}
	return nil
}

func (s *Store) TriggerSchedule(ctx context.Context, scheduleID string) (string, error) {
	id := strings.TrimSpace(scheduleID)
	if id == "" {
		return "", jobs.ErrScheduleNotFound
	}
	st, err := s.ds()
	if err != nil {
		return "", err
	}
	col := st.Collection(SchedulesCollection)
	var doc scheduleDocument
	found, err := col.FindOne(ctx, datastore.Eq("scheduleId", id), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return "", err
	}
	if !found {
		return "", jobs.ErrScheduleNotFound
	}
	now := s.now()
	jobID, _, err := s.EnqueueIdempotent(ctx, jobs.Request{
		Queue:     doc.Queue,
		Kind:      doc.Kind,
		DedupeKey: "schedule:" + doc.ScheduleID,
		RunAt:     now,
		Priority:  10,
	})
	if err != nil {
		return "", err
	}
	_, _ = col.UpdateOne(ctx, datastore.Eq("scheduleId", doc.ScheduleID),
		datastore.NewUpdate().
			Set("lastRunAt", now).
			Set("lastJobId", jobID).
			Set("updatedAt", now),
	)
	return jobID, nil
}
