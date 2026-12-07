package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

func (*Store) ValidEmail(s string) bool { return identifier.Email.MatchString(s) }

func (s *Store) FactorSession(ctx context.Context, uuid, token string) (string, string, string, string, string, error) {
	if uuid == "" {
		return "", "", "", "", "", absentAccount{datastore.ErrNotFound}
	}
	filters := []datastore.Filter{datastore.Eq("UUID", uuid)}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.factor(ctx, datastore.And(filters...))
}

func (s *Store) FactorByEmail(ctx context.Context, email string) (string, string, string, string, string, error) {
	return s.factor(ctx, datastore.Eq("emailLowerCase", email))
}

func (s *Store) factor(ctx context.Context, filter datastore.Filter) (string, string, string, string, string, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return "", "", "", "", "", err
	}
	rows, err := datastore.FindAll[document](ctx, col, filter, datastore.WithLimit(2))
	if err != nil {
		return "", "", "", "", "", err
	}
	if len(rows) != 1 {
		return "", "", "", "", "", absentAccount{datastore.ErrNotFound}
	}
	a := rows[0]
	return a.UUID, a.Email, a.EmailLower, a.Factor, a.Password, nil
}

func (s *Store) EnrollFactor(ctx context.Context, uuid, token, method string, at int64) error {
	if method != "email" && method != "totp" {
		return errors.New("unknown authentication method")
	}
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Or(
			datastore.Eq("authenticatorType", nil),
			datastore.Nin("authenticatorType", "totp", "email"),
		),
	}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.updateFactor(ctx, datastore.And(filters...),
		datastore.NewUpdate().Set("authenticatorType", method).Set("editDateTime", at),
	)
}

func (s *Store) FinishTOTPLogin(ctx context.Context, uuid, token string, recovered bool, at int64) error {
	upd := datastore.NewUpdate().Set("editDateTime", at)
	if recovered {
		upd = upd.Set("authenticatorType", "none")
	}
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Eq("authenticatorType", "totp"),
	}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.updateFactor(ctx, datastore.And(filters...), upd)
}

func (s *Store) DisableFactor(ctx context.Context, uuid, token, passwordHashHash, method string, at int64) error {
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Eq("passwordHashHash", passwordHashHash),
		datastore.Eq("authenticatorType", method),
	}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.updateFactor(ctx, datastore.And(filters...),
		datastore.NewUpdate().Set("authenticatorType", "none").Set("editDateTime", at),
	)
}

func (s *Store) updateFactor(ctx context.Context, where datastore.Filter, upd datastore.Update) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	matched, err := col.UpdateOne(ctx, where, upd)
	if err != nil {
		return err
	}
	if matched != 1 {
		return staleFactor{}
	}
	return nil
}

// staleFactor marks a conditional write which no longer matched its proof.
type staleFactor struct{}

func (staleFactor) AccountAbsent() bool { return true }
func (staleFactor) Error() string       { return "factor state changed during update" }
func (staleFactor) Unwrap() error       { return datastore.ErrNotFound }
