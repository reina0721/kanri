package session

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

// DefaultSessionTTL is the sliding/absolute lifetime for a newly issued session (30 days).
const DefaultSessionTTL = 30 * 24 * time.Hour

func isPositiveDigits(s string) bool {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isValidUsernameCandidate(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (s *Accounts) resolveAccountByIdentifier(ctx context.Context, rawIdentifier string) (record api.Credentials, found bool, invalid bool, err error) {
	raw := strings.TrimSpace(rawIdentifier)
	if raw == "" {
		return api.Credentials{}, false, true, nil
	}
	if strings.Contains(raw, "@") {
		if !identifier.Email.MatchString(raw) {
			return api.Credentials{}, false, true, nil
		}
		rec, lookupErr := s.Store.ByEmail(ctx, raw)
		if api.IsMissing(lookupErr) {
			return api.Credentials{}, false, false, nil
		}
		if lookupErr != nil {
			return api.Credentials{}, false, false, lookupErr
		}
		return rec, true, false, nil
	}
	if isPositiveDigits(raw) {
		uid, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || uid <= 0 {
			return api.Credentials{}, false, true, nil
		}
		idLookup, ok := s.Store.(api.IdentifierLookup)
		if !ok {
			return api.Credentials{}, false, false, nil
		}
		rec, lookupErr := idLookup.ByUID(ctx, uid)
		if api.IsMissing(lookupErr) {
			return api.Credentials{}, false, false, nil
		}
		if lookupErr != nil {
			return api.Credentials{}, false, false, lookupErr
		}
		return rec, true, false, nil
	}
	if !isValidUsernameCandidate(raw) {
		return api.Credentials{}, false, true, nil
	}
	if s.UsernameLookup == nil {
		return api.Credentials{}, false, false, nil
	}
	match, exists, lookupErr := s.UsernameLookup.ResolveByUsername(ctx, raw)
	if lookupErr != nil {
		return api.Credentials{}, false, false, lookupErr
	}
	if !exists || strings.TrimSpace(match.AccountID) == "" {
		return api.Credentials{}, false, false, nil
	}
	rec, acctErr := s.Store.ByAccountID(ctx, match.AccountID)
	if api.IsMissing(acctErr) {
		return api.Credentials{}, false, false, nil
	}
	if acctErr != nil {
		return api.Credentials{}, false, false, acctErr
	}
	return rec, true, false, nil
}

func normalizeSessionMeta(meta api.SessionMeta, userAgent, deviceFingerprint string) api.SessionMeta {
	if meta.UserAgent == "" {
		meta.UserAgent = userAgent
	}
	if meta.DeviceFingerprint == "" {
		meta.DeviceFingerprint = strings.TrimSpace(deviceFingerprint)
	}
	return meta
}

func displayRegion(meta api.SessionMeta) string {
	if meta.GeoRegion != "" {
		return meta.GeoRegion
	}
	if meta.GeoCity != "" {
		return meta.GeoCity
	}
	return meta.GeoCountry
}

func isAnomalousLogin(prior []api.SessionSignal, current api.SessionMeta) bool {
	if len(prior) == 0 {
		return false
	}
	if current.DeviceFingerprint != "" {
		seenDevice := false
		for _, p := range prior {
			if p.DeviceFingerprint != "" && p.DeviceFingerprint == current.DeviceFingerprint {
				seenDevice = true
				break
			}
		}
		if !seenDevice {
			return true
		}
	}
	if current.GeoCountry != "" || current.GeoRegion != "" {
		seenLocation := false
		for _, p := range prior {
			if p.GeoCountry == current.GeoCountry && p.GeoRegion == current.GeoRegion {
				seenLocation = true
				break
			}
		}
		if !seenLocation {
			return true
		}
	}
	return false
}

func (s *Accounts) issueSessionAndAlerts(ctx context.Context, record api.Credentials, meta api.SessionMeta, locale string, now int64, sessionTTL time.Duration) (string, string, int64, error) {
	var prior []api.SessionSignal
	secStore, hasSec := s.Store.(api.SessionSecurityStore)
	if hasSec && (meta.DeviceFingerprint != "" || meta.GeoCountry != "" || meta.GeoRegion != "") {
		// Best-effort read of prior session signals; never block login if anomaly history lookup fails.
		if rows, err := secStore.ListRecentSessionSignals(ctx, record.UUID, 50); err == nil {
			prior = rows
		}
	}
	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		return "", "", 0, err
	}
	expiresAt := now + sessionTTL.Milliseconds()
	sessionID, err := s.createVerifiedSession(ctx, record, rawToken, meta, now, expiresAt)
	if err != nil {
		return "", "", 0, err
	}
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:       audit.Define("accounts.login.succeeded"),
		Actor:        audit.UUID(record.UUID),
		Object:       audit.Ref("session", sessionID),
		Outcome:      audit.Succeeded,
		Category:     "auth",
		ActorDisplay: record.Email,
		ClientIP:     meta.MaskedIP,
		UserAgent:    meta.UserAgent,
		SessionID:    sessionID,
		Summary:      "User signed in",
	})
	if isAnomalousLogin(prior, meta) {
		audit.Emit(ctx, s.Audit, audit.Event{
			Action:  audit.Define("accounts.login.alert"),
			Actor:   audit.UUID(record.UUID),
			Object:  audit.Ref("session", sessionID),
			Outcome: audit.Succeeded,
		})
		if s.SecurityAlert != nil && record.Email != "" {
			_ = s.SecurityAlert.SendLoginAlert(ctx, LoginAlertInput{ // best-effort anomalous login alert must not fail authenticated session
				RecipientEmail: record.Email,
				Locale:         locale,
				MaskedIP:       meta.MaskedIP,
				Region:         displayRegion(meta),
				UserAgent:      meta.UserAgent,
				OccurredAt:     time.UnixMilli(now).UTC().Format(time.RFC3339),
			})
		}
	}
	if s.ActiveRegion != nil && (meta.GeoCountry != "" || meta.GeoRegion != "") {
		_ = s.ActiveRegion.TouchActiveRegion(ctx, record.UUID, meta.GeoCountry, displayRegion(meta), now) // best-effort profile active IP region refresh does not affect authentication
	}
	return sessionID, rawToken, expiresAt, nil
}

