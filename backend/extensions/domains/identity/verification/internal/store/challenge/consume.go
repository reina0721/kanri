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
	// Keep the generation timestamp unique across accounts. A consumed challenge
	// has no remaining resend cooldown, as indicated by its used flag.
	upd := datastore.NewUpdate().
		Set("used", true).
		Set("totalCreateTimesToday", 0).
		Set("totalVerifierTimesToday", 0)
	matched, err := col.UpdateOne(ctx, where, upd)
	return store.Matched(matched, err)
}

// SnapshotEmail fetches the raw document for compensating rollback during split-store Sagas.
func (s *Challenges) SnapshotEmail(ctx context.Context, bound bool, id string) (map[string]any, bool, error) {
	st, err := s.store()
	if err != nil {
		return nil, false, err
	}
	col, _ := s.challenges(st, bound)
	var doc map[string]any
	found, err := col.FindOne(ctx, datastore.Eq("_id", id), &doc, datastore.WithOnePrimaryRead())
	return doc, found, err
}

// RestoreEmailSnapshot replaces the challenge document during compensating rollback.
func (s *Challenges) RestoreEmailSnapshot(ctx context.Context, bound bool, id string, doc map[string]any) error {
	if doc == nil {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	col, _ := s.challenges(st, bound)
	_, err = col.Replace(ctx, datastore.Eq("_id", id), doc, datastore.WithUpsert(true))
	return err
}
