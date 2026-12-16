package store

import (
	"context"
	"crypto/subtle"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

func (s *Store) Logout(ctx context.Context, uuid, token, newToken, hint string, now int64) error {
	_, err := s.LogoutMatched(ctx, uuid, token, newToken, hint, now)
	return err
}

func (s *Store) LogoutMatched(ctx context.Context, uuid, token, newToken, _ string, now int64) (bool, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	matched, err := col.UpdateOne(ctx,
		datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("token", token)),
		datastore.NewUpdate().Set("token", newToken).Set("editDateTime", now),
	)
	return err == nil && matched == 1, err
}

// A credential or factor rotation between proof validation and update invalidates the write.
func (s *Store) changeCredentials(ctx context.Context, previous api.Credentials, upd datastore.Update) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	filters := []datastore.Filter{
		revisionFilter(previous.FactorRevision), datastore.Ne("factorResetPending", true), datastore.Eq("UUID", previous.UUID),
		datastore.Eq("emailLowerCase", previous.EmailLower),
		datastore.Eq("passwordHashHash", previous.Password),
	}
	if previous.Factor != "" {
		filters = append(filters, datastore.Eq("authenticatorType", previous.Factor))
	}
	matched, err := col.UpdateOne(ctx, datastore.And(filters...), upd)
	if err == nil && matched != 1 {
		return absentAccount{datastore.ErrNotFound}
	}
	return err
}

func (s *Store) SetEmail(ctx context.Context, previous api.Credentials, email string, now int64) error {
	if err := s.changeCredentials(ctx, previous,
		datastore.NewUpdate().
			Inc("factorRevision", 1).Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt").Set("email", email).
			Set("emailLowerCase", strings.ToLower(email)).
			Set("editDateTime", now),
	); err != nil {
		return err
	}
	var uid int64
	if previous.UID != nil {
		uid = *previous.UID
	}
	datastore.AfterCommit(ctx, func() {
		s.invalidateDirectoryEntry(previous.UUID, uid)
		s.invalidateAccountSessionsNow(context.Background(), previous.UUID)
	})
	return nil
}

func (s *Store) SetPassword(ctx context.Context, previous api.Credentials, password, token, _ string, now int64) error {
	return s.changeCredentials(ctx, previous,
		datastore.NewUpdate().
			Inc("factorRevision", 1).Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt").
			Unset("mustChangePassword").Unset("passwordChangeTokenHash").Unset("passwordChangeExpiresAt").
			Set("passwordHashHash", password).
			Set("token", token).
			Set("passwordUpdateDateTime", now).
			Set("editDateTime", now),
	)
}

// SetMustChangePassword toggles the forced-password-change flag on an account.
func (s *Store) SetMustChangePassword(ctx context.Context, accountID string, required bool, now int64) error {
	if strings.TrimSpace(accountID) == "" {
		return absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	upd := datastore.NewUpdate().Set("editDateTime", now).Unset("passwordChangeTokenHash").Unset("passwordChangeExpiresAt")
	if required {
		upd = upd.Set("mustChangePassword", true)
	} else {
		upd = upd.Unset("mustChangePassword")
	}
	matched, err := col.UpdateOne(ctx, datastore.Eq("UUID", accountID), upd)
	if err == nil && matched != 1 {
		return absentAccount{datastore.ErrNotFound}
	}
	return err
}

// IssuePasswordChangeToken stores a hashed short-lived token scoped exclusively to forced password rotation.
func (s *Store) IssuePasswordChangeToken(ctx context.Context, accountID, rawToken string, expiresAt int64) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	matched, err := col.UpdateOne(ctx,
		datastore.And(
			datastore.Eq("UUID", accountID),
			datastore.Nin("lifecycleState", "soft_deleted", "anonymized", "memorialized", "deactivating"),
		),
		datastore.NewUpdate().
			Set("passwordChangeTokenHash", credentials.HashSessionToken(rawToken)).
			Set("passwordChangeExpiresAt", expiresAt),
	)
	if err == nil && matched != 1 {
		return absentAccount{datastore.ErrNotFound}
	}
	return err
}

// ByPasswordChangeToken validates a pwd_<accountId>.<secret> token in constant time and returns the account.
func (s *Store) ByPasswordChangeToken(ctx context.Context, rawToken string, now int64) (api.Credentials, error) {
	if !strings.HasPrefix(rawToken, "pwd_") {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	rest := strings.TrimPrefix(rawToken, "pwd_")
	dot := strings.IndexByte(rest, '.')
	if dot <= 0 || dot >= len(rest)-1 {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	accountID := rest[:dot]
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var doc document
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Credentials{}, err
	}
	if !found || doc.PasswordChangeTokenHash == "" || doc.PasswordChangeExpiresAt == nil || *doc.PasswordChangeExpiresAt <= now {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	want := credentials.HashSessionToken(rawToken)
	if subtle.ConstantTimeCompare([]byte(doc.PasswordChangeTokenHash), []byte(want)) != 1 {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(doc), nil
}
