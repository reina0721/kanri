package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

func (*Store) ValidEmail(s string) bool { return identifier.Email.MatchString(s) }

func (s *Store) FactorSession(ctx context.Context, uuid, token string) (string, string, string, string, string, int64, error) {
	if uuid == "" {
		return "", "", "", "", "", 0, absentAccount{datastore.ErrNotFound}
	}
	filters := []datastore.Filter{datastore.Eq("UUID", uuid)}
	if token != "" {
		filters = append(filters, s.factorCredential(token))
	}
	return s.factor(ctx, datastore.And(filters...))
}

func (s *Store) FactorByEmail(ctx context.Context, email string) (string, string, string, string, string, int64, error) {
	return s.factor(ctx, datastore.Eq("emailLowerCase", email))
}

func (s *Store) factor(ctx context.Context, filter datastore.Filter) (string, string, string, string, string, int64, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return "", "", "", "", "", 0, err
	}
	rows, err := datastore.FindAll[document](ctx, col, datastore.And(filter, datastore.Ne("factorResetPending", true)), datastore.WithLimit(2), datastore.WithPrimaryRead())
	if err != nil {
		return "", "", "", "", "", 0, err
	}
	if len(rows) != 1 {
		return "", "", "", "", "", 0, absentAccount{datastore.ErrNotFound}
	}
	a := rows[0]
	return a.UUID, a.Email, a.EmailLower, a.Factor, a.Password, a.FactorRevision, nil
}

func revisionFilter(rev int64) datastore.Filter {
	if rev == 0 {
		return datastore.Or(datastore.Eq("factorRevision", nil), datastore.Eq("factorRevision", 0))
	}
	return datastore.Eq("factorRevision", rev)
}

func (s *Store) EnrollTOTP(ctx context.Context, uuid, token string, rev, at int64) error {
	return s.enrollFactor(ctx, uuid, token, "totp", at, revisionFilter(rev))
}
func (s *Store) EnrollEmail(ctx context.Context, uuid, token, email, password string, rev, at int64) error {
	if email == "" || password == "" {
		return staleFactor{}
	}
	return s.enrollFactor(ctx, uuid, token, "email", at, revisionFilter(rev), datastore.Eq("emailLowerCase", email), datastore.Eq("passwordHashHash", password))
}

func (s *Store) enrollFactor(ctx context.Context, uuid, token, method string, at int64, evidence ...datastore.Filter) error {
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Or(
			datastore.Eq("authenticatorType", nil),
			datastore.Nin("authenticatorType", "totp", "email"),
		),
	}
	if token != "" {
		filters = append(filters, s.factorCredential(token))
	}
	filters = append(filters, datastore.Ne("factorResetPending", true))
	filters = append(filters, evidence...)
	return s.updateFactor(ctx, datastore.And(filters...),
		datastore.NewUpdate().Inc("factorRevision", 1).Set("authenticatorType", method).Set("editDateTime", at).Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt"),
	)
}

func (s *Store) factorCredential(token string) datastore.Filter {
	if strings.HasPrefix(token, "enr_") {
		return datastore.And(datastore.Eq("enrollmentTokenHash", credentials.HashSessionToken(token)), datastore.Gt("enrollmentExpiresAt", s.nowMillis()), enrollableAccount(s.nowMillis()))
	}
	return datastore.Eq("token", token)
}

func enrollableAccount(now int64) datastore.Filter {
	return datastore.And(
		datastore.Ne("factorResetPending", true), datastore.Nin("authenticatorType", "totp", "email"),
		datastore.Nin("lifecycleState", "deactivating", "memorialized", "anonymized", "soft_deleted"),
		datastore.Or(datastore.And(datastore.Eq("bannedUntil", nil), datastore.Ne("restrictionState", "banned")), datastore.And(datastore.Gt("bannedUntil", 0), datastore.Lte("bannedUntil", now))),
	)
}

func (s *Store) IssueEnrollment(ctx context.Context, a api.Credentials, token string, expiresAt int64) error {
	return s.updateFactor(ctx, datastore.And(datastore.Eq("UUID", a.UUID), datastore.Eq("passwordHashHash", a.Password), revisionFilter(a.FactorRevision), enrollableAccount(s.nowMillis())),
		datastore.NewUpdate().Set("enrollmentTokenHash", credentials.HashSessionToken(token)).Set("enrollmentExpiresAt", expiresAt))
}

func (s *Store) FinishTOTPLogin(ctx context.Context, uuid, token string, recovered bool, rev, at int64) error {
	upd := datastore.NewUpdate().Set("editDateTime", at)
	if recovered {
		upd = upd.Inc("factorRevision", 1).Set("authenticatorType", "none")
	}
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Eq("authenticatorType", "totp"), datastore.Ne("factorResetPending", true), revisionFilter(rev),
	}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.updateFactor(ctx, datastore.And(filters...), upd)
}

func (s *Store) DisableFactor(ctx context.Context, uuid, token, passwordHashHash, method string, rev, at int64) error {
	filters := []datastore.Filter{
		datastore.Eq("UUID", uuid),
		datastore.Eq("passwordHashHash", passwordHashHash),
		datastore.Eq("authenticatorType", method), datastore.Ne("factorResetPending", true), revisionFilter(rev),
	}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	return s.updateFactor(ctx, datastore.And(filters...),
		datastore.NewUpdate().Inc("factorRevision", 1).Set("authenticatorType", "none").Set("editDateTime", at),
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
