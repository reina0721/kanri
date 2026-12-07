package dependency_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

type gateFunc func(context.Context) (context.Context, func(bool), error)

func (f gateFunc) Begin(ctx context.Context) (context.Context, func(bool), error) { return f(ctx) }

func TestOptionalAndSelectedGatePreserveOwnershipOfOperation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	original, finish, err := dependency.Begin(ctx, nil)
	if original != ctx || err != nil || finish == nil {
		t.Fatal("absent gate added policy")
	}
	finish(false)
	finish(true)
	child, stop := context.WithCancel(t.Context())
	defer stop()
	marker := errors.New("admission denied")
	calls := 0
	failed := false
	gate := gateFunc(func(received context.Context) (context.Context, func(bool), error) {
		calls++
		if received == ctx {
			return received, nil, marker
		}
		return child, func(value bool) { failed = value }, nil
	})
	returned, finish, err := dependency.Begin(ctx, gate)
	if returned != ctx || finish != nil || err != marker || calls != 1 {
		t.Fatal("selected rejection changed")
	}
	returned, finish, err = dependency.Begin(t.Context(), gate)
	if returned != child || finish == nil || err != nil || calls != 2 {
		t.Fatal("selected budget changed")
	}
	finish(true)
	if !failed {
		t.Fatal("upstream failure was not forwarded")
	}
}
