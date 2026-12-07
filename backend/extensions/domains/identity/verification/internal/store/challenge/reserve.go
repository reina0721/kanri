package challenge

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// ReserveEmail rechecks the application quota inside each transaction attempt.
// A committed reservation returns a restoration function matching that exact
// generation and attempt count. A quota rejection returns no restoration.
func (s *Challenges) ReserveEmail(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool)) (func(context.Context) error, error) {
	result, err := s.reserve(ctx, in, now, counts, bson.NilObjectID)
	if err != nil || result == nil {
		return nil, err
	}
	return func(ctx context.Context) error { _, err := result.Restore(ctx); return err }, nil
}

// ReserveDelivery can return a sendable receipt only after its transaction
// commits. Joining an enclosing transaction would allow SMTP before commit.
func (s *Challenges) ReserveDelivery(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool)) (*store.DeliveryReservation, error) {
	if s == nil || s.Statements == nil || s.Tx == nil || s.DB == nil || dbconn.Database(s.DB) == nil {
		return nil, errors.New("verification delivery storage unavailable")
	}
	return s.reserve(ctx, in, now, counts, bson.NewObjectID())
}

func (s *Challenges) reserve(ctx context.Context, in store.EmailReservationInput, now func() time.Time,
	counts func(store.EmailChallenge, time.Time) (int, int, bool), id bson.ObjectID) (*store.DeliveryReservation, error) {
	// Both send paths require their own durable commit before contacting the mailer.
	if session := mongo.SessionFromContext(ctx); session != nil && session.TransactionRunning() {
		return nil, errors.New("verification mail requires a committed reservation")
	}
	col, key := s.challenges(in.Bound)
	for range 4 {
		var receipt *store.DeliveryReservation
		err := s.Tx.Within(ctx, func(tx context.Context) error {
			receipt = nil
			current := now()
			var previous store.EmailChallenge
			raw, err := col.FindOne(tx, bson.M{key: in.Owner}).Raw()
			switch {
			case err == nil:
				if err := bson.Unmarshal(raw, &previous); err != nil {
					return err
				}
			case errors.Is(err, mongo.ErrNoDocuments):
				raw = nil
			default:
				return err
			}
			sends, attempts, allowed := counts(previous, current)
			if !allowed {
				return nil
			}
			generation := current.UnixMilli()
			fields := bson.M{
				key: in.Owner, "exclusive": in.Purpose, "verificationCode": in.Code, "verificationCreatedDate": generation,
				"totalCreateTimesToday": sends + 1, "totalVerifierTimesToday": attempts, "lastVerifierAttemptDate": generation, "used": false,
				"createdDateTime": generation, "editedDateTime": generation,
			}
			if !in.Bound {
				fields["email"] = in.Email
			}
			if in.Actor != "" {
				fields["createdBy"], fields["editedBy"] = in.Actor, in.Actor
			}
			if !id.IsZero() {
				fields["deliveryGeneration"] = id
			}
			if raw == nil {
				_, err = col.InsertOne(tx, fields)
			} else {
				update := bson.M{"$set": fields}
				if id.IsZero() && raw.Lookup("deliveryGeneration").Type != 0 {
					update["$unset"] = bson.M{"deliveryGeneration": ""}
				}
				err = store.Matched(col.UpdateOne(tx, bson.M{"_id": previous.ID}, update))
			}
			if err != nil {
				return err
			}
			match := bson.M{key: in.Owner, "verificationCreatedDate": generation, "verificationCode": in.Code, "used": false, "totalVerifierTimesToday": attempts}
			receipt = &store.DeliveryReservation{}
			if !id.IsZero() {
				if err := s.Statements.Reserve(tx, col.Database(), id, in.Bound, current); err != nil {
					return err
				}
				match["deliveryGeneration"] = id
				receipt.ID = id.Hex()
				receipt.Finish = func(ctx context.Context, outcome string) error { return s.Statements.Accepted(ctx, id, outcome) }
				receipt.Resolve = func(ctx context.Context, outcome string, matched bool, restoreErr error) error {
					return s.Statements.Rejected(ctx, id, outcome, matched, restoreErr)
				}
			}
			receipt.Restore = restoreGeneration(col, match, raw)
			if !id.IsZero() {
				receipt.Restore = settleOnce(receipt.Restore)
			}
			return nil
		})
		if err == nil {
			return receipt, nil
		}
		// The transaction provider may wrap the driver error. Keep the driver's duplicate-key rules.
		if !store.MatchMongoError(err, mongo.IsDuplicateKeyError) {
			return nil, err
		}
		if err := clock.Wait(ctx, s.Waiter, time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("verification code reservation exhausted")
}
