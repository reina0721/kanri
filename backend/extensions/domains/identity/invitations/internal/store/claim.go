package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func (s *Store) Available(ctx context.Context, code string) (bool, error) {
	if !api.ValidCode(code) {
		return false, nil
	}
	inv, err := s.Invitation(ctx, code)
	if errors.Is(err, api.ErrNotFound) {
		return false, nil
	}
	return err == nil && !inv.Disabled && inv.Assignee == nil, err
}
func (s *Store) Claim(ctx context.Context, code string, uid int64, uuid string, at int64) (bool, error) {
	db := dbconn.Database(s.Database)
	session := mongo.SessionFromContext(ctx)
	if session == nil || !session.TransactionRunning() {
		return false, errors.New("active invitation transaction required")
	}
	if session.Client() != db.Client() {
		return false, mongo.ErrWrongClient
	}
	result, err := db.Collection(invitations).UpdateOne(ctx, bson.M{"invitationCode": code, "disabled": false, "assignee": nil}, bson.M{"$set": bson.M{"assignee": uid, "assigneeUUID": uuid, "usedDateTime": at, "editDateTime": at}})
	if err != nil {
		return false, err
	}
	return result.MatchedCount == 1, nil
}
