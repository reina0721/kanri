package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (*Store) ValidEmail(s string) bool { return identifier.Email.MatchString(s) }

func (s *Store) FactorSession(ctx context.Context, uuid, token string) (string, string, string, string, string, error) {
	if uuid == "" {
		return "", "", "", "", "", absentAccount{mongo.ErrNoDocuments}
	}
	filter := bson.M{"UUID": uuid}
	if token != "" {
		filter["token"] = token
	}
	return s.factor(ctx, filter)
}
func (s *Store) FactorByEmail(ctx context.Context, email string) (string, string, string, string, string, error) {
	return s.factor(ctx, bson.M{"emailLowerCase": email})
}
func (s *Store) factor(ctx context.Context, filter bson.M) (string, string, string, string, string, error) {
	projection := bson.M{"UUID": 1, "email": 1, "emailLowerCase": 1, "authenticatorType": 1, "passwordHashHash": 1}
	cur, err := s.accounts().Find(ctx, filter, options.Find().SetProjection(projection).SetLimit(2))
	if err != nil {
		return "", "", "", "", "", err
	}
	var rows []document
	if err = cur.All(ctx, &rows); err != nil {
		return "", "", "", "", "", err
	}
	if len(rows) != 1 {
		return "", "", "", "", "", absentAccount{mongo.ErrNoDocuments}
	}
	a := rows[0]
	return a.UUID, a.Email, a.EmailLower, a.Factor, a.Password, nil
}
func (s *Store) EnrollFactor(ctx context.Context, uuid, token, method string, at int64) error {
	if method != "email" && method != "totp" {
		return errors.New("unknown authentication method")
	}
	where := bson.M{"UUID": uuid, "authenticatorType": bson.M{"$nin": bson.A{"totp", "email"}}}
	if token != "" {
		where["token"] = token
	}
	return s.updateFactor(ctx, where, bson.M{"authenticatorType": method, "editDateTime": at})
}
func (s *Store) FinishTOTPLogin(ctx context.Context, uuid, token string, recovered bool, at int64) error {
	change := bson.M{"editDateTime": at}
	if recovered {
		change["authenticatorType"] = "none"
	}
	where := bson.M{"UUID": uuid, "authenticatorType": "totp"}
	if token != "" {
		where["token"] = token
	}
	return s.updateFactor(ctx, where, change)
}
func (s *Store) DisableFactor(ctx context.Context, uuid, token, passwordHashHash, method string, at int64) error {
	where := bson.M{"UUID": uuid, "passwordHashHash": passwordHashHash, "authenticatorType": method}
	if token != "" {
		where["token"] = token
	}
	return s.updateFactor(ctx, where, bson.M{"authenticatorType": "none", "editDateTime": at})
}
func (s *Store) updateFactor(ctx context.Context, where, change bson.M) error {
	res, err := s.accounts().UpdateOne(ctx, where, bson.M{"$set": change})
	if err != nil {
		return err
	}
	if res.MatchedCount != 1 {
		return staleFactor{}
	}
	return nil
}

// staleFactor marks a conditional write which no longer matched its proof.
type staleFactor struct{}

func (staleFactor) AccountAbsent() bool { return true }

func (staleFactor) Error() string { return "factor state changed during update" }
func (staleFactor) Unwrap() error { return mongo.ErrNoDocuments }
