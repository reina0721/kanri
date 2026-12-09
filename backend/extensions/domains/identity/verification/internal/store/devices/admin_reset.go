package devices

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

// The account owner advances the factor revision before clearing old proofs.
// Login and enrollment remain fenced across interrupted split-store cleanup.
func (s *Devices) ResetEmployee(ctx context.Context, uid int64, key string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	reset := func(accountCtx context.Context, colocated bool) error {
		uuid, revision, pending, err := s.Accounts.BeginFactorReset(accountCtx, uid, key, now)
		if err != nil || !pending {
			return err
		}
		old := datastore.Or(datastore.Eq("factorRevision", nil), datastore.Lt("factorRevision", revision))
		clean := func(tx context.Context) error {
			if _, err := st.Collection(store.ColTOTP).DeleteMany(tx, datastore.And(datastore.Eq("UUID", uuid), old)); err != nil {
				return err
			}
			_, err := st.Collection(store.ColFactorEmail).DeleteMany(tx, datastore.And(datastore.Eq("uuid", uuid), old))
			return err
		}
		if colocated {
			err = clean(accountCtx)
		} else {
			err = st.WithinTx(ctx, clean)
		}
		if err != nil {
			return err
		}
		return s.Accounts.FinishFactorReset(accountCtx, uuid, revision, now)
	}
	if s.Router != nil {
		err := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error { return reset(tx, true) })
		if !errors.Is(err, datastore.ErrCrossStoreTx) {
			return err
		}
	}
	return reset(ctx, false)
}
