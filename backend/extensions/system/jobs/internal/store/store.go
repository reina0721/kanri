package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/queue"
	"github.com/robfig/cron/v3"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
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
	JobID       string     `bson:"jobId"`
	Queue       string     `bson:"queue"`
	Kind        string     `bson:"kind"`
	DedupeKey   string     `bson:"dedupeKey,omitempty"`
	Payload     []byte     `bson:"payload,omitempty"`
	Status      string     `bson:"status"`
	Priority    int        `bson:"priority"`
	Attempts    int        `bson:"attempts"`
	MaxAttempts int        `bson:"maxAttempts"`
	ProgressPct int        `bson:"progressPct"`
	Stage       string     `bson:"stage,omitempty"`
	LastError   string     `bson:"lastError,omitempty"`
	LeaseToken  string     `bson:"leaseToken,omitempty"`
	LeaseUntil  *time.Time `bson:"leaseUntil,omitempty"`
	RunAt       time.Time  `bson:"runAt"`
	CreatedAt   time.Time  `bson:"createdAt"`
	UpdatedAt   time.Time  `bson:"updatedAt"`
	FinishedAt  *time.Time `bson:"finishedAt,omitempty"`
}

type scheduleDocument struct {
	ScheduleID string     `bson:"scheduleId"`
	Queue      string     `bson:"queue"`
	Kind       string     `bson:"kind"`
	IntervalMs int64      `bson:"intervalMs"`
	CronExpr   string     `bson:"cronExpr,omitempty"`
	LastRunAt  *time.Time `bson:"lastRunAt,omitempty"`
	NextRunAt  time.Time  `bson:"nextRunAt"`
	LastJobID  string     `bson:"lastJobId,omitempty"`
	UpdatedAt  time.Time  `bson:"updatedAt"`
}

// Store implements durable MongoDB-backed job queuing, leasing, and scheduling.
type Store struct {
	conn               dbconn.Connection
	clock              clock.Source
	defaultMaxAttempts int
}

// New creates a job store bound to the shared database connection publication.
func New(conn dbconn.Connection, clk clock.Source) *Store {
	return &Store{
		conn:               conn,
		clock:              clk,
		defaultMaxAttempts: DefaultMaxAttempts,
	}
}

func primaryMajorityDatabase(conn dbconn.Connection) (*mongo.Database, error) {
	if conn == nil {
		return nil, jobs.ErrUnavailable
	}
	db := dbconn.Database(conn)
	if db == nil {
		return nil, jobs.ErrUnavailable
	}
	return db.Client().Database(
		db.Name(),
		options.Database().
			SetReadPreference(readpref.Primary()).
			SetReadConcern(readconcern.Majority()).
			SetWriteConcern(writeconcern.Majority()),
	), nil
}

// independent forces an implicit session so background worker operations never
// inherit an unrelated caller transaction session.
func independent(ctx context.Context) context.Context {
	return mongo.NewSessionContext(ctx, nil)
}

func (s *Store) database() (*mongo.Database, error) {
	if s == nil {
		return nil, jobs.ErrUnavailable
	}
	return primaryMajorityDatabase(s.conn)
}

// callerCollection respects an active transaction on the same client if present,
// otherwise enforces Primary read preference and Majority read/write concern.
func (s *Store) callerCollection(ctx context.Context, name string) (*mongo.Collection, error) {
	if s == nil || s.conn == nil {
		return nil, jobs.ErrUnavailable
	}
	base := dbconn.Database(s.conn)
	if base == nil {
		return nil, jobs.ErrUnavailable
	}
	if sess := mongo.SessionFromContext(ctx); sess != nil && sess.Client() == base.Client() && sess.TransactionRunning() {
		return base.Collection(name), nil
	}
	db, err := primaryMajorityDatabase(s.conn)
	if err != nil {
		return nil, err
	}
	return db.Collection(name), nil
}

