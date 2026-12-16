package session

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

func (s *Accounts) EmailExists(ctx context.Context, email string) security.SessionResult {
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Lookup, admission.Subject{})
	if !allowed {
		return security.SessionResult{State: security.EmailLookupRateLimited, RetryAfterSeconds: retryAfter}
	}
	defer release()
	if !identifier.Email.MatchString(email) {
		return security.SessionResult{State: security.InvalidEmail}
	}
	ok, err := s.Store.EmailExists(ctx, email)
	if err != nil {
		return security.SessionResult{State: security.EmailReadFailed, Cause: err}
	}
	if ok {
		return security.SessionResult{State: security.EmailPresent}
	}
	return security.SessionResult{State: security.EmailAbsent}
}

func (s *Accounts) Logout(ctx context.Context, principal access.Principal) security.SessionResult {
	event := audit.Event{
		Action:  audit.Define("accounts.logout"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("account", principal.AccountID),
		Outcome: audit.Unchanged,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	if principal.SessionID != "" {
		at := clock.Now(s.Clock).UnixMilli()
		event.Outcome = audit.Unconfirmed
		if err := s.Store.RevokeSession(ctx, principal.SessionID, at); err != nil {
			event.Outcome = audit.WriteFailure(err)
			return security.SessionResult{State: security.LogoutWriteFailed, Cause: err}
		}
		event.Outcome = audit.Succeeded
	}
	return security.SessionResult{State: security.LoggedOut}
}

func (s *Accounts) ListSessions(ctx context.Context, accountID string) ([]api.SessionInfo, error) {
	return s.Store.ListActiveSessions(ctx, accountID, clock.Now(s.Clock).UnixMilli())
}

func (s *Accounts) RevokeOwnedSession(ctx context.Context, principal access.Principal, targetSessionID string) (bool, error) {
	event := audit.Event{
		Action:  audit.Define("accounts.session.revoke"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("session", targetSessionID),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	ok, err := s.Store.RevokeOwnedSession(ctx, principal.AccountID, targetSessionID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		return false, err
	}
	if !ok {
		event.Outcome = audit.Unchanged
		return false, nil
	}
	event.Outcome = audit.Succeeded
	return true, nil
}

func (s *Accounts) LogoutAll(ctx context.Context, principal access.Principal, keepCurrent bool) error {
	event := audit.Event{
		Action:  audit.Define("accounts.logout_all"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("account", principal.AccountID),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	except := ""
	if keepCurrent {
		except = principal.SessionID
	}
	if err := s.Store.RevokeAllSessions(ctx, principal.AccountID, except, clock.Now(s.Clock).UnixMilli()); err != nil {
		event.Outcome = audit.WriteFailure(err)
		return err
	}
	event.Outcome = audit.Succeeded
	return nil
}

var (
	ErrCannotRestrictSelf       = errors.New("cannot restrict own account")
	ErrCannotRestrictSuperAdmin = errors.New("cannot restrict super_admin account")
	ErrAccountFrozenForRestrict = errors.New("cannot restrict deleted or memorialized account")
)

func (s *Accounts) SetRestriction(ctx context.Context, actor access.Principal, uid int64, state string, until *int64, reason string) (api.RestrictedAccount, error) {
	event := audit.Event{
		Action:  audit.Define("accounts.admin.restrict"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	if actor.UID > 0 && actor.UID == uid {
		return api.RestrictedAccount{}, ErrCannotRestrictSelf
	}
	if lookupStore, ok := s.Store.(api.UIDAccountLookup); ok {
		target, lErr := lookupStore.ByUID(ctx, uid)
		if lErr != nil {
			if !api.IsMissing(lErr) {
				event.Outcome = audit.Failed
			}
			return api.RestrictedAccount{}, lErr
		}
		event.Object = audit.Ref("account", target.UUID)
		if actor.AccountID != "" && target.UUID == actor.AccountID {
			return api.RestrictedAccount{}, ErrCannotRestrictSelf
		}
		if hasSuperAdminRole(target.Roles) {
			return api.RestrictedAccount{}, ErrCannotRestrictSuperAdmin
		}
		if target.IsSoftDeleted() || target.IsAnonymized() || target.IsMemorialized() {
			return api.RestrictedAccount{}, ErrAccountFrozenForRestrict
		}
	}
	event.Outcome = audit.Unconfirmed
	res, err := s.Store.SetRestriction(ctx, uid, state, until, reason, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return api.RestrictedAccount{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

func (s *Accounts) ClearRestriction(ctx context.Context, actor access.Principal, uid int64) (api.RestrictedAccount, error) {
	event := audit.Event{
		Action:  audit.Define("accounts.admin.unrestrict"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	res, err := s.Store.ClearRestriction(ctx, uid, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return api.RestrictedAccount{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

// SetSessionTrusted marks or clears the trusted-device flag on an owned active session.
func (s *Accounts) SetSessionTrusted(ctx context.Context, principal access.Principal, targetSessionID string, trusted bool) (bool, error) {
	action := audit.Define("accounts.session.trust")
	if !trusted {
		action = audit.Define("accounts.session.untrust")
	}
	event := audit.Event{
		Action:  action,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("session", targetSessionID),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	secStore, ok := s.Store.(api.SessionSecurityStore)
	if !ok {
		event.Outcome = audit.Failed
		return false, nil
	}
	matched, err := secStore.SetSessionTrusted(ctx, principal.AccountID, targetSessionID, trusted, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		return false, err
	}
	if !matched {
		event.Outcome = audit.Unchanged
		return false, nil
	}
	event.Outcome = audit.Succeeded
	return true, nil
}

// AdminListSessions lists active sessions for a target employee account by numeric UID.
func (s *Accounts) AdminListSessions(ctx context.Context, uid int64) (string, []api.SessionInfo, error) {
	lookupStore, ok := s.Store.(api.UIDAccountLookup)
	if !ok {
		return "", nil, errors.New("uid lookup unavailable")
	}
	account, err := lookupStore.ByUID(ctx, uid)
	if err != nil {
		return "", nil, err
	}
	sessions, err := s.Store.ListActiveSessions(ctx, account.UUID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		return "", nil, err
	}
	return account.UUID, sessions, nil
}

// AdminLogoutAll forcefully revokes all active sessions for a target employee account by UID.
func (s *Accounts) AdminLogoutAll(ctx context.Context, actor access.Principal, uid int64) (string, int, error) {
	event := audit.Event{
		Action:  audit.Define("accounts.admin.logout_all"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	lookupStore, ok := s.Store.(api.UIDAccountLookup)
	if !ok {
		event.Outcome = audit.Failed
		return "", 0, errors.New("uid lookup unavailable")
	}
	account, err := lookupStore.ByUID(ctx, uid)
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.Failed
		}
		return "", 0, err
	}
	now := clock.Now(s.Clock).UnixMilli()
	active, _ := s.Store.ListActiveSessions(ctx, account.UUID, now)
	if err := s.Store.RevokeAllSessions(ctx, account.UUID, "", now); err != nil {
		event.Outcome = audit.WriteFailure(err)
		return account.UUID, 0, err
	}
	event.Outcome = audit.Succeeded
	return account.UUID, len(active), nil
}
