package listener

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

func (s *Server) Stop(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.running == nil {
		return nil
	}
	r := s.running
	s.running = nil
	return r.stop(ctx, 10*time.Second, s.log)
}

func (r *listener) stop(ctx context.Context, grace time.Duration, log *slog.Logger) error {
	drain, cancel := context.WithTimeout(ctx, grace)
	err := r.server.Shutdown(drain)
	cancel()
	done := r.requests.seal()
	r.cancel(err)
	if err != nil {
		err = errors.Join(err, r.server.Close())
	}
	// Closing sockets cancels request contexts. A handler may still be
	// running its own bounded compensation after its request was canceled.
	cleanup, finish := context.WithTimeout(ctx, 6*time.Second)
	defer finish()
	select {
	case <-done:
	case <-cleanup.Done():
		if active := r.requests.count(); active != 0 {
			log.ErrorContext(listenerOperation(ctx, r.owner), "HTTP handlers still running after drain", "count", active)
			err = errors.Join(err, fmt.Errorf("%d HTTP handlers still running: %w", active, cleanup.Err()))
		}
	}
	select {
	case <-r.done:
	case <-cleanup.Done():
		// Also close a socket if shutdown raced the start of Serve.
		_ = r.socket.Close()
		err = errors.Join(err, cleanup.Err())
	}
	return err
}
