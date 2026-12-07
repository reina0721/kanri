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
			return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, now)
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// Split-store Saga: remove TOTP device in verification store first, then disable in accounts;
	// restore TOTP document if accounts disable fails.
	now := clk().UnixMilli()
	var prevDoc map[string]any
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(store.ColTOTP)
		found, err := col.FindOne(tx, datastore.Eq("_id", p.Device.ID), &prevDoc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return datastore.ErrNotFound
		}
		if p.BackupHash != "" {
			if err := resetTOTPOn(tx, col, p, now); err != nil {
				return err
			}
		}
		return removeTOTPOn(tx, col, p.Device)
	}); err != nil {
		return err
	}
	if err := s.Accounts.DisableFactor(ctx, a.UUID, token, a.Password, a.Type, now); err != nil {
		if prevDoc != nil {
			_, _ = st.Collection(store.ColTOTP).Replace(ctx, datastore.Eq("_id", p.Device.ID), prevDoc, datastore.WithUpsert(true))
		}
		return err
	}
	return nil
}

func (s *Devices) DisableEmail(ctx context.Context, a store.FactorAccount, token string, ch store.EmailChallenge, clk func() time.Time) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error {
			if err := s.Challenges.ConsumeEmail(tx, true, ch); err != nil {
				return err
			}
			return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, clk().UnixMilli())
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// Split-store Saga: consume challenge first, then disable email factor in accounts;
	// restore challenge snapshot on failure.
	var prevDoc map[string]any
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		doc, found, err := s.Challenges.SnapshotEmail(tx, true, ch.ID)
		if err != nil {
			return err
		}
		if !found {
			return datastore.ErrNotFound
		}
		prevDoc = doc
		return s.Challenges.ConsumeEmail(tx, true, ch)
	}); err != nil {
		return err
	}
	if err := s.Accounts.DisableFactor(ctx, a.UUID, token, a.Password, a.Type, clk().UnixMilli()); err != nil {
		_ = s.Challenges.RestoreEmailSnapshot(ctx, true, ch.ID, prevDoc)
		return err
	}
	return nil
}