func newRandomToken() string {
	var raw [16]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails on supported Go 1.24+ platforms.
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
	if s == nil {
		return jobs.ErrUnavailable
	}
	return EnsureIndexes(ctx, s.conn)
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

	col, err := s.callerCollection(ctx, JobsCollection)
	if err != nil {
		return "", err
	}

	now := clock.Now(s.clock).UTC()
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

	if _, err := col.InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) && dedupeKey != "" {
			return "", jobs.ErrDuplicateJob
		}
		return "", err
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
		col, colErr := s.callerCollection(ctx, JobsCollection)
		if colErr != nil {
			return "", false, colErr
		}
		var existing struct {
			JobID string `bson:"jobId"`
		}
		filter := bson.M{
			"dedupeKey": dedupeKey,
			"status":    bson.M{"$in": bson.A{string(jobs.StatePending), string(jobs.StateRunning)}},
		}
		findErr := col.FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"jobId": 1})).Decode(&existing)
		if findErr == nil {
			return existing.JobID, false, nil
		}
		if errors.Is(findErr, mongo.ErrNoDocuments) {
			// Active job finished between insert conflict and lookup; retry once.
			continue
		}
		return "", false, findErr
	}
	return "", false, jobs.ErrDuplicateJob
}

// CancelByDedupe cancels any pending or running job matching dedupeKey, fencing
// out active leases and releasing the dedupe key for future jobs.
func (s *Store) CancelByDedupe(ctx context.Context, dedupeKey string) error {
	dedupeKey = strings.TrimSpace(dedupeKey)
	if dedupeKey == "" {
		return errInvalidDedupeKey
	}
	col, err := s.callerCollection(ctx, JobsCollection)
	if err != nil {
		return err
	}
	filter := bson.M{
		"dedupeKey": dedupeKey,
		"status":    bson.M{"$in": bson.A{string(jobs.StatePending), string(jobs.StateRunning)}},
	}
	update := bson.A{
		bson.M{"$set": bson.M{
			"status":     string(jobs.StateCanceled),
			"leaseToken": "",
			"leaseUntil": nil,
			"finishedAt": "$$NOW",
			"updatedAt":  "$$NOW",
		}},
	}
	_, err = col.UpdateMany(ctx, filter, update)
	return err
}

// GetStatus returns the current durable record for jobID.
func (s *Store) GetStatus(ctx context.Context, jobID string) (jobs.Record, bool, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return jobs.Record{}, false, nil
	}
	col, err := s.callerCollection(ctx, JobsCollection)
	if err != nil {
		return jobs.Record{}, false, err
	}
	var doc jobDocument
	err = col.FindOne(ctx, bson.M{"jobId": jobID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return jobs.Record{}, false, nil
	}
	if err != nil {
		return jobs.Record{}, false, err
	}
	return toRecord(doc), true, nil
}

func toRecord(doc jobDocument) jobs.Record {
	var finished *time.Time
	if doc.FinishedAt != nil {
		t := doc.FinishedAt.UTC()
		finished = &t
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
		RunAt:       doc.RunAt.UTC(),
		CreatedAt:   doc.CreatedAt.UTC(),
		UpdatedAt:   doc.UpdatedAt.UTC(),
		FinishedAt:  finished,
	}
}

func leaseMillisExpr(defaultLease time.Duration, kindLeases map[string]time.Duration) any {
	defaultMs := max(defaultLease.Milliseconds(), int64(1))
	if len(kindLeases) == 0 {
		return defaultMs
	}
	var branches bson.A
	for _, kind := range slices.Sorted(maps.Keys(kindLeases)) {
		d := kindLeases[kind]
		if d <= 0 {
			continue
		}
		branches = append(branches, bson.M{
			"case": bson.M{"$eq": bson.A{"$kind", kind}},
			"then": max(d.Milliseconds(), int64(1)),
		})
	}
	if len(branches) == 0 {
		return defaultMs
	}
	return bson.M{"$switch": bson.M{
		"branches": branches,
		"default":  defaultMs,
	}}
}

