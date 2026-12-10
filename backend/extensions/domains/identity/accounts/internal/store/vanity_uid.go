package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

type uidConflictError struct{ cause error }

func (e uidConflictError) Error() string   { return "target uid is already assigned" }
func (e uidConflictError) Unwrap() error   { return e.cause }
func (uidConflictError) UIDConflict() bool { return true }

type invalidUIDError struct{}

func (invalidUIDError) Error() string    { return "invalid account ID or target UID" }
func (invalidUIDError) InvalidUID() bool { return true }

// SwapUID atomically reassigns an account's public UID while preserving its
// immutable accountId (UUID) primary key and invalidating cached L1 sessions.
func (s *Store) SwapUID(ctx context.Context, accountID string, newUID int64) (int64, error) {
	if accountID == "" || newUID < 1 || newUID > identifier.MaxUID {
		return 0, invalidUIDError{}
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var oldUID int64
	run := func(opCtx context.Context) error {
		auths := st.Collection(ColUserAuths)
		sessions := st.Collection(ColUserSessions)

		var current struct {
			UUID string `json:"UUID"`
			UID  *int64 `json:"uid"`
		}
		found, err := auths.FindOne(opCtx, datastore.Eq("UUID", accountID), &current)
		if err != nil {
			return err
		}
		if !found {
			return absentAccount{datastore.ErrNotFound}
		}
		if current.UID != nil {
			oldUID = *current.UID
			if oldUID == newUID {
				return nil
			}
		}

		// Pre-check uniqueness before mutating user-auths so callers receive a
		// deterministic conflict error across all engines.
		var clash struct {
			UUID string `json:"UUID"`
		}
		clashed, clashErr := auths.FindOne(opCtx,
			datastore.And(datastore.Eq("uid", newUID), datastore.Ne("UUID", accountID)),
			&clash,
		)
		if clashErr != nil {
			return clashErr
		}
		if clashed {
			return uidConflictError{}
		}

		filters := []datastore.Filter{datastore.Eq("UUID", accountID)}
		if current.UID != nil {
			filters = append(filters, datastore.Eq("uid", *current.UID))
		}
		matched, err := auths.UpdateOne(opCtx, datastore.And(filters...),
			datastore.NewUpdate().Set("uid", newUID).Set("editDateTime", s.nowMillis()),
		)
		if err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return uidConflictError{cause: err}
			}
			return err
		}
		if matched != 1 {
			var probe struct {
				UUID string `json:"UUID"`
			}
			exists, existsErr := auths.FindOne(opCtx, datastore.Eq("UUID", accountID), &probe)
			if existsErr != nil {
				return existsErr
			}
			if !exists {
				return absentAccount{datastore.ErrNotFound}
			}
			return uidConflictError{}
		}

		if _, err := sessions.UpdateMany(opCtx,
			datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("revokedAt", nil)),
			datastore.NewUpdate().Set("uid", newUID),
		); err != nil {
			return err
		}
		return nil
	}

	if err := st.WithinTx(ctx, run); err != nil {
		return 0, err
	}

	if oldUID > 0 {
		s.invalidateDirectoryEntry(accountID, oldUID)
	}
	s.invalidateDirectoryEntry(accountID, newUID)
	s.invalidateAccountSessions(ctx, accountID)
	return oldUID, nil
}
