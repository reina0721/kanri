package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
)

func (s *Store) CreateInvitation(ctx context.Context, uid int64, token, code string, now int64, allowed func() bool) (api.Invitation, error) {
	st, err := s.store()
	if err != nil {
		return api.Invitation{}, err
	}
	id, err := entropy.UUIDv7(nil)
	if err != nil {
		return api.Invitation{}, err
	}
	policy := LoadPolicy(ctx, s.RuntimeCfg)
	cutoff := now - (time.Duration(policy.UserCooldownHours) * time.Hour).Milliseconds()
	var invite Invitation

	// Co-located ACID path when invitations and accounts share the same physical datastore.
	if s.Router != nil {
		txErr := s.Router.WithinCoLocatedTx(ctx, []string{OwnerID, accountsOwnerID}, func(tx context.Context) error {
			issuer, created, restore, err := s.Issuer.LockIssuer(tx, uid, token)
			if err != nil {
				return err
			}
			if allowed != nil && !allowed() {
				return api.ErrOriginDenied
			}
			if created > cutoff {
				return api.ErrNewAccountCooldown
			}
			found, err := st.Collection(invitations).FindOne(
				tx,
				datastore.And(datastore.Eq("creatorUid", uid), datastore.Gt("generationDateTime", cutoff)),
				nil,
				datastore.WithOnePrimaryRead(),
			)
			if err != nil {
				return err
			}
			if found {
				return api.ErrInvitationCooldown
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
			if err := st.Collection(invitations).Insert(tx, invite); err != nil {
				return err
			}
			if restore != nil {
				return restore()
			}
			return nil
		})
		if txErr == nil {
			return api.Invitation(invite), nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return api.Invitation{}, issueError(txErr)
		}
	}

	// Split-store path: validate issuer eligibility via accounts port and atomically insert in invitations store.
	issuer, created, restore, err := s.Issuer.LockIssuer(ctx, uid, token)
	if err != nil {
		return api.Invitation{}, issueError(err)
	}
	if restore != nil {
		defer func() { _ = restore() }()
	}
	if allowed != nil && !allowed() {
		return api.Invitation{}, api.ErrOriginDenied
	}
	if created > cutoff {
		return api.Invitation{}, api.ErrNewAccountCooldown
	}

	s.splitIssueMu.Lock()
	defer s.splitIssueMu.Unlock()

	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(invitations)
		if err := col.LockForUpdate(tx, datastore.Eq("creatorUid", uid)); err != nil {
			return err
		}
		found, err := col.FindOne(
			tx,
			datastore.And(datastore.Eq("creatorUid", uid), datastore.Gt("generationDateTime", cutoff)),
			nil,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return err
		}
		if found {
			return api.ErrInvitationCooldown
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
		return col.Insert(tx, invite)
	})
	return api.Invitation(invite), issueError(err)
}

func (s *Store) AdminCreateInvitation(ctx context.Context, creatorUID int64, creatorUUID, code, note string, now int64) (api.Invitation, error) {
	st, err := s.store()
	if err != nil {
		return api.Invitation{}, err
	}
	id, err := entropy.UUIDv7(nil)
	if err != nil {
		return api.Invitation{}, err
	}
	invite := Invitation{
		InvitationID: id,
		CreatorUID:   creatorUID,
		CreatorUUID:  creatorUUID,
		Code:         code,
		Generated:    now,
		Note:         strings.TrimSpace(note),
		Edited:       now,
		Created:      now,
	}
	if err := st.Collection(invitations).Insert(ctx, invite); err != nil {
		return api.Invitation{}, issueError(err)
	}
	return api.Invitation(invite), nil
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
	if fault.Is(err, datastore.ErrNotFound) || (ok && absent.AccountAbsent()) {
		return api.ErrNotFound
	}
	if errors.Is(err, datastore.ErrDuplicateKey) {
		return api.ErrCodeTaken
	}
	return err
}
