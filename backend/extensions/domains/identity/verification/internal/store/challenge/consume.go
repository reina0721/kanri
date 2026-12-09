package challenge

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func (s *Challenges) ConsumeEmail(ctx context.Context, bound bool, challenge store.EmailChallenge) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	col, _ := s.challenges(st, bound)
	where := datastore.And(
		datastore.Eq("_id", challenge.ID),
		datastore.Eq("used", false),
		datastore.Eq("verificationCode", challenge.Code),
		datastore.Eq("verificationCreatedDate", challenge.Created),
	)
	if challenge.DeliveryID != "" {
		where = datastore.And(where, datastore.Eq("deliveryGeneration", challenge.DeliveryID))
	}
	if challenge.AccountID != "" {
		where = datastore.And(where, datastore.Eq("factorAccountId", challenge.AccountID), datastore.Eq("factorRevision", challenge.Revision))
	}
	// A consumed challenge has no remaining resend cooldown.
	upd := datastore.NewUpdate().
		Set("used", true).
		Set("totalCreateTimesToday", 0).
		Set("totalVerifierTimesToday", 0)
	matched, err := col.UpdateOne(ctx, where, upd)
	return store.Matched(matched, err)
}
