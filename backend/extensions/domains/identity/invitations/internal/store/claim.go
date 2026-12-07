package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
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

// Claim atomically claims an available invitation code. Works both inside a
// co-located registration transaction and as a standalone split-store Saga step.
func (s *Store) Claim(ctx context.Context, code string, uid int64, uuid string, at int64) (bool, error) {
	st, err := s.store()
	if err != nil {
		return false, err
	}
	filter := datastore.And(
		datastore.Eq("invitationCode", code),
		datastore.Eq("disabled", false),
		datastore.Eq("assignee", nil),
	)
	upd := datastore.NewUpdate().
		Set("assignee", uid).
		Set("assigneeUUID", uuid).
		Set("usedDateTime", at).
		Set("editDateTime", at)
	matched, err := st.Collection(invitations).UpdateOne(ctx, filter, upd)
	if err != nil {
		return false, err
	}
	return matched == 1, nil
}

// Release reverts a previously claimed invitation during split-store Saga compensation.
func (s *Store) Release(ctx context.Context, code, assigneeUUID string) error {
	if code == "" || assigneeUUID == "" {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	filter := datastore.And(
		datastore.Eq("invitationCode", code),
		datastore.Eq("assigneeUUID", assigneeUUID),
	)
	upd := datastore.NewUpdate().
		Unset("assignee").
		Unset("assigneeUUID").
		Unset("usedDateTime")
	_, err = st.Collection(invitations).UpdateOne(ctx, filter, upd)
	return err
}
