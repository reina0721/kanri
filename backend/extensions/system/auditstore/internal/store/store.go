package store

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Settings struct {
	Database, Reader, Role, Journal string
	Days, Capacity                  int
}

type destination interface {
	put(context.Context, audit.Fact) error
}

type Store struct {
	clock         clock.Source
	requests      chan journalRequest
	admitted      chan struct{}
	closed        chan struct{}
	observer      telemetry.Observer
	settings      Settings
	log           *slog.Logger
	mu            sync.RWMutex
	primary       destination
	journal       *journal
	wake          chan struct{}
	problem       atomic.Uint32
	replayProblem atomic.Bool
}

func New(cfg Settings, log *slog.Logger, observer telemetry.Observer) *Store {
	return NewWithClock(cfg, log, observer, nil)
}
func NewWithClock(cfg Settings, log *slog.Logger, observer telemetry.Observer, source clock.Source) *Store {
	return &Store{clock: source, settings: cfg, log: log, observer: observer, wake: make(chan struct{}, 1), requests: make(chan journalRequest), admitted: make(chan struct{}, 32), closed: make(chan struct{})}
}

// Enabled reports the instance's configured policy without allocating a fact.
func (s *Store) Enabled() bool { return s.settings.Database != "" }

func (s *Store) Open(ctx context.Context, connection dbconn.Connection) error {
	dest, err := setup(ctx, dbconn.Database(connection), s.settings, s.clock)
	if err != nil {
		return err
	}
	j, err := openJournal(s.settings)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.primary, s.journal = dest, j
	s.mu.Unlock()
	return nil
}
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		return nil
	}
	close(s.closed)
	err := s.journal.db.Close()
	s.journal, s.primary = nil, nil
	if err != nil {
		return errJournal
	}
	return nil
}

func (s *Store) alarm(ctx context.Context, state uint32) {
	if state == 0 {
		s.problem.Store(0)
		return
	}
	bit := uint32(1) << (state - 1)
	if s.problem.Or(bit)&bit != 0 || s.log == nil {
		return
	}
	switch state {
	case 1:
		s.log.WarnContext(ctx, "audit fact queued")
	case 2:
		s.log.ErrorContext(ctx, "audit journal full")
	case 3:
		s.log.ErrorContext(ctx, "audit persistence unavailable")
	}
}

// transactionFailure retains the driver's labeled cause for transaction retries.
// An owning recorder can detect that an alarm has already been raised.
type transactionFailure struct{ cause error }

func (transactionFailure) Error() string        { return audit.ErrUnconfirmed.Error() }
func (transactionFailure) Is(target error) bool { return target == audit.ErrUnconfirmed }
func (e transactionFailure) Unwrap() error      { return e.cause }

func (s *Store) Store(ctx context.Context, f audit.Fact) error {
	if !s.Enabled() {
		return audit.ErrDisabled
	}
	outcome := "unconfirmed"
	if s.observer != nil {
		started := time.Now()
		defer func() {
			s.observe(ctx, telemetry.Sample{Signal: "audit.delivery", Operation: "persist", Outcome: outcome, Duration: time.Since(started)})
		}()
	}
	if !f.Valid() {
		s.alarm(ctx, 3)
		return audit.ErrUnconfirmed
	}
	f.OccurredAt = f.OccurredAt.UTC()
	if !s.mu.TryRLock() {
		s.alarm(ctx, 3)
		return audit.ErrUnconfirmed
	}
	defer s.mu.RUnlock()
	if s.primary == nil || s.journal == nil {
		s.alarm(ctx, 3)
		return audit.ErrUnconfirmed
	}

	// Strong callers own their transaction. A local receipt cannot confirm
	// an audit write that must roll back with its business change.
	if session := mongo.SessionFromContext(ctx); session != nil && session.TransactionRunning() {
		err := s.primary.put(ctx, f)
		if err != nil {
			s.alarm(ctx, 3)
			return transactionFailure{err}
		}
		// The enclosing transaction owns commit. Never count a staged insert as confirmed.
		outcome = "staged"
		return nil
	}
	budget, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	err := s.primary.put(budget, f)
	cancel()
	if err == nil {
		outcome = "confirmed"
		s.alarm(ctx, 0)
		return nil
	}
	if err == errConflict {
		s.alarm(ctx, 3)
		return audit.ErrUnconfirmed
	}
	if err = s.submit(ctx, journalRequest{fact: f}); err != nil {
		if errors.Is(err, errFull) {
			outcome = "capacity"
			s.alarm(ctx, 2)
		} else {
			s.alarm(ctx, 3)
		}
		return audit.ErrUnconfirmed
	}
	outcome = "queued"
	s.alarm(ctx, 1)
	return nil
}

func (s *Store) observe(ctx context.Context, sample telemetry.Sample) {
	// Observation cannot revoke a durable receipt or stop the replay worker.
	defer func() { _ = recover() }()
	s.observer.Record(ctx, sample)
}
