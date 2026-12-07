package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type lockFailure string

func (e lockFailure) AccountLockReason() string { return string(e) }
func (e lockFailure) Error() string {
	if e == "user" {
		return "account UID missing"
	}
	return "invalid account session"
}
func (e lockFailure) Is(other error) bool {
	var target interface{ AccountLockReason() string }
	return errors.As(other, &target) && target.AccountLockReason() == string(e)
}

const ErrAccountLockUser lockFailure = "user"
const ErrAccountLockSession lockFailure = "session"

// LockSession serializes mutations against the account row when called inside a
// transaction and validates the account UUID and session token.
func (s *Store) LockSession(ctx context.Context, uuid, token string) (int64, func() error, error) {
	st, err := s.store()
	if err != nil {
		return 0, nil, err
	}
	col := st.Collection(ColUserAuths)
	if token != "" {
		filter := datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("token", token))
		if st.InTx(ctx) {
			if err := col.LockForUpdate(ctx, filter); err != nil && !errors.Is(err, datastore.ErrNotFound) {
				return 0, nil, err
			}
		}
		var row struct {
			UID int64 `json:"uid"`
		}
		found, err := col.FindOne(ctx, filter, &row)
		if err != nil {
			return 0, nil, err
		}
		if found {
			if row.UID == 0 {
				return 0, nil, ErrAccountLockUser
			}
			return row.UID, func() error { return nil }, nil
		}
	}
	var owner struct {
		UID int64 `json:"uid"`
	}
	found, err := col.FindOne(ctx, datastore.Eq("UUID", uuid), &owner)
	if err != nil {
		return 0, nil, err
	}
	if !found || owner.UID == 0 {
		return 0, nil, ErrAccountLockUser
	}
	return 0, nil, ErrAccountLockSession
}
