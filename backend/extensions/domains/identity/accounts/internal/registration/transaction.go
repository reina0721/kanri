package registration

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

var (
	ErrInvitationUnavailable = errors.New("invitation unavailable")
	ErrQuizPassUnavailable   = errors.New("entrance quiz pass unavailable")
)

// Persist executes the dependent registration writes atomically inside one transaction
// under the default invite_only admission mode.
func (s *Accounts) Persist(ctx context.Context, record api.Credentials, name string, nickname *string, code, userAgent string, expiresAt int64) (int64, string, error) {
	return s.persistWithPolicy(ctx, record, name, nickname, api.RegistrationModeInviteOnly, code, "", api.SessionMeta{UserAgent: userAgent}, expiresAt)
}

func (s *Accounts) persistWithPolicy(ctx context.Context, record api.Credentials, name string, nickname *string, mode, inviteCode, quizPassHash string, meta api.SessionMeta, expiresAt int64) (int64, string, error) {
	var (
		uid       int64
		sessionID string
	)
	err := s.Tx.Within(ctx, func(tx context.Context) error {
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
		if err = s.Store.InsertAccount(tx, record); err != nil {
			return err
		}
		var sid string
		if secStore, ok := s.Store.(api.SessionSecurityStore); ok {
			sid, err = secStore.CreateSessionWithMeta(tx, record.UUID, uid, record.Token, meta, record.Created, expiresAt)
		} else {
			sid, err = s.Store.CreateSession(tx, record.UUID, uid, record.Token, meta.UserAgent, record.Created, expiresAt)
		}
		if err != nil {
			return err
		}
		sessionID = sid
		return s.Profiles.Seed(tx, record.UUID, uid, name, nickname, record.Created)
	})
	return uid, sessionID, err
}
