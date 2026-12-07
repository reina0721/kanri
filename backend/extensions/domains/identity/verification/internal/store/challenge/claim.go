package challenge

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Challenges struct {
	Statements *statement.Ledger
	Waiter     clock.Waiter
	DB         store.Database
	Tx         transaction.Transactor
}

// claim increments the counter and returns the same document used to authorize the attempt.
func Claim(ctx context.Context, c *mongo.Collection, where bson.M, countField, timeField string, reset bson.M, now int64, max int, out any) error {
	return claimProjected(ctx, c, where, countField, timeField, reset, now, max, out, nil)
}

func claimProjected(ctx context.Context, c *mongo.Collection, where bson.M, countField, timeField string, reset bson.M, now int64, max int, out any, projection bson.M) error {
	count := bson.M{"$cond": bson.A{reset, 0, bson.M{"$ifNull": bson.A{"$" + countField, 0}}}}
	where["$expr"] = bson.M{"$lt": bson.A{count, max}}
	updates := mongo.Pipeline{bson.D{{Key: "$set", Value: bson.M{countField: bson.M{"$add": bson.A{count, 1}}, timeField: now}}}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	if projection != nil {
		opts.SetProjection(projection)
	}
	return c.FindOneAndUpdate(ctx, where, updates, opts).Decode(out)
}

func (s *Challenges) challenges(bound bool) (*mongo.Collection, string) {
	if bound {
		return store.Primary(s.DB, "general-2fa-email-verification-codes"), "uuid"
	}
	return store.Primary(s.DB, "general-email-verification-codes"), "emailLowerCase"
}

func localDayStart(now time.Time) int64 {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()
}

func (s *Challenges) ClaimEmail(ctx context.Context, bound bool, owner, purpose string, now time.Time, max int, ttl time.Duration) (store.EmailChallenge, error) {
	col, key := s.challenges(bound)
	where := bson.M{key: owner, "exclusive": purpose, "used": false, "verificationCreatedDate": bson.M{"$gte": now.Add(-ttl).UnixMilli()}}
	reset := bson.M{"$lt": bson.A{bson.M{"$ifNull": bson.A{"$lastVerifierAttemptDate", "$verificationCreatedDate"}}, localDayStart(now)}}
	var challenge store.EmailChallenge
	// Return only the existing proof DTO. The match excludes used or expired
	// material before the driver receives any code or legacy document fields.
	fields := bson.M{"_id": 1, "verificationCode": 1, "verificationCreatedDate": 1, "lastVerifierAttemptDate": 1, "totalCreateTimesToday": 1, "totalVerifierTimesToday": 1, "used": 1}
	err := claimProjected(ctx, col, where, "totalVerifierTimesToday", "lastVerifierAttemptDate", reset, now.UnixMilli(), max, &challenge, fields)
	return challenge, err
}
