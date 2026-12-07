package transaction_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
)

type sessionKey struct{}
type fixture struct{ starts int }

func (f *fixture) Within(ctx context.Context, op func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ctx.Value(sessionKey{}) == nil {
		f.starts++
		ctx = context.WithValue(ctx, sessionKey{}, f)
	}
	return op(ctx)
}
func TestNestedCallReceivesSameTransaction(t *testing.T) {
	f := &fixture{}
	var tx transaction.Transactor = f
	sentinel := errors.New("operation failed")
	err := tx.Within(t.Context(), func(outer context.Context) error {
		return tx.Within(outer, func(inner context.Context) error {
			if inner != outer || inner.Value(sessionKey{}) != f {
				t.Fatal("lost transaction context")
			}
			return sentinel
		})
	})
	if !errors.Is(err, sentinel) || f.starts != 1 {
		t.Fatal(err, f.starts)
	}
}
