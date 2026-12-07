package challenge

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (s *Challenges) ConsumeEmail(ctx context.Context, bound bool, challenge store.EmailChallenge) error {
	col, _ := s.challenges(bound)
	where := bson.M{"_id": challenge.ID, "used": false, "verificationCode": challenge.Code, "verificationCreatedDate": challenge.Created}
	// Keep the generation timestamp unique across accounts. A consumed challenge
	// has no remaining resend cooldown, as indicated by its used flag.
	update := bson.M{"$set": bson.M{"used": true, "totalCreateTimesToday": 0, "totalVerifierTimesToday": 0}}
	result, err := col.UpdateOne(ctx, where, update)
	return store.Matched(result, err)
}
