package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func (s *Store) Logout(ctx context.Context, uuid, token, newToken, hint string, now int64) error {
	_, err := s.LogoutMatched(ctx, uuid, token, newToken, hint, now)
	return err
}

func (s *Store) LogoutMatched(ctx context.Context, uuid, token, newToken, _ string, now int64) (bool, error) {
	result, err := s.accounts().UpdateOne(ctx, bson.M{"UUID": uuid, "token": token},
		bson.M{"$set": bson.M{"token": newToken, "editDateTime": now}})
	return err == nil && result.MatchedCount == 1, err
}

// A credential or factor rotation between proof validation and update invalidates the write.
func (s *Store) changeCredentials(ctx context.Context, previous api.Credentials, changes bson.M) error {
	filter := bson.M{"UUID": previous.UUID, "emailLowerCase": previous.EmailLower, "passwordHashHash": previous.Password}
	if previous.Factor != "" {
		filter["authenticatorType"] = previous.Factor
	}
	res, err := s.accounts().UpdateOne(ctx, filter, bson.M{"$set": changes})
	if err == nil && res.MatchedCount != 1 {
		return absentAccount{mongo.ErrNoDocuments}
	}
	return err
}

func (s *Store) SetEmail(ctx context.Context, previous api.Credentials, email string, now int64) error {
	return s.changeCredentials(ctx, previous, bson.M{"email": email, "emailLowerCase": strings.ToLower(email), "editDateTime": now})
}

func (s *Store) SetPassword(ctx context.Context, previous api.Credentials, password, token, _ string, now int64) error {
	return s.changeCredentials(ctx, previous, bson.M{"passwordHashHash": password, "token": token, "passwordUpdateDateTime": now, "editDateTime": now})
}
