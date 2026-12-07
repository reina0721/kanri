package store

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"time"
)

func (s *Store) replay(ctx context.Context, after string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.journal == nil {
		return "", errJournal
	}
	batch, err := s.journal.batch(after, 32)
	if err != nil {
		return "", errJournal
	}
	if len(batch) == 0 {
		return "", nil
	}
	var failure error
	for _, p := range batch {
		if ctx.Err() != nil {
			return after, ctx.Err()
		}
		previous := after
		after = p.id
		if !p.valid {
			failure = errJournal
			continue
		}
		started := time.Now()
		attempt, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
		err := s.primary.put(attempt, p.fact)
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
			return previous, errJournal
		}
		s.problem.And(^(uint32(1) << 1)) // A confirmed removal made space for another fact.
	}
	if len(batch) < 32 {
		after = ""
	}
	return after, failure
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
