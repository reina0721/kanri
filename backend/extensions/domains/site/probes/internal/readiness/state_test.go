package readiness

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestHostCanEnterDrainDuringDependencyRead(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var ready atomic.Bool
	check := New(func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, true, nil)
	if err := check.Check(t.Context()); !errors.Is(err, errUnavailable) {
		t.Fatalf("before host publication: %v", err)
	}
	check.Attach(ready.Load)
	if err := check.Check(t.Context()); !errors.Is(err, errUnavailable) {
		t.Fatalf("before readiness: %v", err)
	}
	ready.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- check.Run(ctx) }()
	defer func() { cancel(); <-done }()
	result := make(chan error, 1)
	go func() { result <- check.Check(ctx) }()
	<-entered
	ready.Store(false)
	close(release)
	if err := <-result; !errors.Is(err, errUnavailable) {
		t.Fatalf("after drain: %v", err)
	}
}
