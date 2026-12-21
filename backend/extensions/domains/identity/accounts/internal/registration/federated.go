package registration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

func credsToFederated(c api.Credentials, created bool, now int64) api.FederatedAccount {
	var uid int64
	if c.UID != nil {
		uid = *c.UID
	}
	return api.FederatedAccount{
		AccountID:          c.UUID,
		UID:                uid,
		Email:              c.Email,
		Roles:              append([]string(nil), c.Roles...),
		Created:            created,
		Banned:             c.IsBanned(now),
		LifecycleState:     c.EffectiveLifecycleState(),
		MustChangePassword: c.MustChangePassword,
	}
}

func (s *Accounts) LookupAccountByEmail(ctx context.Context, email string) (api.FederatedAccount, bool, error) {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return api.FederatedAccount{}, false, nil
	}
	c, err := s.Store.ByEmail(ctx, trimmed)
	if err != nil {
		if api.IsMissing(err) {
			return api.FederatedAccount{}, false, nil
		}
		return api.FederatedAccount{}, false, err
	}
	return credsToFederated(c, false, clock.Now(s.Clock).UnixMilli()), true, nil
}

func (s *Accounts) LookupAccountByID(ctx context.Context, accountID string) (api.FederatedAccount, bool, error) {
	trimmed := strings.TrimSpace(accountID)
	if trimmed == "" {
		return api.FederatedAccount{}, false, nil
	}
	c, err := s.Store.ByAccountID(ctx, trimmed)
	if err != nil {
		if api.IsMissing(err) {
			return api.FederatedAccount{}, false, nil
		}
		return api.FederatedAccount{}, false, err
	}
	return credsToFederated(c, false, clock.Now(s.Clock).UnixMilli()), true, nil
}

func (s *Accounts) EnsureFederatedAccount(ctx context.Context, in api.FederatedProvisionInput) (api.FederatedAccount, error) {
	email := strings.TrimSpace(in.Email)
	if email == "" {
		return api.FederatedAccount{}, errors.New("email is required")
	}
	existing, found, err := s.LookupAccountByEmail(ctx, email)
	if err != nil {
		return api.FederatedAccount{}, err
	}
	if found {
		return existing, nil
	}
	if !in.AllowCreate {
		return api.FederatedAccount{}, errors.New("account not found and auto-provisioning disabled")
	}
	username := strings.TrimSpace(in.Username)
	if username == "" {
		if at := strings.IndexByte(email, '@'); at > 0 {
			username = email[:at]
		} else {
			username = "user"
		}
	}
	var nick *string
	if n := strings.TrimSpace(in.Nickname); n != "" {
		nick = &n
	}
	// Generate a strong random password satisfying all password complexity policies (never known/used interactively).
	rawPwd := make([]byte, 24)
	if _, rErr := rand.Read(rawPwd); rErr != nil {
		return api.FederatedAccount{}, rErr
	}
	strongPwd := "Aa1!" + base64.RawURLEncoding.EncodeToString(rawPwd)
	res := s.AdminCreateUser(ctx, api.AdminCreateUserInput{
		Email:             email,
		Username:          username,
		Password:          strongPwd,
		Nickname:          nick,
		Roles:             in.Roles,
		ActorID:           in.ActorID,
		ActorIsSuperAdmin: true,
	})
	if res.State != api.AccountRegistered {
		if res.Cause != nil {
			return api.FederatedAccount{}, res.Cause
		}
		return api.FederatedAccount{}, fmt.Errorf("federated account provisioning failed (state=%d)", res.State)
	}
	return api.FederatedAccount{
		AccountID: res.AccountID,
		UID:       res.UID,
		Email:     res.Email,
		Roles:     res.Roles,
		Created:   true,
	}, nil
}

func (s *Accounts) IssueInteractiveSession(ctx context.Context, accountID, userAgent string) (api.FederatedSession, error) {
	c, err := s.Store.ByAccountID(ctx, strings.TrimSpace(accountID))
	if err != nil {
		return api.FederatedSession{}, err
	}
	now := clock.Now(s.Clock).UnixMilli()
	if c.IsBanned(now) {
		return api.FederatedSession{}, errors.New("account is banned")
	}
	if c.IsSoftDeleted() || c.IsAnonymized() {
		return api.FederatedSession{}, errors.New("account is deleted")
	}
	if c.IsDeactivating() {
		return api.FederatedSession{}, errors.New("account is deactivating")
	}
	if c.IsMemorialized() {
		return api.FederatedSession{}, errors.New("account is memorialized")
	}
	if c.MustChangePassword {
		return api.FederatedSession{}, errors.New("password change required")
	}
	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		return api.FederatedSession{}, err
	}
	var uid int64
	if c.UID != nil {
		uid = *c.UID
	}
	sessionTTL := defaultSessionTTL
	if s.RuntimeCfg != nil {
		sessionTTL = credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg).SessionTTL()
	}
	expiresAt := now + sessionTTL.Milliseconds()
	sid, err := s.Store.CreateSession(ctx, c.UUID, uid, rawToken, userAgent, now, expiresAt)
	if err != nil {
		return api.FederatedSession{}, err
	}
	return api.FederatedSession{
		AccountID: c.UUID,
		UID:       uid,
		SessionID: sid,
		Token:     rawToken,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *Accounts) OffboardAccount(ctx context.Context, accountID, reason, actorID string) error {
	c, err := s.Store.ByAccountID(ctx, strings.TrimSpace(accountID))
	if err != nil {
		return err
	}
	now := clock.Now(s.Clock).UnixMilli()
	var uid int64
	if c.UID != nil {
		uid = *c.UID
	}
	if uid > 0 {
		if _, err := s.Store.SetRestriction(ctx, uid, "banned", nil, reason, actorID, now); err != nil {
			return err
		}
	}
	return s.Store.RevokeAllSessions(ctx, c.UUID, "", now)
}

func (s *Accounts) ReactivateAccount(ctx context.Context, accountID, actorID string) error {
	c, err := s.Store.ByAccountID(ctx, strings.TrimSpace(accountID))
	if err != nil {
		return err
	}
	var uid int64
	if c.UID != nil {
		uid = *c.UID
	}
	if uid > 0 {
		_, err = s.Store.ClearRestriction(ctx, uid, actorID, clock.Now(s.Clock).UnixMilli())
		return err
	}
	return nil
}

type federatedAccountPageStore interface {
	ListAccountsPaginated(ctx context.Context, offset, limit int) ([]api.Credentials, int64, error)
}

// ListFederatedAccounts returns a paginated slice of non-anonymized accounts for SCIM 2.0 Users listing.
func (s *Accounts) ListFederatedAccounts(ctx context.Context, startIndex, count int) ([]api.FederatedAccount, int64, error) {
	lister, ok := s.Store.(federatedAccountPageStore)
	if !ok {
		return []api.FederatedAccount{}, 0, nil
	}
	if startIndex < 1 {
		startIndex = 1
	}
	if count <= 0 {
		count = 100
	}
	if count > 200 {
		count = 200
	}
	rows, total, err := lister.ListAccountsPaginated(ctx, startIndex-1, count)
	if err != nil {
		return nil, 0, err
	}
	now := clock.Now(s.Clock).UnixMilli()
	out := make([]api.FederatedAccount, 0, len(rows))
	for _, row := range rows {
		out = append(out, credsToFederated(row, false, now))
	}
	return out, total, nil
}
