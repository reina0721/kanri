package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type lockFailure string

func (e lockFailure) AccountLockReason() string { return string(e) }
func (e lockFailure) Error() string {
	if e == "user" {
		return "account UID missing"
	}
	return "invalid account session"
}
func (e lockFailure) Is(other error) bool {
	var target interface{ AccountLockReason() string }
	return errors.As(other, &target) && target.AccountLockReason() == string(e)
}

const ErrAccountLockUser lockFailure = "user"
const ErrAccountLockSession lockFailure = "session"

// The owner write serializes mutations across server instances and conflicts
// with concurrent credential rotations. The transaction restores its preimage.
func (s *Store) LockSession(ctx context.Context, uuid, token string) (int64, func() error, error) {
	if err := s.requireTransaction(ctx); err != nil {
		return 0, nil, err
	}
	accounts := dbconn.Database(s.db).Collection("user-auths")
	filter := bson.M{"UUID": uuid, "token": token}
	var previous struct {
		UID  int64         `bson:"uid"`
		Lock bson.RawValue `bson:"_blockWriteLock"`
	}
	err := mongo.ErrNoDocuments
	if token != "" {
		err = accounts.FindOneAndUpdate(ctx, filter, bson.M{"$set": bson.M{"_blockWriteLock": bson.NewObjectID()}},
			options.FindOneAndUpdate().SetProjection(bson.M{"uid": 1, "_blockWriteLock": 1})).Decode(&previous)
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		var owner struct {
			UID int64 `bson:"uid"`
		}
		err = accounts.FindOne(ctx, bson.M{"UUID": uuid}, options.FindOne().SetProjection(bson.M{"uid": 1})).Decode(&owner)
		if errors.Is(err, mongo.ErrNoDocuments) || (err == nil && owner.UID == 0) {
			return 0, nil, ErrAccountLockUser
		}
		if err == nil {
			return 0, nil, ErrAccountLockSession
		}
	}
	if err != nil {
		return 0, nil, err
	}
	if previous.UID == 0 {
		return 0, nil, ErrAccountLockUser
	}
	restore := func() error {
		update := bson.M{"$unset": bson.M{"_blockWriteLock": ""}}
		if previous.Lock.Type != 0 {
			update = bson.M{"$set": bson.M{"_blockWriteLock": previous.Lock}}
		}
		_, err := accounts.UpdateOne(ctx, filter, update)
		return err
	}
	return previous.UID, restore, nil
}
