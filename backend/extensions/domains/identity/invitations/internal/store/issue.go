package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (s *Store) CreateInvitation(ctx context.Context, uid int64, token, code string, now int64, allowed func() bool) (api.Invitation, error) {
	id, err := entropy.UUIDv7(nil)
	if err != nil {
		return api.Invitation{}, err
	}
	var invite Invitation
	err = s.Tx.Within(ctx, func(tx context.Context) error {
		issuer, created, restore, err := s.Issuer.LockIssuer(tx, uid, token)
		if err != nil {
			return err
		}
		if allowed != nil && !allowed() {
			return api.ErrOriginDenied
		}
		cutoff := now - (7 * 24 * time.Hour).Milliseconds()
		if created > cutoff {
			return api.ErrNewAccountCooldown
		}
		recent := dbconn.Database(s.Database).Collection(invitations).FindOne(tx, bson.M{"creatorUid": uid, "generationDateTime": bson.M{"$gt": cutoff}},
			options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
		if recent == nil {
			return api.ErrInvitationCooldown
		}
		if !errors.Is(recent, mongo.ErrNoDocuments) {
			return recent
		}
		invite = Invitation{
			InvitationID: id,
			CreatorUID:   uid,
			CreatorUUID:  issuer,
			Code:         code,
			Generated:    now,
			Edited:       now,
			Created:      now,
		}
		if _, err = dbconn.Database(s.Database).Collection(invitations).InsertOne(tx, invite); err != nil {
			return err
		}
		return restore()
	})
	return api.Invitation(invite), issueError(err)
}

func issueError(err error) (classified error) {
	if err == nil {
		return nil
	}
	classified = err
	defer func() { _ = recover() }()
	absent, ok := fault.As[interface {
		error
		AccountAbsent() bool
	}](err)
	if fault.Is(err, mongo.ErrNoDocuments) || (ok && absent.AccountAbsent()) {
		return api.ErrNotFound
	}
	if mongo.IsDuplicateKeyError(err) {
		return api.ErrCodeTaken
	}
	return err
}
