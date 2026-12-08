package devices

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func (s *Devices) ResetTOTP(ctx context.Context, p store.VerifiedTOTP, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	return resetTOTPOn(ctx, st.Collection(store.ColTOTP), p, now)
}

func resetTOTPOn(ctx context.Context, col datastore.Collection, p store.VerifiedTOTP, now int64) error {
	clauses := []datastore.Filter{
		datastore.Eq("_id", p.Device.ID),
		datastore.Eq("enabled", p.Device.Enabled),
	}
	upd := datastore.NewUpdate().Set("attempts", 0).Set("editDateTime", now)
	if p.MatchedStep > 0 {
		clauses = append(clauses, datastore.Or(
			datastore.Eq("lastUsedStep", nil),
			datastore.Lt("lastUsedStep", p.MatchedStep),
		))
		upd = upd.Set("lastUsedStep", p.MatchedStep)
	}
	if p.BackupHash != "" {
		clauses = append(clauses, datastore.ArrayContains("backupCodeHash", p.BackupHash))
		upd = upd.Pull("backupCodeHash", p.BackupHash)
	}
	matched, err := col.UpdateOne(ctx, datastore.And(clauses...), upd)
	return store.Matched(matched, err)
}

func removeTOTPOn(ctx context.Context, col datastore.Collection, device store.TOTPDevice) error {
	deleted, err := col.DeleteOne(ctx, datastore.And(datastore.Eq("_id", device.ID), datastore.Eq("enabled", true)))
	if err != nil {
		return err
	}
	if deleted != 1 {
		return datastore.ErrNotFound
	}
	return nil
}

func (s *Devices) CompleteTOTPLogin(ctx context.Context, uuid, token string, p store.VerifiedTOTP, clk func() time.Time) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error {
			now := clk().UnixMilli()
			col := st.Collection(store.ColTOTP)
			if p.Recovery {
				if err := removeTOTPOn(tx, col, p.Device); err != nil {
					return err
				}
				return s.Accounts.FinishTOTPLogin(tx, uuid, token, true, now)
			}
			if err := s.Accounts.FinishTOTPLogin(tx, uuid, token, false, now); err != nil {
				return err
			}
			return resetTOTPOn(tx, col, p, now)
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// Split-store Saga: persist TOTP state change first, then finish in accounts;
	// compensate verification store on failure.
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
		if p.Recovery {
			return removeTOTPOn(tx, col, p.Device)
		}
		return resetTOTPOn(tx, col, p, now)
	}); err != nil {
		return err
	}

	if err := s.Accounts.FinishTOTPLogin(ctx, uuid, token, p.Recovery, now); err != nil {
		if prevDoc != nil {
			_, _ = st.Collection(store.ColTOTP).Replace(ctx, datastore.Eq("_id", p.Device.ID), prevDoc, datastore.WithUpsert(true))
		}
		return err
	}
	return nil
}
