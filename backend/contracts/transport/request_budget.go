package transport

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type TimeoutMode uint8

const (
	DefaultTimeout TimeoutMode = iota
	// HandlerTimeout is for a bounded operation whose budget depends on validated input.
	HandlerTimeout
)

type requestBudgetKey struct{}

// InheritRequestBudget marks server-dispatched requests that manage their own deadline.
func InheritRequestBudget(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestBudgetKey{}, true)
}

func UsesRequestBudget(ctx context.Context) bool {
	active, _ := ctx.Value(requestBudgetKey{}).(bool)
	return active
}

// WithRequestBudget aligns the operation and socket deadlines. Cleanup and the
// final response may use grace after the operation's deadline.
func WithRequestBudget(w http.ResponseWriter, r *http.Request, budget, grace time.Duration) (*http.Request, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	end, _ := ctx.Deadline()
	err := http.NewResponseController(w).SetWriteDeadline(end.Add(grace))
	// In-process handlers and recorders have no socket deadline.
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		cancel()
		return nil, nil, err
	}
	return r.WithContext(ctx), cancel, nil
}
