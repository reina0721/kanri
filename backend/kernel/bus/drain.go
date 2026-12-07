package bus

import (
	"context"
	"errors"
	"fmt"
)

// Drain seals publishers before closing queues. Publishers already copying a payload
// retain their reservation until they return. Only the shutdown goroutine closes queues.
func (t *Topic[T]) Drain(ctx context.Context) error {
	t.mu.Lock()
	switch t.state {
	case "stopped":
		err := t.drainError
		t.mu.Unlock()
		return err
	case "binding", "running":
		t.state = "draining"
		close(t.stopOffers)
		go func() {
			t.senders.Wait()
			for _, s := range t.subs {
				close(s.queue)
			}
			t.workers.Wait()
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.cancel != nil {
				t.cancel()
			}
			t.state = "stopped"
			close(t.done)
		}()
	}
	done := t.done
	t.mu.Unlock()
	select {
	case <-done:
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.drainError
	case <-ctx.Done():
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.state == "stopped" {
			return t.drainError
		}
		if t.cancel != nil {
			t.cancel()
		}
		if t.drainError == nil {
			errs := []error{fmt.Errorf("bus: %s drain: %w", t.name, context.Cause(ctx))}
			if t.publishing != 0 {
				errs = append(errs, fmt.Errorf("publishing=%d", t.publishing))
			}
			for _, s := range t.subs {
				pending := s.status.Accepted - s.status.Processed - s.status.Failed - s.status.Abandoned
				if pending > 0 {
					errs = append(errs, fmt.Errorf("%s/%s pending=%d", s.options.Owner, s.options.ID, pending))
				}
			}
			t.drainError = errors.Join(errs...)
		}
		return t.drainError
	}
}
