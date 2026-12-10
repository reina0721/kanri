package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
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
			Inc("factorRevision", 1).Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt").Set("passwordHashHash", password).
			Set("token", token).
			Set("passwordUpdateDateTime", now).
			Set("editDateTime", now),
	)
}
