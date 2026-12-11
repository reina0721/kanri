package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

func (s *Store) replay(ctx context.Context, after string) (string, error) {
	next, _, err := s.replayBatch(ctx, after)
	return next, err
}

func (s *Store) replayBatch(ctx context.Context, after string) (string, bool, error) {
	s.replayMu.Lock()
	defer s.replayMu.Unlock()

	s.mu.RLock()
	if s.journal == nil || s.primary == nil {
		s.mu.RUnlock()
		return "", false, errJournal
	}
	primaryDest := s.primary
	batch, err := s.journal.batch(after, 32)
	s.mu.RUnlock()
	if err != nil {
		return "", false, errJournal
	}
	if len(batch) == 0 {
		return "", false, nil
	}
	// Fast path: flush all valid pending facts in a single remote RTT when supported,
	// without holding s.mu.RLock() across remote DB I/O or journal compaction submit.
	if bd, ok := primaryDest.(batchDestination); ok && len(batch) > 1 {
		validFacts := make([]audit.Fact, 0, len(batch))
		validIDs := make([]string, 0, len(batch))
		allValid := true
		for _, p := range batch {
			if !p.valid {
				allValid = false
				break
			}
			validFacts = append(validFacts, p.fact)
			validIDs = append(validIDs, p.id)
		}
		if allValid && len(validFacts) > 0 && ctx.Err() == nil {
			started := time.Now()
			attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
			batchErr := bd.putBatch(attempt, validFacts)
			cancel()
			if batchErr == nil {
				if remErr := s.submit(ctx, journalRequest{removeBatch: validIDs}); remErr == nil {
					if s.observer != nil {
						s.observe(ctx, telemetry.Sample{Signal: "audit.replay", Operation: "replay_batch", Outcome: "confirmed", Duration: time.Since(started)})
					}
					s.problem.And(^(uint32(1) << 1))
					// Reset cursor to "" after deleting the batch so any concurrently written
					// out-of-order UUIDv7 at the head of the journal is never skipped.
					if len(batch) < 32 {
						return "", false, nil
					}
					return "", true, nil
				}
			}
			// On conflict or transient batch error, fall through to per-fact replay for exact isolation.
		}
	}
	var failure error
	for _, p := range batch {
		if ctx.Err() != nil {
			return after, true, ctx.Err()
		}
		previous := after
		after = p.id
		if !p.valid {
			failure = errJournal
			continue
		}
		started := time.Now()
		attempt, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
		err := primaryDest.put(attempt, p.fact)
		cancel()
		if err == nil {
			err = s.submit(ctx, journalRequest{remove: p.id})
		}
		if s.observer != nil {
			outcome := "confirmed"
			if err != nil {
				outcome = "error"
			}
			s.observe(ctx, telemetry.Sample{Signal: "audit.replay", Operation: "replay", Outcome: outcome, Duration: time.Since(started)})
		}
		if err != nil {
			if err == errConflict {
				failure = errConflict
				continue
			}
			return previous, true, errJournal
		}
		s.problem.And(^(uint32(1) << 1)) // A confirmed removal made space for another fact.
	}
	if len(batch) < 32 {
		return "", false, failure
	}
	if failure == nil {
		return "", true, nil
	}
	return after, true, failure
}

func (s *Store) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	after := ""
	failedPass := false
	for {
		var err error
		after, err = s.replay(ctx, after)
		if ctx.Err() != nil {
			return nil
		}
		// Best-effort sealing of any committed caller-TX staged audit facts.
		_, _ = s.SealPending(ctx, 128)
		if err != nil {
			failedPass = true
			if !s.replayProblem.Swap(true) && s.log != nil {
				s.log.ErrorContext(ctx, "audit replay unavailable")
			}
		}
		if after == "" {
			if !failedPass {
				s.replayProblem.Store(false)
			}
			failedPass = false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-s.wake:
		}
	}
}
