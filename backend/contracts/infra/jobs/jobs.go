// Package jobs defines vendor-neutral durable background job queue and recurring schedule contracts.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	QueueGeneral = "general"
	QueueMedia   = "media"
	QueueHeavy   = "heavy"
)

var (
	ErrDuplicateJob     = errors.New("job with active dedupe key already exists")
	ErrJobNotFound      = errors.New("job not found")
	ErrScheduleNotFound = errors.New("job schedule not found")
	ErrInvalidState     = errors.New("job state does not permit this operation")
	ErrUnavailable      = errors.New("job queue unavailable")
)

type State string

const (
	StatePending   State = "pending"
	StateRunning   State = "running"
	StateSucceeded State = "succeeded"
	StateFailed    State = "failed"
	StateManual    State = "manual"
	StateCanceled  State = "canceled"
)

type Request struct {
	Queue       string
	Kind        string
	DedupeKey   string
	Payload     []byte
	RunAt       time.Time
	MaxAttempts int
	Priority    int
}

type Record struct {
	ID           string
	Queue        string
	Kind         string
	DedupeKey    string
	State        State
	Attempts     int
	MaxAttempts  int
	ProgressPct  int
	Stage        string
	LastError    string
	Result       json.RawMessage
	Checkpoint   json.RawMessage
	RunAt        time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	FinishedAt   *time.Time
}

type ScheduleRecord struct {
	ScheduleID string
	Queue      string
	Kind       string
	IntervalMs int64
	CronExpr   string
	LastRunAt  *time.Time
	NextRunAt  time.Time
	LastJobID  string
	UpdatedAt  time.Time
}

type ListJobsFilter struct {
	Queue    string
	Kind     string
	State    State
	Page     int
	PageSize int
}

type Enqueuer interface {
	Enqueue(ctx context.Context, req Request) (string, error)
	CancelByDedupe(ctx context.Context, dedupeKey string) error
	GetStatus(ctx context.Context, jobID string) (Record, bool, error)
}

type Inspector interface {
	ListSchedules(ctx context.Context) ([]ScheduleRecord, error)
	ListJobs(ctx context.Context, filter ListJobsFilter) ([]Record, int64, error)
	GetJob(ctx context.Context, jobID string) (Record, bool, error)
	TriggerSchedule(ctx context.Context, scheduleID string) (string, error)
	CancelJob(ctx context.Context, jobID string) (Record, error)
	RetryJob(ctx context.Context, jobID string, resetAttempts bool) (Record, error)
}

type JobContext struct {
	JobID          string
	Queue          string
	Kind           string
	Attempt        int
	Payload        []byte
	Checkpoint     json.RawMessage
	Heartbeat      func(ctx context.Context, progressPct int, stage string) error
	SetResult      func(ctx context.Context, value any) error
	SaveCheckpoint func(ctx context.Context, value any) error
}

type HandlerSpec struct {
	ID     string
	Queue  string
	Kind   string
	Lease  time.Duration
	Handle func(ctx context.Context, job JobContext) error
}

type HandlerSink interface {
	AddHandler(HandlerSpec) error
}

type ScheduleSpec struct {
	ID               string
	Queue            string
	Kind             string
	Interval         time.Duration
	IntervalProvider func(ctx context.Context) time.Duration
	CronExpr         string // optional standard 5-field cron expression; overrides Interval when set
	Payload          []byte
}

type ScheduleSink interface {
	AddSchedule(ScheduleSpec) error
}
