// Package clock declares the wall time and cancelable wait ports used by products.
package clock

import (
	"context"
	"time"
)

type Source interface{ Now() time.Time }
type Waiter interface {
	Wait(context.Context, time.Duration) error
}

// Now retains the original system clock in embeddings without a selected provider.
func Now(s Source) time.Time {
	if s != nil {
		return s.Now()
	}
	return time.Now()
}

// Wait returns on cancellation without leaving a sleeping worker behind.
func Wait(ctx context.Context, w Waiter, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w != nil {
		return w.Wait(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
