package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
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
	var oldUID int64
	run := func(opCtx context.Context) error {
		var current struct {
			UUID string `bson:"UUID"`
			UID  *int64 `bson:"uid"`
		}
		err := s.accounts().FindOne(opCtx,
			bson.M{"UUID": accountID},
			options.FindOne().SetProjection(bson.M{"_id": 0, "UUID": 1, "uid": 1}),
		).Decode(&current)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return absentAccount{err}
		}
		if err != nil {
			return err
		}
		if current.UID != nil {
			oldUID = *current.UID
			if oldUID == newUID {
				return nil
			}
		}

		// Pre-check uniqueness before mutating user-auths so callers receive a
		// deterministic conflict error even in setups without replica-set rollbacks.
		clashErr := s.accounts().FindOne(opCtx,
			bson.M{"uid": newUID, "UUID": bson.M{"$ne": accountID}},
			options.FindOne().SetProjection(bson.M{"_id": 1}),
		).Err()
		if clashErr == nil {
			return uidConflictError{}
		}
		if !errors.Is(clashErr, mongo.ErrNoDocuments) {
			return clashErr
		}

		filter := bson.M{"UUID": accountID}
		if current.UID != nil {
			filter["uid"] = *current.UID
		}
		res, err := s.accounts().UpdateOne(opCtx, filter, bson.M{
			"$set": bson.M{
				"uid":          newUID,
				"editDateTime": s.nowMillis(),
			},
		})
		if err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return uidConflictError{cause: err}
			}
			return err
		}
		if res.MatchedCount != 1 {
			existsErr := s.accounts().FindOne(opCtx, bson.M{"UUID": accountID}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
			if errors.Is(existsErr, mongo.ErrNoDocuments) {
				return absentAccount{existsErr}
			}
			return uidConflictError{}
		}

		if _, err := s.sessions().UpdateMany(opCtx,
			bson.M{"accountId": accountID, "revokedAt": nil},
			bson.M{"$set": bson.M{"uid": newUID}},
		); err != nil {
			return err
		}
		return nil
	}

	if s.tx != nil {
		if err := s.tx.Within(ctx, run); err != nil {
			return 0, err
		}
	} else {
		if err := run(ctx); err != nil {
			return 0, err
		}
	}

	s.invalidateAccountSessions(ctx, accountID)
	return oldUID, nil
}
