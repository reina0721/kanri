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

func (s *Devices) CompleteTOTPLogin(ctx context.Context, a store.FactorAccount, token string, p store.VerifiedTOTP, clk func() time.Time) error {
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
				return s.Accounts.FinishTOTPLogin(tx, a.UUID, token, true, a.Revision, now)
			}
			if err := s.Accounts.FinishTOTPLogin(tx, a.UUID, token, false, a.Revision, now); err != nil {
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

	// One-time proofs stay spent when the account changes concurrently.
	now := clk().UnixMilli()
	finish := func() error { return s.Accounts.FinishTOTPLogin(ctx, a.UUID, token, p.Recovery, a.Revision, now) }
	if p.Recovery {
		return retireTOTP(ctx, st, p, now, finish)
	}
	if err := resetTOTPOn(ctx, st.Collection(store.ColTOTP), p, now); err != nil {
		return err
	}
	return finish()
}

// Keep the device in place until the account write completes. A concurrent reset
// deletes the row, so compensation cannot recreate an older enrollment.
func retireTOTP(ctx context.Context, st datastore.Store, p store.VerifiedTOTP, now int64, finish func() error) error {
	col := st.Collection(store.ColTOTP)
	err := st.WithinTx(ctx, func(tx context.Context) error {
		if p.BackupHash != "" {
			if err := resetTOTPOn(tx, col, p, now); err != nil {
				return err
			}
		}
		n, err := col.UpdateOne(tx, datastore.And(datastore.Eq("_id", p.Device.ID), datastore.Eq("enabled", true)), datastore.NewUpdate().Unset("enabled"))
		return store.Matched(n, err)
	})
	if err != nil {
		return err
	}
	retiring := datastore.And(datastore.Eq("_id", p.Device.ID), datastore.Eq("enabled", nil))
	if err := finish(); err != nil {
		// An unconfirmed account commit may already have retired this factor.
		if !errors.Is(err, datastore.ErrCommitUnconfirmed) {
			_, restoreErr := col.UpdateOne(ctx, retiring, datastore.NewUpdate().Set("enabled", true))
			return errors.Join(err, restoreErr)
		}
		return err
	}
	_, err = col.DeleteOne(ctx, retiring)
	return err
}
