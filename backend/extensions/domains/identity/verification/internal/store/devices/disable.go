package devices

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func (s *Devices) DisableTOTP(ctx context.Context, a store.FactorAccount, token string, p store.VerifiedTOTP, clk func() time.Time) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error {
			now := clk().UnixMilli()
			col := st.Collection(store.ColTOTP)
			if p.BackupHash != "" {
				if err := resetTOTPOn(tx, col, p, now); err != nil {
					return err
				}
			}
			if err := removeTOTPOn(tx, col, p.Device); err != nil {
				return err
			}
			return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, a.Revision, now)
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	now := clk().UnixMilli()
	return retireTOTP(ctx, st, p, now, func() error { return s.Accounts.DisableFactor(ctx, a.UUID, token, a.Password, a.Type, a.Revision, now) })
}

func (s *Devices) DisableEmail(ctx context.Context, a store.FactorAccount, token string, ch store.EmailChallenge, clk func() time.Time) error {
	if ch.Revision != a.Revision || ch.AccountID != "" && ch.AccountID != a.UUID {
		return datastore.ErrNotFound
	}
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error {
			if err := s.Challenges.ConsumeEmail(tx, true, ch); err != nil {
				return err
			}
			return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, a.Revision, clk().UnixMilli())
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// A split-store failure leaves the factor in place and requires a fresh one-time code.
	if err := s.Challenges.ConsumeEmail(ctx, true, ch); err != nil {
		return err
	}
	return s.Accounts.DisableFactor(ctx, a.UUID, token, a.Password, a.Type, a.Revision, clk().UnixMilli())
}
