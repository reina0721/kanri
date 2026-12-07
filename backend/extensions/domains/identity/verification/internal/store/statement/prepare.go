package statement

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

// Prepare ensures the verification delivery statements collection and its review index exist.
func (l *Ledger) Prepare(ctx context.Context) error {
	st, err := l.store()
	if err != nil {
		return err
	}
	return st.EnsureSchema(ctx, store.DeliveryStatementSchema())
}