// Claim atomically claims the highest-priority due pending job or reclaims an
// expired running lease in targetQueue using server-side $$NOW timestamps.
// Expired running jobs that already exhausted maxAttempts transition to manual.
func (s *Store) Claim(ctx context.Context, targetQueue string, defaultLease time.Duration, kindLeases map[string]time.Duration) (queue.ClaimedJob, bool, error) {
	targetQueue = strings.TrimSpace(targetQueue)
	if targetQueue == "" {
		return queue.ClaimedJob{}, false, errInvalidRequest
	}
	if defaultLease <= 0 {
		return queue.ClaimedJob{}, false, errInvalidLease
	}
	db, err := s.database()
	if err != nil {
		return queue.ClaimedJob{}, false, err
	}
	col := db.Collection(JobsCollection)
	opCtx := independent(ctx)

	filter := bson.M{
		"queue": targetQueue,
		"$or": bson.A{
			bson.M{
				"status": string(jobs.StatePending),
				"runAt":  bson.M{"$type": "date"},
				"$expr":  bson.M{"$lte": bson.A{"$runAt", "$$NOW"}},
			},
			bson.M{
				"status":     string(jobs.StateRunning),
				"leaseUntil": bson.M{"$type": "date"},
				"$expr":      bson.M{"$lte": bson.A{"$leaseUntil", "$$NOW"}},
			},
		},
	}
	if len(kindLeases) > 0 {
		kinds := slices.Sorted(maps.Keys(kindLeases))
		filter["kind"] = bson.M{"$in": kinds}
	}

	leaseMs := leaseMillisExpr(defaultLease, kindLeases)
	exhausted := bson.M{"$gte": bson.A{"$attempts", "$maxAttempts"}}
	choose := func(over, otherwise any) bson.M {
		return bson.M{"$cond": bson.A{exhausted, over, otherwise}}
	}

	findOpts := options.FindOneAndUpdate().
		SetSort(bson.D{{Key: "priority", Value: -1}, {Key: "runAt", Value: 1}, {Key: "createdAt", Value: 1}}).
		SetReturnDocument(options.After)

	for range maxManualSkipLoops {
		token := newRandomToken()
		pipeline := bson.A{
			bson.M{"$set": bson.M{
				"status":     choose(string(jobs.StateManual), string(jobs.StateRunning)),
				"leaseToken": choose("", token),
				"leaseUntil": choose(nil, bson.M{"$add": bson.A{"$$NOW", leaseMs}}),
				"attempts":   choose("$attempts", bson.M{"$add": bson.A{"$attempts", 1}}),
				"lastError":  choose("lease expired after max attempts", "$lastError"),
				"finishedAt": choose("$$NOW", nil),
				"updatedAt":  "$$NOW",
			}},
		}
		var doc jobDocument
		err := col.FindOneAndUpdate(opCtx, filter, pipeline, findOpts).Decode(&doc)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return queue.ClaimedJob{}, false, nil
		}
		if err != nil {
			return queue.ClaimedJob{}, false, err
		}
		if doc.Status == string(jobs.StateManual) {
			// Exhausted lease transitioned to dead-letter; try claiming next due job.
			continue
		}
		var leaseUntil time.Time
		if doc.LeaseUntil != nil {
			leaseUntil = doc.LeaseUntil.UTC()
		}
		return queue.ClaimedJob{
			JobID:       doc.JobID,
			Queue:       doc.Queue,
			Kind:        doc.Kind,
			DedupeKey:   doc.DedupeKey,
			Payload:     slices.Clone(doc.Payload),
			Attempt:     doc.Attempts,
			MaxAttempts: doc.MaxAttempts,
			LeaseToken:  doc.LeaseToken,
			LeaseUntil:  leaseUntil,
		}, true, nil
	}
	return queue.ClaimedJob{}, false, nil
}

