// Package dependency declares operation-level controls for external adapters.
package dependency

import "context"

// Gate admits one logical upstream operation, including its transport retries.
// After successful admission, finish must run when the operation ends. Its
// argument reports an upstream failure; caller cancellation is handled by the gate.
type Gate interface {
	Begin(context.Context) (context.Context, func(failed bool), error)
}

// Begin preserves the original operation when a profile omits the optional provider.
func Begin(ctx context.Context, gate Gate) (context.Context, func(bool), error) {
	if gate == nil {
		return ctx, ignore, nil
	}
	return gate.Begin(ctx)
}

func ignore(bool) {}
