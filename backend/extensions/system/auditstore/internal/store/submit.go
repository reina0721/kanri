package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
)

type journalRequest struct {
	fact        audit.Fact
	remove      string
	removeBatch []string
	ctx         context.Context
	reply       chan error
}

func (s *Store) submit(ctx context.Context, work journalRequest) error {
	// Internal replay compaction (remove/removeBatch) frees journal space and must not
	// be starved by concurrent external Store() writers saturating s.admitted.
	isCompaction := work.remove != "" || len(work.removeBatch) > 0
	if !isCompaction {
		select {
		case s.admitted <- struct{}{}:
			defer func() { <-s.admitted }()
		default:
			return errJournal
		}
	}
	wait, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	work.ctx = wait
	work.reply = make(chan error, 1)
	select {
	case s.requests <- work:
	case <-wait.Done():
		return errJournal
	case <-s.closed:
		return errJournal
	}
	select {
	case err := <-work.reply:
		if wait.Err() != nil {
			return errJournal
		}
		return err
	case <-wait.Done():
		return errJournal
	case <-s.closed:
		return errJournal
	}
}

func (s *Store) RunJournal(ctx context.Context) error {
	return s.runWriter(ctx, func(work journalRequest) error {
		if !s.mu.TryRLock() {
			return errJournal
		}
		defer s.mu.RUnlock()
		if s.journal == nil {
			return errJournal
		}
		if len(work.removeBatch) > 0 {
			return s.journal.confirmBatch(work.removeBatch)
		}
		if work.remove != "" {
			return s.journal.confirm(work.remove)
		}
		return s.journal.add(work.fact)
	})
}

// Only this supervised goroutine writes the journal. A caller can time out
// while the OS is syncing. The durable result still wakes replay in that case.
func (s *Store) runWriter(ctx context.Context, persist func(journalRequest) error) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.closed:
			return nil
		case work := <-s.requests:
			err := errJournal
			if work.ctx.Err() == nil && ctx.Err() == nil {
				err = persist(work)
				if err == nil && work.remove == "" && len(work.removeBatch) == 0 {
					select {
					case s.wake <- struct{}{}:
					default:
					}
				}
			}
			work.reply <- err
		}
	}
}
