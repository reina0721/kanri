package challenge

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
)

type Challenges struct {
	Statements *statement.Ledger
	Waiter     clock.Waiter
	Handle     datastore.Handle
}

func (s *Challenges) store() (datastore.Store, error) {
	if s == nil || s.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.Handle.Store()
}

func (s *Challenges) challenges(st datastore.Store, bound bool) (datastore.Collection, string) {
	if bound {
		return st.Collection(store.ColFactorEmail), "uuid"
	}
	return st.Collection(store.ColGeneralEmail), "emailLowerCase"
}

func localDayStart(now time.Time) int64 {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()
}

// ClaimEmail atomically claims one verification attempt on an unexpired, unused email challenge,
// resetting the daily attempt counter when the prior attempt was before localDayStart(now).
func (s *Challenges) ClaimEmail(ctx context.Context, bound bool, owner, purpose string, now time.Time, max int, ttl time.Duration) (store.EmailChallenge, error) {
	if max <= 0 {
		return store.EmailChallenge{}, datastore.ErrNotFound
	}
	st, err := s.store()
	if err != nil {
		return store.EmailChallenge{}, err
	}
	col, key := s.challenges(st, bound)
	nowMs := now.UnixMilli()
	minCreated := now.Add(-ttl).UnixMilli()
	dayStart := localDayStart(now)

	base := datastore.And(
		datastore.Eq(key, owner),
		datastore.Eq("exclusive", purpose),
		datastore.Eq("used", false),
		datastore.Gte("verificationCreatedDate", minCreated),
	)
	if bound && purpose == "enable-email-2fa" {
		base = datastore.And(base, datastore.Ne("enrollmentEmail", nil), datastore.Ne("enrollmentEmail", ""))
	}
	resetPred := datastore.Or(
		datastore.Lt("lastVerifierAttemptDate", dayStart),
		datastore.And(datastore.Eq("lastVerifierAttemptDate", nil), datastore.Lt("verificationCreatedDate", dayStart)),
	)
	sameDayPred := datastore.Or(
		datastore.Gte("lastVerifierAttemptDate", dayStart),
		datastore.And(datastore.Eq("lastVerifierAttemptDate", nil), datastore.Gte("verificationCreatedDate", dayStart)),
	)

	var out store.EmailChallenge
	// Case A: Prior attempt was before today -> reset daily count to 1.
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(base, resetPred),
		datastore.NewUpdate().Set("totalVerifierTimesToday", 1).Set("lastVerifierAttemptDate", nowMs),
		&out,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return store.EmailChallenge{}, err
	}
	if found {
		return out, nil
	}

	// Case B: Same day -> increment count atomically while below max.
	found, err = col.FindOneAndUpdate(
		ctx,
		datastore.And(
			base,
			sameDayPred,
			datastore.Or(datastore.Eq("totalVerifierTimesToday", nil), datastore.Lt("totalVerifierTimesToday", max)),
		),
		datastore.NewUpdate().Inc("totalVerifierTimesToday", 1).Set("lastVerifierAttemptDate", nowMs),
		&out,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return store.EmailChallenge{}, err
	}
	if !found {
		return store.EmailChallenge{}, datastore.ErrNotFound
	}
	return out, nil
}
