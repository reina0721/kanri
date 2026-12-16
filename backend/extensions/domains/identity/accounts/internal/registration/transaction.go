package registration

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

const (
	accountsOwnerID    = "domains.accounts"
	invitationsOwnerID = "domains.invitations"
	profilesOwnerID    = "domains.profiles"
)

var (
	ErrInvitationUnavailable = errors.New("invitation unavailable")
	ErrQuizPassUnavailable   = errors.New("entrance quiz pass unavailable")
)

type invitationReleaser interface {
	Release(ctx context.Context, code, assigneeUUID string) error
}

type accountDeleter interface {
	DeleteAccountByUUID(ctx context.Context, accountID string) error
}

// Persist executes the dependent registration writes atomically inside one co-located
// transaction (or via an explicit compensating Saga when stores are split) under the
// default invite_only admission mode.
func (s *Accounts) Persist(ctx context.Context, record api.Credentials, name string, nickname *string, code, userAgent string, expiresAt int64) (int64, string, error) {
	return s.persistWithPolicy(ctx, record, name, nickname, api.RegistrationModeInviteOnly, code, "", api.SessionMeta{UserAgent: userAgent}, expiresAt)
}

func (s *Accounts) withinAccountsTx(ctx context.Context, fn func(context.Context) error) error {
	if s.Router == nil {
		return fn(ctx)
	}
	st, err := s.Router.For(accountsOwnerID).Store()
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, fn)
}

func (s *Accounts) createSession(ctx context.Context, record api.Credentials, uid int64, meta api.SessionMeta, expiresAt int64) (string, error) {
	if secStore, ok := s.Store.(api.SessionSecurityStore); ok {
		return secStore.CreateSessionWithMeta(ctx, record.UUID, uid, record.Token, meta, record.Created, expiresAt)
	}
	return s.Store.CreateSession(ctx, record.UUID, uid, record.Token, meta.UserAgent, record.Created, expiresAt)
}

func (s *Accounts) compensateAccount(ctx context.Context, accountID string) {
	if del, ok := s.Store.(accountDeleter); ok {
		_ = del.DeleteAccountByUUID(context.WithoutCancel(ctx), accountID)
	}
}

type profileCompensator interface {
	CleanupSeededProfile(ctx context.Context, uuid string) error
}

func (s *Accounts) compensateProvisionedAccount(ctx context.Context, accountID string) {
	cleanupCtx := context.WithoutCancel(ctx)
	if pc, ok := s.Profiles.(profileCompensator); ok {
		_ = pc.CleanupSeededProfile(cleanupCtx, accountID)
	}
	if s.LifecycleExec != nil {
		_ = s.LifecycleExec.RunHardDeleteHooks(cleanupCtx, accountID)
	}
	s.compensateAccount(cleanupCtx, accountID)
}

func (s *Accounts) compensateInvitation(ctx context.Context, inviteCode, accountID string) {
	if rel, ok := s.Invitations.(invitationReleaser); ok {
		_ = rel.Release(context.WithoutCancel(ctx), inviteCode, accountID)
	}
}

func (s *Accounts) persistWithPolicy(ctx context.Context, record api.Credentials, name string, nickname *string, mode, inviteCode, quizPassHash string, meta api.SessionMeta, expiresAt int64) (int64, string, error) {
	var (
		uid       int64
		sessionID string
	)
	owners := []string{accountsOwnerID, profilesOwnerID}
	if mode != api.RegistrationModeOpen && mode != api.RegistrationModeQuizPass {
		owners = []string{accountsOwnerID, invitationsOwnerID, profilesOwnerID}
	}

	coLocated := func(tx context.Context) error {
		next, err := s.Store.NextUID(tx)
		if err != nil {
			return err
		}
		uid = next
		switch mode {
		case api.RegistrationModeOpen:
			// Open mode requires no invitation code or entrance quiz pass.
		case api.RegistrationModeQuizPass:
			policyStore, ok := s.Store.(api.RegistrationPolicyStore)
			if !ok {
				return ErrQuizPassUnavailable
			}
			consumed, err := policyStore.ConsumeQuizPass(tx, quizPassHash, record.Created)
			if err != nil {
				return err
			}
			if !consumed {
				return ErrQuizPassUnavailable
			}
		default:
			ok, err := s.Invitations.Claim(tx, inviteCode, uid, record.UUID, record.Created)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvitationUnavailable
			}
		}
		record.UID = &uid
		if err := s.Store.InsertAccount(tx, record); err != nil {
			return err
		}
		sid, err := s.createSession(tx, record, uid, meta, expiresAt)
		if err != nil {
			return err
		}
		sessionID = sid
		return s.Profiles.Seed(tx, record.UUID, uid, name, nickname, record.Created)
	}

	if s.Router != nil {
		err := s.Router.WithinCoLocatedTx(ctx, owners, coLocated)
		if err == nil || !errors.Is(err, datastore.ErrCrossStoreTx) {
			return uid, sessionID, err
		}
	}

	// Split-store Saga:
	// 1. Allocate UID + claim invitation if required (with Release compensation).
	// 2. Persist account + session (and consume quiz pass if required) inside accounts local tx.
	// 3. Seed profile idempotently (compensate account + invitation on failure).
	next, err := s.Store.NextUID(ctx)
	if err != nil {
		return 0, "", err
	}
	uid = next

	inviteClaimed := false
	if mode != api.RegistrationModeOpen && mode != api.RegistrationModeQuizPass {
		ok, err := s.Invitations.Claim(ctx, inviteCode, uid, record.UUID, record.Created)
		if err != nil {
			return 0, "", err
		}
		if !ok {
			return 0, "", ErrInvitationUnavailable
		}
		inviteClaimed = true
	}

	if err := s.withinAccountsTx(ctx, func(tx context.Context) error {
		if mode == api.RegistrationModeQuizPass {
			policyStore, ok := s.Store.(api.RegistrationPolicyStore)
			if !ok {
				return ErrQuizPassUnavailable
			}
			consumed, err := policyStore.ConsumeQuizPass(tx, quizPassHash, record.Created)
			if err != nil {
				return err
			}
			if !consumed {
				return ErrQuizPassUnavailable
			}
		}
		record.UID = &uid
		if err := s.Store.InsertAccount(tx, record); err != nil {
			return err
		}
		sid, err := s.createSession(tx, record, uid, meta, expiresAt)
		if err != nil {
			return err
		}
		sessionID = sid
		return nil
	}); err != nil {
		if inviteClaimed {
			s.compensateInvitation(ctx, inviteCode, record.UUID)
		}
		return 0, "", err
	}

	if err := s.Profiles.Seed(ctx, record.UUID, uid, name, nickname, record.Created); err != nil {
		s.compensateAccount(ctx, record.UUID)
		if inviteClaimed {
			s.compensateInvitation(ctx, inviteCode, record.UUID)
		}
		return 0, "", err
	}

	return uid, sessionID, nil
}
