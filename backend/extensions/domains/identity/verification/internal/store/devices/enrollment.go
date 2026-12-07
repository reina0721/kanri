package devices

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/challenge"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Devices struct {
	DB         store.Database
	Tx         transaction.Transactor
	Accounts   store.Accounts
	Challenges *challenge.Challenges
}

func (s *Devices) collection() *mongo.Collection {
	return store.Primary(s.DB, "user-totp-authenticators")
}
func singleFactorDocument[T any](ctx context.Context, c *mongo.Collection, where, projection bson.M) (T, error) {
	var zero T
	cur, err := c.Find(ctx, where, options.Find().SetProjection(projection).SetLimit(2))
	if err != nil {
		return zero, err
	}
	var found []T
	if err := cur.All(ctx, &found); err != nil {
		return zero, err
	}
	if len(found) != 1 {
		return zero, mongo.ErrNoDocuments
	}
	return found[0], nil
}
func (s *Devices) ClaimTOTP(ctx context.Context, uuid string, pendingURI string, now time.Time, max int, lock time.Duration) (store.TOTPDevice, error) {
	where := bson.M{"UUID": uuid, "enabled": pendingURI == ""}
	if pendingURI != "" {
		where["otpAuth"] = pendingURI
	}
	unique, err := singleFactorDocument[store.TOTPDevice](ctx, s.collection(), where, bson.M{"_id": 1})
	if err != nil {
		return store.TOTPDevice{}, err
	}
	where["_id"] = unique.ID
	reset := bson.M{"$lte": bson.A{bson.M{"$ifNull": bson.A{"$lastAttemptTime", 0}}, now.Add(-lock).UnixMilli()}}
	var device store.TOTPDevice
	err = challenge.Claim(ctx, s.collection(), where, "attempts", "lastAttemptTime", reset, now.UnixMilli(), max, &device)
	return device, err
}
func (s *Devices) EnabledTOTP(ctx context.Context, uuid string) (store.TOTPDevice, error) {
	var d store.TOTPDevice
	err := s.collection().FindOne(ctx, bson.M{"UUID": uuid, "enabled": true}).Decode(&d)
	return d, err
}

func (s *Devices) HasEnabledTOTP(ctx context.Context, uuid string) (bool, error) {
	n, err := s.collection().CountDocuments(ctx, bson.M{"UUID": uuid, "enabled": true}, options.Count().SetLimit(1))
	return n != 0, err
}

func (s *Devices) SavePendingTOTP(ctx context.Context, uuid, secret, uri string, now int64) error {
	_, err := s.collection().InsertOne(ctx, bson.M{"UUID": uuid, "enabled": false, "secret": secret, "otpAuth": uri, "backupCodeHash": bson.A{}, "attempts": 0, "lastAttemptTime": now, "createDateTime": now, "editDateTime": now})
	return err
}
func (s *Devices) EnableEmail(ctx context.Context, uuid, token string, now int64) error {
	return s.Accounts.EnrollFactor(ctx, uuid, token, "email", now)
}
func (s *Devices) ConfirmTOTP(ctx context.Context, uuid, token string, device store.TOTPDevice, hashes []string, recovery string, now int64) error {
	return s.Tx.Within(ctx, func(tx context.Context) error {
		if err := s.Accounts.EnrollFactor(tx, uuid, token, "totp", now); err != nil {
			return err
		}
		fields := bson.M{"enabled": true, "backupCodeHash": hashes, "recoveryCodeHash": recovery, "attempts": 0, "editDateTime": now}
		if err := store.Matched(s.collection().UpdateOne(tx, bson.M{"_id": device.ID, "enabled": false}, bson.M{"$set": fields})); err != nil {
			return err
		}
		_, err := s.collection().DeleteMany(tx, bson.M{"UUID": uuid, "enabled": false})
		return err
	})
}