func activeLeaseFilter(jobID, leaseToken string) bson.M {
	return bson.M{
		"jobId":      jobID,
		"status":     string(jobs.StateRunning),
		"leaseToken": leaseToken,
		"leaseUntil": bson.M{"$type": "date"},
		"$expr":      bson.M{"$gt": bson.A{"$leaseUntil", "$$NOW"}},
	}
}

// ExtendLease renews an active fenced lease and optionally updates progressPct
// (when >= 0) and stage. Returns false if the lease expired or was fenced out.
func (s *Store) ExtendLease(ctx context.Context, jobID, leaseToken string, leaseDur time.Duration, progressPct int, stage string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	if leaseDur <= 0 {
		return false, errInvalidLease
	}
	db, err := s.database()
	if err != nil {
		return false, err
	}
	setFields := bson.M{
		"leaseUntil": bson.M{"$add": bson.A{"$$NOW", max(leaseDur.Milliseconds(), int64(1))}},
		"updatedAt":  "$$NOW",
	}
	if progressPct >= 0 {
		if progressPct > 100 {
			progressPct = 100
		}
		setFields["progressPct"] = progressPct
		if stage != "" {
			setFields["stage"] = stage
		}
	} else if stage != "" {
		setFields["stage"] = stage
	}
	res, err := db.Collection(JobsCollection).UpdateOne(
		independent(ctx),
		activeLeaseFilter(jobID, leaseToken),
		bson.A{bson.M{"$set": setFields}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// Complete marks a fenced running job succeeded and releases its active dedupe key.
func (s *Store) Complete(ctx context.Context, jobID, leaseToken string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	db, err := s.database()
	if err != nil {
		return false, err
	}
	update := bson.A{
		bson.M{"$set": bson.M{
			"status":      string(jobs.StateSucceeded),
			"progressPct": 100,
			"leaseToken":  "",
			"leaseUntil":  nil,
			"lastError":   "",
			"finishedAt":  "$$NOW",
			"updatedAt":   "$$NOW",
		}},
	}
	res, err := db.Collection(JobsCollection).UpdateOne(independent(ctx), activeLeaseFilter(jobID, leaseToken), update)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// Fail settles a failed attempt: retries via pending with backoff when attempts
// remain, or dead-letters to manual once attempts reach maxAttempts.
func (s *Store) Fail(ctx context.Context, jobID, leaseToken, errMsg string, backoff time.Duration, maxAttempts int) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	db, err := s.database()
	if err != nil {
		return false, err
	}
	var maxExpr any = "$maxAttempts"
	if maxAttempts > 0 {
		maxExpr = maxAttempts
	}
	exhausted := bson.M{"$gte": bson.A{"$attempts", maxExpr}}
	choose := func(over, otherwise any) bson.M {
		return bson.M{"$cond": bson.A{exhausted, over, otherwise}}
	}
	var nextRunAt any = "$$NOW"
	if backoff > 0 {
		nextRunAt = bson.M{"$add": bson.A{"$$NOW", backoff.Milliseconds()}}
	}
	update := bson.A{
		bson.M{"$set": bson.M{
			"status":     choose(string(jobs.StateManual), string(jobs.StatePending)),
			"leaseToken": "",
			"leaseUntil": nil,
			"lastError":  truncateError(errMsg),
			"runAt":      choose("$runAt", nextRunAt),
			"finishedAt": choose("$$NOW", nil),
			"updatedAt":  "$$NOW",
		}},
	}
	res, err := db.Collection(JobsCollection).UpdateOne(independent(ctx), activeLeaseFilter(jobID, leaseToken), update)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// ReleaseLease returns an interrupted running job back to pending immediately
// without burning its retry budget so another worker can pick it up right away.
func (s *Store) ReleaseLease(ctx context.Context, jobID, leaseToken string) (bool, error) {
	if jobID == "" || leaseToken == "" {
		return false, nil
	}
	db, err := s.database()
	if err != nil {
		return false, err
	}
	filter := bson.M{
		"jobId":      jobID,
		"status":     string(jobs.StateRunning),
		"leaseToken": leaseToken,
	}
	update := bson.A{
		bson.M{"$set": bson.M{
			"status":     string(jobs.StatePending),
			"leaseToken": "",
			"leaseUntil": nil,
			"runAt":      "$$NOW",
			"attempts":   bson.M{"$max": bson.A{0, bson.M{"$subtract": bson.A{"$attempts", 1}}}},
			"updatedAt":  "$$NOW",
		}},
	}
	res, err := db.Collection(JobsCollection).UpdateOne(independent(ctx), filter, update)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// EnsureScheduleDue atomically advances a recurring schedule when due and
// enqueues its job with a schedule-scoped active dedupeKey to prevent pile-ups.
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
		now = clock.Now(s.clock)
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

	db, err := s.database()
	if err != nil {
		return "", false, err
	}
	opCtx := independent(ctx)
	schedulesCol := db.Collection(SchedulesCollection)

	// Step 1: atomically claim an existing due schedule slot.
	dueFilter := bson.M{
		"scheduleId": id,
		"nextRunAt":  bson.M{"$lte": now},
	}
	dueUpdate := bson.M{
		"$set": bson.M{
			"queue":      targetQueue,
			"kind":       kind,
			"intervalMs": intervalMs,
			"cronExpr":   cronExpr,
			"lastRunAt":  now,
			"nextRunAt":  nextRunAt,
			"updatedAt":  now,
		},
	}
	var prev scheduleDocument
	err = schedulesCol.FindOneAndUpdate(opCtx, dueFilter, dueUpdate, options.FindOneAndUpdate().SetReturnDocument(options.Before)).Decode(&prev)
	claimed := false
	switch {
	case err == nil:
		claimed = true
	case errors.Is(err, mongo.ErrNoDocuments):
		// Either first-ever run or not yet due; race-safe insert decides.
		doc := scheduleDocument{
			ScheduleID: id,
			Queue:      targetQueue,
			Kind:       kind,
			IntervalMs: intervalMs,
			CronExpr:   cronExpr,
			LastRunAt:  &now,
			NextRunAt:  nextRunAt,
			UpdatedAt:  now,
		}
		_, insErr := schedulesCol.InsertOne(opCtx, doc)
		if insErr == nil {
			claimed = true
		} else if !mongo.IsDuplicateKeyError(insErr) {
			return "", false, insErr
		}
	default:
		return "", false, err
	}
	if !claimed {
		return "", false, nil
	}

	// A due scheduled run must be immediately claimable against server $$NOW even
	// when tests supply a forward-shifted clock timestamp to advance schedules.
	runAt := now
	if wallNow := time.Now().UTC(); runAt.After(wallNow) {
		runAt = wallNow
	}
	jobID, err := s.Enqueue(opCtx, jobs.Request{
		Queue:     targetQueue,
		Kind:      kind,
		DedupeKey: "schedule:" + id,
		Payload:   spec.Payload,
		RunAt:     runAt,
	})
	if errors.Is(err, jobs.ErrDuplicateJob) {
		// Previous scheduled execution is still pending or running; avoid backlog pile-up.
		return "", false, nil
	}
	if err != nil {
		// Roll back nextRunAt so the next tick retries promptly after transient failures.
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = schedulesCol.UpdateOne( // Best-effort schedule rollback; if it fails, next interval still triggers cleanly.
			rollbackCtx,
			bson.M{"scheduleId": id, "nextRunAt": nextRunAt},
			bson.M{"$set": bson.M{"nextRunAt": now}},
		)
		return "", false, err
	}

	_, _ = schedulesCol.UpdateOne( // Best-effort audit pointer update; the durable job is already enqueued.
		opCtx,
		bson.M{"scheduleId": id, "nextRunAt": nextRunAt},
		bson.M{"$set": bson.M{"lastJobId": jobID}},
	)
	return jobID, true, nil
}
