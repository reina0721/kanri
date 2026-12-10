package store

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type Settings struct {
	Database, Reader, Role, Journal string
	DeliveryMode                    string // "auto" (default) | "sync_first" | "journal_first"
	Days, Capacity                  int
}

type destination interface {
	put(context.Context, audit.Fact) error
}

type txAwareDestination interface {
	inTx(context.Context) bool
}

type remoteAwareDestination interface {
	isRemote() bool
}

type batchDestination interface {
	putBatch(context.Context, []audit.Fact) error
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
	replayMu      sync.Mutex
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

func (s *Store) Open(ctx context.Context, handle datastore.Handle) error {
	dest, err := setupDatastore(ctx, handle, s.settings, s.clock)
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

	if txa, ok := s.primary.(txAwareDestination); ok && txa.inTx(ctx) {
		err := s.primary.put(ctx, f)
		if err != nil {
			s.alarm(ctx, 3)
			return transactionFailure{err}
		}
		outcome = "staged"
		return nil
	}
	if s.preferJournalFirst() {
		err := s.submit(ctx, journalRequest{fact: f})
		if err == nil {
			outcome = "queued_wal"
			s.alarm(ctx, 0)
			return nil
		}
		if err == errConflict {
			s.alarm(ctx, 3)
			return audit.ErrUnconfirmed
		}
		// If local WAL is full or unavailable, fall through to direct primary write.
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

func (s *Store) preferJournalFirst() bool {
	switch s.settings.DeliveryMode {
	case "journal_first":
		return true
	case "sync_first":
		return false
	default:
		if ra, ok := s.primary.(remoteAwareDestination); ok {
			return ra.isRemote()
		}
		return false
	}
}

// Quiesce drains any pending WAL-queued audit facts to primary storage within ctx's deadline.
func (s *Store) Quiesce(ctx context.Context) error {
	after := ""
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, more, err := s.replayBatch(ctx, after)
		if err != nil {
			if errors.Is(err, errConflict) {
				// Permanently conflicting entries stay quarantined past cursor `next`.
				if !more {
					return nil
				}
				after = next
				continue
			}
			select {
			case <-ctx.Done():
				return errors.Join(err, ctx.Err())
			case <-time.After(50 * time.Millisecond):
				continue
			}
		}
		if !more {
			return nil
		}
		after = next
	}
}

func (s *Store) observe(ctx context.Context, sample telemetry.Sample) {
	defer func() { _ = recover() }()
	s.observer.Record(ctx, sample)
}
