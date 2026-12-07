package bus

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

func (t *Topic[T]) Publish(ctx context.Context, value T) (Receipt, error) {
	t.mu.Lock()
	var result Receipt
	if t.state != "running" {
		for _, s := range t.subs {
			result.Deliveries = append(result.Deliveries, Outcome{s.options.Owner + "/" + s.options.ID, "stopped"})
		}
		t.mu.Unlock()
		return result, ErrStopped
	}
	t.senders.Add(1)
	t.publishing++
	subs := t.subs
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.publishing--
		t.mu.Unlock()
		t.senders.Done()
	}()
	info, _ := operation.From(ctx)
	var errs []error
	for _, s := range subs {
		state, err := t.deliver(ctx, s, envelope[T]{value, info})
		id := s.options.Owner + "/" + s.options.ID
		result.Deliveries = append(result.Deliveries, Outcome{id, state})
		if err != nil {
			errs = append(errs, fmt.Errorf("bus: %s@%d %s: %w", t.name, t.version, id, err))
		}
	}
	return result, errors.Join(errs...)
}

func (t *Topic[T]) deliver(ctx context.Context, s *subscription[T], e envelope[T]) (string, error) {
	if err := context.Cause(ctx); err != nil {
		return "stopped", err
	}
	select {
	case <-t.stopOffers:
		return "stopped", ErrStopped
	case <-t.run.Done():
		return "stopped", context.Cause(t.run)
	default:
	}
	if t.clone != nil {
		copied, err := t.copyPayload(e.value)
		if err != nil {
			t.mu.Lock()
			s.status.Rejected++
			t.failedLocked(s, err)
			t.mu.Unlock()
			return "stopped", err
		}
		e.value = copied
	}
	for {
		t.mu.Lock()
		if t.state != "running" || t.run.Err() != nil {
			t.mu.Unlock()
			return "stopped", ErrStopped
		}
		if err := context.Cause(ctx); err != nil {
			t.mu.Unlock()
			return "stopped", err
		}
		select {
		case s.queue <- e:
			s.status.Accepted++
			t.mu.Unlock()
			return "accepted", nil
		default:
		}
		if !s.options.WaitForSpace {
			t.fullLocked(s)
			t.mu.Unlock()
			return "full", ErrFull
		}
		if s.space == nil {
			s.space = make(chan struct{})
		}
		space := s.space
		t.mu.Unlock()
		select {
		case <-space:
			// Competing publishers must check capacity and admission together again.
		case <-ctx.Done():
			t.mu.Lock()
			t.fullLocked(s)
			t.mu.Unlock()
			return "full", errors.Join(ErrFull, context.Cause(ctx))
		case <-t.run.Done():
			return "stopped", context.Cause(t.run)
		case <-t.stopOffers:
			return "stopped", ErrStopped
		}
	}
}

func (t *Topic[T]) copyPayload(value T) (copy T, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("payload copy panicked (%T)", cause)
		}
	}()
	return t.clone(value), nil
}

func (t *Topic[T]) fullLocked(s *subscription[T]) {
	s.status.Full++
	t.failedLocked(s, ErrFull)
}

func (t *Topic[T]) work(s *subscription[T]) {
	defer t.workers.Done()
	for e := range s.queue {
		t.mu.Lock()
		if s.space != nil {
			close(s.space)
			s.space = nil
		}
		if t.run.Err() != nil {
			s.status.Abandoned++
			t.mu.Unlock()
			continue
		}
		s.status.Active++
		t.mu.Unlock()
		ctx := operation.With(t.run, operation.Info{Owner: s.options.Owner, Name: t.name, CorrelationID: e.operation.CorrelationID, TraceLink: e.operation.TraceLink})
		err := call(ctx, s.consume, e.value)
		t.mu.Lock()
		s.status.Active--
		if err != nil {
			s.status.Failed++
			t.failedLocked(s, err)
		} else {
			s.status.Processed++
		}
		t.mu.Unlock()
	}
}

func call[T any](ctx context.Context, consume Consumer[T], v T) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("consumer panicked (%T)", cause)
		}
	}()
	return consume(ctx, v)
}
