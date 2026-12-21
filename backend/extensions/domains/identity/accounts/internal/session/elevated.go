package session

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

// ElevatedBearerTTL is the short absolute lifetime for a step-up administrative
// Bearer session minted for RequireBearerOnly compliance/ops endpoints.
const ElevatedBearerTTL = 15 * time.Minute

type ElevatedBearerStatus uint8

const (
	ElevatedBearerFailed ElevatedBearerStatus = iota
	ElevatedBearerIssued
	ElevatedBearerInvalidInput
	ElevatedBearerPasswordTooLong
	ElevatedBearerPasswordInvalid
	ElevatedBearerRateLimited
	ElevatedBearer2FARequired
	ElevatedBearer2FAInvalid
	ElevatedBearerSessionExpired
)

type ElevatedBearerOutcome struct {
	Status            ElevatedBearerStatus
	SessionID         string
	Token             string
	ExpiresAt         int64
	RetryAfterSeconds int
	Cause             error
}

// IssueElevatedBearer re-verifies the authenticated interactive user's current password
// (Sudo Mode) and mints a short-lived opaque session token for explicit
// Authorization: Bearer use on RequireBearerOnly routes without setting a cookie.
func (s *Accounts) IssueElevatedBearer(ctx context.Context, principal access.Principal, password string, meta api.SessionMeta) ElevatedBearerOutcome {
	return s.IssueElevatedBearerWithCode(ctx, principal, password, "", meta)
}

// IssueElevatedBearerWithCode performs elevated bearer issuance with optional 2FA verification.
func (s *Accounts) IssueElevatedBearerWithCode(ctx context.Context, principal access.Principal, password, code string, meta api.SessionMeta) ElevatedBearerOutcome {
	event := audit.Event{
		Action:  audit.Define("accounts.elevated_bearer.issue"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("account", principal.AccountID),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	// Scoped token principals (PAT / OAuth service accounts) can never escalate to interactive Bearer session credentials.
	if principal.AccountID == "" || principal.IsScopedToken() {
		return ElevatedBearerOutcome{Status: ElevatedBearerInvalidInput}
	}
	if principal.SessionID == "" {
		return ElevatedBearerOutcome{Status: ElevatedBearerSessionExpired}
	}
	if password == "" {
		return ElevatedBearerOutcome{Status: ElevatedBearerInvalidInput}
	}
	if len(password) > credentials.MaxPasswordBytes {
		return ElevatedBearerOutcome{Status: ElevatedBearerPasswordTooLong}
	}

	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Login, admission.VerifiedUUID(principal.AccountID))
	if !allowed {
		return ElevatedBearerOutcome{Status: ElevatedBearerRateLimited, RetryAfterSeconds: retryAfter}
	}
	defer release()

	record, err := s.Store.ByAccountID(ctx, principal.AccountID)
	if err != nil {
		if api.IsMissing(err) {
			return ElevatedBearerOutcome{Status: ElevatedBearerPasswordInvalid}
		}
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}
	if record.FactorResetPending || record.UID == nil || record.IsBanned(clock.Now(s.Clock).UnixMilli()) || record.IsMemorialized() || record.IsDeactivating() || record.IsAnonymized() || record.IsSoftDeleted() {
		return ElevatedBearerOutcome{Status: ElevatedBearerInvalidInput}
	}
	if err := s.Passwords.Compare(ctx, record.Password, password); err != nil {
		if fault.Is(err, credentials.ErrPasswordMismatch) {
			return ElevatedBearerOutcome{Status: ElevatedBearerPasswordInvalid}
		}
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}

	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if loginPolicy.Require2FAOnElevatedToken && record.Factor != "" && record.Factor != "none" {
		trimmed := strings.TrimSpace(code)
		if trimmed == "" {
			return ElevatedBearerOutcome{Status: ElevatedBearer2FARequired}
		}
		sp, ok := s.Proofs.(StepUpProofs)
		if !ok {
			return ElevatedBearerOutcome{Status: ElevatedBearerFailed}
		}
		if err := sp.VerifyAccount(ctx, record.UUID, record.Token, trimmed, "step-up"); err != nil {
			return ElevatedBearerOutcome{Status: ElevatedBearer2FAInvalid, Cause: err}
		}
	}

	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}
	now := clock.Now(s.Clock).UnixMilli()
	expiresAt := now + loginPolicy.ElevatedTTL().Milliseconds()
	ua := strings.TrimSpace(meta.UserAgent)
	if ua == "" {
		ua = "Kanri Elevated Ops Bearer"
	} else if !strings.Contains(ua, "Elevated") {
		ua = ua + " (Elevated Ops Bearer)"
	}
	meta.UserAgent = ua

	issuer, ok := s.Store.(api.ElevatedSessionStore)
	if !ok {
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed}
	}
	sessionID, err := issuer.CreateElevatedSession(ctx, record, principal.SessionID, rawToken, meta, now, expiresAt)
	if api.IsMissing(err) {
		return ElevatedBearerOutcome{Status: ElevatedBearerSessionExpired}
	}
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}

	event.Object = audit.Ref("session", sessionID)
	event.Outcome = audit.Succeeded
	return ElevatedBearerOutcome{
		Status:    ElevatedBearerIssued,
		SessionID: sessionID,
		Token:     rawToken,
		ExpiresAt: expiresAt,
	}
}

// UnlockAccount clears temporary failed-login lockout for an account by UID.
func (s *Accounts) UnlockAccount(ctx context.Context, actor access.Principal, uid int64) (string, error) {
	lockStore, ok := s.Store.(api.AccountLockStore)
	if !ok {
		return "", errors.New("account lock store unavailable")
	}
	now := clock.Now(s.Clock).UnixMilli()
	accountID, err := lockStore.UnlockAccountByUID(ctx, uid, now)
	ev := audit.Event{
		Action:  audit.Define("accounts.lockout.unlock"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	}
	if err != nil {
		ev.Outcome = audit.Failed
		audit.Emit(ctx, s.Audit, ev)
		return "", err
	}
	audit.Emit(ctx, s.Audit, ev)
	return accountID, nil
}

func hasAdminRole(roles []string) bool {
	for _, r := range roles {
		switch strings.ToLower(strings.TrimSpace(r)) {
		case "super_admin", "administrator", "admin":
			return true
		}
	}
	return false
}