func (s *Accounts) createVerifiedSession(ctx context.Context, account api.Credentials, token string, meta api.SessionMeta, now, expiresAt int64) (string, error) {
	if fenced, ok := s.Store.(interface {
		CreateVerifiedSession(context.Context, api.Credentials, string, api.SessionMeta, int64, int64) (string, error)
	}); ok {
		return fenced.CreateVerifiedSession(ctx, account, token, meta, now, expiresAt)
	}
	if secStore, ok := s.Store.(api.SessionSecurityStore); ok {
		return secStore.CreateSessionWithMeta(ctx, account.UUID, *account.UID, token, meta, now, expiresAt)
	}
	return s.Store.CreateSession(ctx, account.UUID, *account.UID, token, meta.UserAgent, now, expiresAt)
}

func (s *Accounts) cancelDeactivationOnLogin(ctx context.Context, accountID string, now int64) (bool, error) {
	lmStore, ok := s.Store.(api.LifecycleManagerStore)
	if !ok {
		return false, nil
	}
	canceled, err := lmStore.CancelDeactivation(ctx, accountID, now)
	if err != nil || !canceled {
		return canceled, err
	}
	if s.Enqueuer != nil {
		_ = s.Enqueuer.CancelByDedupe(ctx, DeactivationDedupeKey(accountID)) // best-effort pending job cancellation; finalize handler re-checks DB state atomically
	}
	audit.Emit(ctx, s.Audit, audit.Event{
		Action:  audit.Define("accounts.deactivation.cancel"),
		Actor:   audit.UUID(accountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	return true, nil
}

func (s *Accounts) Login(ctx context.Context, in signin.Input) signin.Result {
	target := strings.TrimSpace(in.Identifier)
	if target == "" {
		target = strings.TrimSpace(in.Email)
	}
	if target == "" || in.Password == "" {
		return signin.Result{Decision: signin.InvalidInput}
	}
	if len(in.Password) > credentials.MaxPasswordBytes {
		return signin.Result{Decision: signin.PasswordTooLong}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Login) {
		return signin.Result{Decision: signin.OriginDenied}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Login, admission.Subject{})
	if !allowed {
		return signin.Result{Decision: signin.CapacityDenied, RetryAfterSeconds: retryAfter}
	}
	defer release()

	record, found, invalid, err := s.resolveAccountByIdentifier(ctx, target)
	if invalid {
		return signin.Result{Decision: signin.InvalidInput}
	}
	if err != nil {
		return signin.Result{Decision: signin.AccountReadFailed, Cause: err}
	}
	if !found || record.IsAnonymized() || record.Password == "" {
		s.Passwords.DummyCompare(ctx, in.Password)
		return signin.Result{Decision: signin.AccountMissing, Email: target}
	}
	if record.UUID == "" || record.UID == nil {
		return signin.Result{Decision: signin.CredentialsIncomplete}
	}
	now := clock.Now(s.Clock).UnixMilli()
	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if record.IsLocked(now) {
		return signin.Result{Decision: signin.AccountLocked, LockedUntil: record.LockedUntil, Email: record.Email}
	}
	if err := s.Passwords.Compare(ctx, record.Password, in.Password); err != nil {
		reply := signin.Result{Decision: signin.PasswordMismatch, Email: record.Email, PasswordHint: record.PasswordHint}
		if fault.Is(err, credentials.ErrPasswordMismatch) {
			if ag, ok := s.Store.(api.AnalyticsGovernanceStore); ok {
				ag.RecordSecurityMetric(ctx, "loginFailures", now)
			}
			// Best-effort durable audit emission on failed sign-in attempt.
			_ = audit.Emit(ctx, s.Audit, audit.Event{
				Action:  auditLoginFailed,
				Actor:   audit.UUID(record.UUID),
				Object:  audit.UUID(record.UUID),
				Outcome: audit.Denied,
			})
			if lockStore, ok := s.Store.(api.AccountLockStore); ok && loginPolicy.MaxFailedLoginAttempts > 0 {
				if _, until, lockErr := lockStore.RecordFailedLogin(ctx, record.UUID, loginPolicy.MaxFailedLoginAttempts, loginPolicy.LockoutDuration().Milliseconds(), now); lockErr == nil && until != nil && *until > now {
					if ag, ok := s.Store.(api.AnalyticsGovernanceStore); ok {
						ag.RecordSecurityMetric(ctx, "lockoutsTriggered", now)
					}
					// Best-effort durable audit emission on brute-force lockout trigger.
					_ = audit.Emit(ctx, s.Audit, audit.Event{
						Action:  auditLockoutTriggered,
						Actor:   audit.UUID(record.UUID),
						Object:  audit.UUID(record.UUID),
						Outcome: audit.Denied,
					})
					return signin.Result{Decision: signin.AccountLocked, LockedUntil: until, Email: record.Email}
				}
			}
			return reply
		}
		reply.Decision, reply.Cause = signin.PasswordCheckFailed, err
		return reply
	}
	if record.FactorResetPending {
		return signin.Result{Decision: signin.AccountReadFailed}
	}
	if record.IsSoftDeleted() {
		return signin.Result{Decision: signin.AccountDeleted, Email: record.Email}
	}
	if record.IsMemorialized() {
		return signin.Result{Decision: signin.AccountMemorialized, Email: record.Email}
	}
	if record.IsBanned(now) {
		return signin.Result{Decision: signin.AccountBanned, BannedUntil: record.BannedUntil, Email: record.Email}
	}
	deactivating := record.IsDeactivating()
	if deactivating {
		if record.ScheduledDeletionAt == nil || *record.ScheduledDeletionAt <= now {
			return signin.Result{Decision: signin.AccountMissing, Email: record.Email}
		}
		if !in.CancelDeactivation {
			return signin.Result{
				Decision:            signin.AccountDeactivating,
				ScheduledDeletionAt: record.ScheduledDeletionAt,
				Email:               record.Email,
			}
		}
	}

	factor := "none"
	switch record.Factor {
	case "totp":
		factor = "totp"
		if in.OTP == "" {
			return signin.Result{Decision: signin.TOTPRequired, Factor: factor}
		}
		if err = s.Proofs.VerifyLoginTOTP(ctx, record.UUID, record.Token, in.OTP); err != nil {
			return signin.Result{Decision: signin.TOTPFailed, Factor: factor, Cause: err}
		}
	case "email":
		factor = "email"
		if in.Code == "" {
			return signin.Result{Decision: signin.EmailCodeRequired, Factor: factor}
		}
		if len(in.Code) != 6 {
			return signin.Result{Decision: signin.EmailCodeMalformed, Factor: factor}
		}
		if err = s.Proofs.VerifyEmail(ctx, record.EmailLower, in.Code, "login"); err != nil {
			return signin.Result{Decision: signin.EmailProofFailed, Factor: factor, Cause: err}
		}
	}

	if record.FailedLoginCount > 0 || record.LockedUntil != nil {
		if lockStore, ok := s.Store.(api.AccountLockStore); ok {
			// Best-effort counter reset after successful authentication.
			_ = lockStore.ResetFailedLogins(ctx, record.UUID, now)
		}
	}

	passwordExpired := loginPolicy.PasswordMaxAgeDays > 0 && record.PasswordUpdated > 0 &&
		(now-record.PasswordUpdated) >= int64(loginPolicy.PasswordMaxAgeDays)*int64(24*time.Hour/time.Millisecond)
	if record.MustChangePassword || passwordExpired {
		if pwdStore, ok := s.Store.(interface {
			IssuePasswordChangeToken(context.Context, string, string, int64) error
		}); ok {
			secret, err := credentials.NewOpaqueToken()
			if err != nil {
				return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
			}
			token := "pwd_" + record.UUID + "." + secret
			expiresAt := now + loginPolicy.ElevatedTTL().Milliseconds()
			if err := pwdStore.IssuePasswordChangeToken(ctx, record.UUID, token, expiresAt); err != nil {
				return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
			}
			return signin.Result{Decision: signin.PasswordChangeRequired, Token: token, ExpiresAt: expiresAt}
		}
	}

	if factor == "none" {
		if loginPolicy.RequireMFAForAllUsers || (loginPolicy.RequireMFAForAdmins && hasAdminRole(record.Roles)) {
			store, ok := s.Store.(interface {
				IssueEnrollment(context.Context, api.Credentials, string, int64) error
			})
			if !ok {
				return signin.Result{Decision: signin.SessionCreateFailed}
			}
			secret, err := credentials.NewOpaqueToken()
			if err != nil {
				return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
			}
			token := "enr_" + record.UUID + "." + secret
			expiresAt := now + loginPolicy.ElevatedTTL().Milliseconds()
			if err := store.IssueEnrollment(ctx, record, token, expiresAt); err != nil {
				return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
			}
			return signin.Result{Decision: signin.MFAEnrollmentRequired, Token: token, ExpiresAt: expiresAt}
		}
	}

	if deactivating && in.CancelDeactivation {
		canceled, cancelErr := s.cancelDeactivationOnLogin(ctx, record.UUID, now)
		if cancelErr != nil {
			return signin.Result{Decision: signin.SessionCreateFailed, Cause: cancelErr}
		}
		if !canceled {
			return signin.Result{Decision: signin.AccountMissing, Email: record.Email}
		}
	}

	meta := normalizeSessionMeta(in.SessionMeta, in.UserAgent, in.DeviceFingerprint)
	sessionID, rawToken, expiresAt, err := s.issueSessionAndAlerts(ctx, record, meta, in.Locale, now, loginPolicy.SessionTTL())
	if err != nil {
		return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
	}
	if ag, ok := s.Store.(api.AnalyticsGovernanceStore); ok {
		ag.RecordSecurityMetric(ctx, "loginSuccesses", now)
	}
	return signin.Result{
		Decision:  signin.Authenticated,
		Email:     record.Email,
		UID:       record.UID,
		AccountID: record.UUID,
		SessionID: sessionID,
		Token:     rawToken,
		ExpiresAt: expiresAt,
		Factor:    factor,
	}
}

// LoginWithMagicLink verifies a single-use email magic link token and issues a session.
func (s *Accounts) LoginWithMagicLink(ctx context.Context, in signin.MagicLinkInput) signin.Result {
	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !loginPolicy.AllowMagicLinkLogin {
		return signin.Result{Decision: signin.MagicLinkDisabled}
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return signin.Result{Decision: signin.InvalidInput}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Login) {
		return signin.Result{Decision: signin.OriginDenied}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Login, admission.Subject{})
	if !allowed {
		return signin.Result{Decision: signin.CapacityDenied, RetryAfterSeconds: retryAfter}
	}
	defer release()
	if s.MagicLink == nil {
		return signin.Result{Decision: signin.MagicLinkUnavailable}
	}
	verified, ok, err := s.MagicLink.ConsumeMagicLink(ctx, token)
	if err != nil {
		return signin.Result{Decision: signin.AccountReadFailed, Cause: err}
	}
	if !ok {
		return signin.Result{Decision: signin.MagicLinkInvalid}
	}
	var record api.Credentials
	if strings.TrimSpace(verified.AccountID) != "" {
		record, err = s.Store.ByAccountID(ctx, verified.AccountID)
	} else {
		record, err = s.Store.ByEmail(ctx, verified.EmailLowerCase)
	}
	if api.IsMissing(err) {
		return signin.Result{Decision: signin.MagicLinkInvalid}
	}
	if err != nil {
		return signin.Result{Decision: signin.AccountReadFailed, Cause: err}
	}
	if record.UUID == "" || record.UID == nil || record.IsAnonymized() {
		return signin.Result{Decision: signin.MagicLinkInvalid}
	}
	now := clock.Now(s.Clock).UnixMilli()
	if record.FactorResetPending {
		return signin.Result{Decision: signin.AccountReadFailed}
	}
	if record.IsSoftDeleted() {
		return signin.Result{Decision: signin.AccountDeleted, Email: record.Email}
	}
	if record.IsMemorialized() {
		return signin.Result{Decision: signin.AccountMemorialized, Email: record.Email}
	}
	if record.IsBanned(now) {
		return signin.Result{Decision: signin.AccountBanned, BannedUntil: record.BannedUntil, Email: record.Email}
	}
	if (record.Factor == "" || record.Factor == "none") && (loginPolicy.RequireMFAForAllUsers || (loginPolicy.RequireMFAForAdmins && hasAdminRole(record.Roles))) {
		return signin.Result{Decision: signin.MFAEnrollmentRequired}
	}
	if record.IsDeactivating() {
		if record.ScheduledDeletionAt == nil || *record.ScheduledDeletionAt <= now {
			return signin.Result{Decision: signin.MagicLinkInvalid}
		}
		if !in.CancelDeactivation {
			return signin.Result{
				Decision:            signin.AccountDeactivating,
				ScheduledDeletionAt: record.ScheduledDeletionAt,
				Email:               record.Email,
			}
		}
		canceled, cancelErr := s.cancelDeactivationOnLogin(ctx, record.UUID, now)
		if cancelErr != nil {
			return signin.Result{Decision: signin.SessionCreateFailed, Cause: cancelErr}
		}
		if !canceled {
			return signin.Result{Decision: signin.MagicLinkInvalid}
		}
	}
	meta := normalizeSessionMeta(in.SessionMeta, in.UserAgent, in.DeviceFingerprint)
	sessionID, rawToken, expiresAt, err := s.issueSessionAndAlerts(ctx, record, meta, in.Locale, now, loginPolicy.SessionTTL())
	if err != nil {
		return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
	}
	if ag, ok := s.Store.(api.AnalyticsGovernanceStore); ok {
		ag.RecordSecurityMetric(ctx, "loginSuccesses", now)
	}
	audit.Emit(ctx, s.Audit, audit.Event{
		Action:  audit.Define("accounts.login.magic_link"),
		Actor:   audit.UUID(record.UUID),
		Object:  audit.Ref("session", sessionID),
		Outcome: audit.Succeeded,
	})
	return signin.Result{
		Decision:  signin.Authenticated,
		Email:     record.Email,
		UID:       record.UID,
		AccountID: record.UUID,
		SessionID: sessionID,
		Token:     rawToken,
		ExpiresAt: expiresAt,
		Factor:    "magic_link",
	}
}

// CancelDeactivation restores a deactivating account within its cooling-off period using credentials
// and issues a fresh session.
func (s *Accounts) CancelDeactivation(ctx context.Context, in signin.CancelDeactivationInput) signin.Result {
	target := strings.TrimSpace(in.Identifier)
	if target == "" {
		target = strings.TrimSpace(in.Email)
	}
	if target == "" || in.Password == "" {
		return signin.Result{Decision: signin.InvalidInput}
	}
	if len(in.Password) > credentials.MaxPasswordBytes {
		return signin.Result{Decision: signin.PasswordTooLong}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Login) {
		return signin.Result{Decision: signin.OriginDenied}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Login, admission.Subject{})
	if !allowed {
		return signin.Result{Decision: signin.CapacityDenied, RetryAfterSeconds: retryAfter}
	}
	defer release()

	record, found, invalid, err := s.resolveAccountByIdentifier(ctx, target)
	if invalid {
		return signin.Result{Decision: signin.InvalidInput}
	}
	if err != nil {
		return signin.Result{Decision: signin.AccountReadFailed, Cause: err}
	}
	if !found || record.IsAnonymized() || record.Password == "" {
		s.Passwords.DummyCompare(ctx, in.Password)
		return signin.Result{Decision: signin.AccountMissing, Email: target}
	}
	if record.UUID == "" || record.UID == nil {
		return signin.Result{Decision: signin.CredentialsIncomplete}
	}
	now := clock.Now(s.Clock).UnixMilli()
	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if record.IsLocked(now) {
		return signin.Result{Decision: signin.AccountLocked, LockedUntil: record.LockedUntil, Email: record.Email}
	}
	if err := s.Passwords.Compare(ctx, record.Password, in.Password); err != nil {
		if fault.Is(err, credentials.ErrPasswordMismatch) {
			if lockStore, ok := s.Store.(api.AccountLockStore); ok && loginPolicy.MaxFailedLoginAttempts > 0 {
				if _, until, lockErr := lockStore.RecordFailedLogin(ctx, record.UUID, loginPolicy.MaxFailedLoginAttempts, loginPolicy.LockoutDuration().Milliseconds(), now); lockErr == nil && until != nil && *until > now {
					return signin.Result{Decision: signin.AccountLocked, LockedUntil: until, Email: record.Email}
				}
			}
			return signin.Result{Decision: signin.PasswordMismatch, Email: record.Email}
		}
		return signin.Result{Decision: signin.PasswordCheckFailed, Cause: err}
	}
	if record.Factor == "totp" {
		return signin.Result{Decision: signin.TOTPRequired, Factor: "totp"}
	}
	if record.Factor == "email" {
		return signin.Result{Decision: signin.EmailCodeRequired, Factor: "email"}
	}
	if record.IsSoftDeleted() {
		return signin.Result{Decision: signin.AccountDeleted, Email: record.Email}
	}
	if record.IsMemorialized() {
		return signin.Result{Decision: signin.AccountMemorialized, Email: record.Email}
	}
	if record.IsBanned(now) {
		return signin.Result{Decision: signin.AccountBanned, BannedUntil: record.BannedUntil, Email: record.Email}
	}
	if !record.IsDeactivating() || record.ScheduledDeletionAt == nil || *record.ScheduledDeletionAt <= now {
		return signin.Result{Decision: signin.NotDeactivating, Email: record.Email}
	}
	if loginPolicy.RequireMFAForAllUsers || (loginPolicy.RequireMFAForAdmins && hasAdminRole(record.Roles)) {
		return signin.Result{Decision: signin.MFAEnrollmentRequired}
	}
	canceled, cancelErr := s.cancelDeactivationOnLogin(ctx, record.UUID, now)
	if cancelErr != nil {
		return signin.Result{Decision: signin.SessionCreateFailed, Cause: cancelErr}
	}
	if !canceled {
		return signin.Result{Decision: signin.NotDeactivating, Email: record.Email}
	}
	meta := normalizeSessionMeta(in.SessionMeta, in.UserAgent, in.DeviceFingerprint)
	sessionTTL := loginPolicy.SessionTTL()
	sessionID, rawToken, expiresAt, err := s.issueSessionAndAlerts(ctx, record, meta, in.Locale, now, sessionTTL)
	if err != nil {
		return signin.Result{Decision: signin.SessionCreateFailed, Cause: err}
	}
	return signin.Result{
		Decision:  signin.Authenticated,
		Email:     record.Email,
		UID:       record.UID,
		AccountID: record.UUID,
		SessionID: sessionID,
		Token:     rawToken,
		ExpiresAt: expiresAt,
		Factor:    "none",
	}
}
