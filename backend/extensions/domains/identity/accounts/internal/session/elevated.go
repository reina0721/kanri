package session

import (
	"context"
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
// (Sudo Mode) and mints a short-lived (15m) opaque session token for explicit
// Authorization: Bearer use on RequireBearerOnly routes without setting a cookie.
func (s *Accounts) IssueElevatedBearer(ctx context.Context, principal access.Principal, password string, meta api.SessionMeta) ElevatedBearerOutcome {
	event := audit.Event{
		Action:  audit.Define("accounts.elevated_bearer.issue"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("account", principal.AccountID),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	// PAT principals can never escalate to interactive Bearer session credentials.
	if principal.AccountID == "" || principal.AuthMethod == access.AuthPAT {
		return ElevatedBearerOutcome{Status: ElevatedBearerInvalidInput}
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
	if record.UID == nil || record.IsBanned(clock.Now(s.Clock).UnixMilli()) || record.IsMemorialized() || record.IsDeactivating() || record.IsAnonymized() {
		return ElevatedBearerOutcome{Status: ElevatedBearerInvalidInput}
	}
	if err := s.Passwords.Compare(ctx, record.Password, password); err != nil {
		if fault.Is(err, credentials.ErrPasswordMismatch) {
			return ElevatedBearerOutcome{Status: ElevatedBearerPasswordInvalid}
		}
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}

	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		event.Outcome = audit.Failed
		return ElevatedBearerOutcome{Status: ElevatedBearerFailed, Cause: err}
	}
	now := clock.Now(s.Clock).UnixMilli()
	expiresAt := now + ElevatedBearerTTL.Milliseconds()
	ua := strings.TrimSpace(meta.UserAgent)
	if ua == "" {
		ua = "Kanri Elevated Ops Bearer"
	} else if !strings.Contains(ua, "Elevated") {
		ua = ua + " (Elevated Ops Bearer)"
	}
	meta.UserAgent = ua

	var sessionID string
	if secStore, ok := s.Store.(api.SessionSecurityStore); ok {
		sessionID, err = secStore.CreateSessionWithMeta(ctx, record.UUID, *record.UID, rawToken, meta, now, expiresAt)
	} else {
		sessionID, err = s.Store.CreateSession(ctx, record.UUID, *record.UID, rawToken, meta.UserAgent, now, expiresAt)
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
