package devices

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/challenge"
)

type Devices struct {
	Router     datastore.Router
	Handle     datastore.Handle
	Accounts   store.Accounts
	Challenges *challenge.Challenges
}

func (s *Devices) store() (datastore.Store, error) {
	if s == nil || s.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.Handle.Store()
}

func singleFactorDocument[T any](ctx context.Context, col datastore.Collection, where datastore.Filter) (T, error) {
	var zero T
	found, err := datastore.FindAll[T](ctx, col, where, datastore.WithLimit(2), datastore.WithPrimaryRead())
	if err != nil {
		return zero, err
	}
	if len(found) != 1 {
		return zero, datastore.ErrNotFound
	}
	return found[0], nil
}

func (s *Devices) ClaimTOTP(ctx context.Context, uuid string, pendingURI string, now time.Time, max int, lock time.Duration) (store.TOTPDevice, error) {
	if max <= 0 {
		return store.TOTPDevice{}, datastore.ErrNotFound
	}
	st, err := s.store()
	if err != nil {
		return store.TOTPDevice{}, err
	}
	col := st.Collection(store.ColTOTP)
	clauses := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Eq("enabled", pendingURI == ""),
	}
	if pendingURI != "" {
		clauses = append(clauses, datastore.Eq("otpAuth", pendingURI))
	}
	baseWhere := datastore.And(clauses...)
	unique, err := singleFactorDocument[store.TOTPDevice](ctx, col, baseWhere)
	if err != nil {
		return store.TOTPDevice{}, err
	}

	target := datastore.And(baseWhere, datastore.Eq("_id", unique.ID))
	nowMs := now.UnixMilli()
	lockCutoff := now.Add(-lock).UnixMilli()

	var device store.TOTPDevice
	// Case A: Lock window expired -> reset attempts to 1.
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(target, datastore.Or(datastore.Eq("lastAttemptTime", nil), datastore.Lte("lastAttemptTime", lockCutoff))),
		datastore.NewUpdate().Set("attempts", 1).Set("lastAttemptTime", nowMs),
		&device,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return store.TOTPDevice{}, err
	}
	if found {
		return device, nil
	}

	// Case B: Inside lock window -> increment attempts while below max.
	found, err = col.FindOneAndUpdate(
		ctx,
		datastore.And(
			target,
			datastore.Gt("lastAttemptTime", lockCutoff),
			datastore.Or(datastore.Eq("attempts", nil), datastore.Lt("attempts", max)),
		),
		datastore.NewUpdate().Inc("attempts", 1).Set("lastAttemptTime", nowMs),
		&device,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return store.TOTPDevice{}, err
	}
	if !found {
		return store.TOTPDevice{}, datastore.ErrNotFound
	}
	return device, nil
}

func (s *Devices) EnabledTOTP(ctx context.Context, uuid string) (store.TOTPDevice, error) {
	st, err := s.store()
	if err != nil {
		return store.TOTPDevice{}, err
	}
	var d store.TOTPDevice
	found, err := st.Collection(store.ColTOTP).FindOne(ctx, datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("enabled", true)), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return store.TOTPDevice{}, err
	}
	if !found {
		return store.TOTPDevice{}, datastore.ErrNotFound
	}
	return d, nil
}

func (s *Devices) HasEnabledTOTP(ctx context.Context, uuid string) (bool, error) {
	st, err := s.store()
	if err != nil {
		return false, err
	}
	found, err := st.Collection(store.ColTOTP).FindOne(ctx, datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("enabled", true)), nil, datastore.WithOnePrimaryRead())
	return found, err
}

func (s *Devices) SavePendingTOTP(ctx context.Context, uuid, secret, uri string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	doc := map[string]any{
		"_id":             store.NewHexID(),
		"UUID":            uuid,
		"enabled":         false,
		"secret":          secret,
		"otpAuth":         uri,
		"backupCodeHash":  []string{},
		"attempts":        0,
		"lastAttemptTime": now,
		"createDateTime":  now,
		"editDateTime":    now,
	}
	return st.Collection(store.ColTOTP).Insert(ctx, doc)
}

func (s *Devices) EnableEmail(ctx context.Context, uuid, token string, now int64) error {
	return s.Accounts.EnrollFactor(ctx, uuid, token, "email", now)
}

func (s *Devices) ConfirmTOTP(ctx context.Context, uuid, token string, device store.TOTPDevice, hashes []string, recovery string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if hashes == nil {
		hashes = []string{}
	}
	upd := datastore.NewUpdate().
		Set("enabled", true).
		Set("backupCodeHash", hashes).
		Set("recoveryCodeHash", recovery).
		Set("attempts", 0).
		Set("editDateTime", now)

	// Co-located ACID path when verification and accounts share a store.
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{store.OwnerID, store.AccountsOwnerID}, func(tx context.Context) error {
			if err := s.Accounts.EnrollFactor(tx, uuid, token, "totp", now); err != nil {
				return err
			}
			col := st.Collection(store.ColTOTP)
			matched, err := col.UpdateOne(tx, datastore.And(datastore.Eq("_id", device.ID), datastore.Eq("enabled", false)), upd)
			if err := store.Matched(matched, err); err != nil {
				return err
			}
			_, err = col.DeleteMany(tx, datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("enabled", false)))
			return err
		})
		if txErr == nil {
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// Split-store Saga: enable TOTP in verification store first, then enroll in accounts;
	// compensate verification store if accounts enrollment fails.
	var prevDoc map[string]any
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(store.ColTOTP)
		found, err := col.FindOne(tx, datastore.And(datastore.Eq("_id", device.ID), datastore.Eq("enabled", false)), &prevDoc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return datastore.ErrNotFound
		}
		matched, err := col.UpdateOne(tx, datastore.And(datastore.Eq("_id", device.ID), datastore.Eq("enabled", false)), upd)
		return store.Matched(matched, err)
	}); err != nil {
		return err
	}

	if err := s.Accounts.EnrollFactor(ctx, uuid, token, "totp", now); err != nil {
		if prevDoc != nil {
			_, _ = st.Collection(store.ColTOTP).Replace(ctx, datastore.Eq("_id", device.ID), prevDoc, datastore.WithUpsert(true))
		}
		return err
	}
	_, _ = st.Collection(store.ColTOTP).DeleteMany(ctx, datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("enabled", false)))
	return nil
}
