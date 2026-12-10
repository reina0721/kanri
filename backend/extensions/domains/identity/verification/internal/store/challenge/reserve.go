package challenge

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

// ReserveEmail rechecks the application quota inside each transaction attempt.
// A committed reservation returns a restoration function matching that exact
// generation and attempt count. A quota rejection returns no restoration.
func (s *Challenges) ReserveEmail(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool)) (func(context.Context) error, error) {
	result, err := s.reserve(ctx, in, now, counts, "")
	if err != nil || result == nil {
		return nil, err
	}
	return func(ctx context.Context) error { _, err := result.Restore(ctx); return err }, nil
}

// ReserveDelivery can return a sendable receipt only after its transaction
// commits. Joining an enclosing transaction would allow SMTP before commit.
func (s *Challenges) ReserveDelivery(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool)) (*store.DeliveryReservation, error) {
	if s == nil || s.Statements == nil || s.Handle == nil {
		return nil, errors.New("verification delivery storage unavailable")
	}
	if _, err := s.Handle.Store(); err != nil {
		return nil, errors.New("verification delivery storage unavailable")
	}
	return s.reserve(ctx, in, now, counts, store.NewHexID())
}

func (s *Challenges) reserve(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool), id string) (*store.DeliveryReservation, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	// Both send paths require their own durable commit before contacting the mailer.
	if st.InTx(ctx) {
		return nil, errors.New("verification mail requires a committed reservation")
	}
	col, key := s.challenges(st, in.Bound)
	// rtt-guard:bounded fixed 4-attempt optimistic concurrency retry
	for range 4 {
		var receipt *store.DeliveryReservation
		err := st.WithinTx(ctx, func(tx context.Context) error {
			receipt = nil
			current := now()
			if err := col.LockForUpdate(tx, datastore.Eq(key, in.Owner)); err != nil {
				return err
			}
			var previousDoc map[string]any
			found, err := col.FindOne(tx, datastore.Eq(key, in.Owner), &previousDoc, datastore.WithOnePrimaryRead())
			if err != nil {
				return err
			}
			var previous store.EmailChallenge
			if found {
				if err := datastore.DecodeDocument(previousDoc, &previous); err != nil {
					return err
				}
			} else {
				previousDoc = nil
			}
			if (in.Bound || in.Purpose == "login") && previous.AccountID != "" &&
				previous.AccountID == in.AccountID && previous.Revision > in.Revision {
				return datastore.ErrNotFound
			}
			sends, attempts, allowed := counts(previous, current)
			if !allowed {
				return nil
			}
			generation := current.UnixMilli()
			if !found {
				doc := map[string]any{
					"_id":                     store.NewHexID(),
					key:                       in.Owner,
					"exclusive":               in.Purpose,
					"verificationCode":        in.Code,
					"verificationCreatedDate": generation,
					"totalCreateTimesToday":   sends + 1,
					"totalVerifierTimesToday": attempts,
					"lastVerifierAttemptDate": generation,
					"used":                    false,
					"createdDateTime":         generation,
					"editedDateTime":          generation,
				}

				if in.AccountID != "" || in.Bound {
					doc["factorAccountId"] = in.AccountID
					doc["factorRevision"] = in.Revision
				}
				if !in.Bound {
					doc["email"] = in.Email
				}
				if in.Actor != "" {
					doc["createdBy"], doc["editedBy"] = in.Actor, in.Actor
				}
				if id != "" {
					doc["deliveryGeneration"] = id
				}
				err = col.Insert(tx, doc)
			} else {
				upd := datastore.NewUpdate().
					Set(key, in.Owner).
					Set("exclusive", in.Purpose).
					Set("verificationCode", in.Code).
					Set("verificationCreatedDate", generation).
					Set("totalCreateTimesToday", sends+1).
					Set("totalVerifierTimesToday", attempts).
					Set("lastVerifierAttemptDate", generation).
					Set("used", false).
					Set("createdDateTime", generation).
					Set("editedDateTime", generation)
				if in.Bound {
					upd = upd.Unset("enrollmentEmail")
				}
				if in.AccountID != "" || in.Bound {
					upd = upd.Set("factorAccountId", in.AccountID).Set("factorRevision", in.Revision)
				} else {
					upd = upd.Unset("factorAccountId").Unset("factorRevision")
				}
				if !in.Bound {
					upd = upd.Set("email", in.Email)
				}
				if in.Actor != "" {
					upd = upd.Set("createdBy", in.Actor).Set("editedBy", in.Actor)
				}
				if id != "" {
					upd = upd.Set("deliveryGeneration", id)
				} else if _, hasGen := previousDoc["deliveryGeneration"]; hasGen {
					upd = upd.Unset("deliveryGeneration")
				}
				matched, uErr := col.UpdateOne(tx, datastore.Eq("_id", previous.ID), upd)
				err = store.Matched(matched, uErr)
			}
			if err != nil {
				return err
			}
			matchClauses := []datastore.Filter{
				datastore.Eq(key, in.Owner),
				datastore.Eq("verificationCreatedDate", generation),
				datastore.Eq("verificationCode", in.Code),
				datastore.Eq("used", false),
				datastore.Eq("totalVerifierTimesToday", attempts),
			}
			if in.AccountID != "" {
				matchClauses = append(matchClauses, datastore.Eq("factorAccountId", in.AccountID), datastore.Eq("factorRevision", in.Revision))
			}
			receipt = &store.DeliveryReservation{}
			if id != "" {
				if err := s.Statements.Reserve(tx, st, id, in.Bound, current); err != nil {
					return err
				}
				matchClauses = append(matchClauses, datastore.Eq("deliveryGeneration", id))
				receipt.ID = id
				receipt.Finish = func(ctx context.Context, outcome string) error {
					if in.Purpose != "enable-email-2fa" || !in.Bound {
						return s.Statements.Accepted(ctx, id, outcome)
					}
					// A reserved or uncertain SMTP attempt cannot enable a factor.
					return st.WithinTx(ctx, func(tx context.Context) error {
						if err := s.Statements.Accepted(tx, id, outcome); err != nil {
							return err
						}
						matched, err := col.UpdateOne(tx, datastore.And(datastore.Eq(key, in.Owner), datastore.Eq("deliveryGeneration", id), datastore.Eq("used", false)), datastore.NewUpdate().Set("enrollmentEmail", in.Email))
						return store.Matched(matched, err)
					})
				}
				receipt.Resolve = func(ctx context.Context, outcome string, matched bool, restoreErr error) error {
					return s.Statements.Rejected(ctx, id, outcome, matched, restoreErr)
				}
			}
			receipt.Restore = restoreGeneration(col, datastore.And(matchClauses...), previousDoc)
			if id != "" {
				receipt.Restore = settleOnce(receipt.Restore)
			}
			return nil
		})
		if err == nil {
			return receipt, nil
		}
		if !store.MatchError(err, func(e error) bool { return errors.Is(e, datastore.ErrDuplicateKey) }) {
			return nil, err
		}
		if err := clock.Wait(ctx, s.Waiter, time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("verification code reservation exhausted")
}
