package credentials

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

func writeFailureOutcome(err error) audit.Outcome {
	if errors.Is(err, datastore.ErrCommitUnconfirmed) {
		return audit.Unconfirmed
	}
	return audit.WriteFailure(err)
}

type Proofs interface {
	VerifyAccount(context.Context, string, string, string, string) error
	VerifyEmail(context.Context, string, string, string) error
}

type Accounts struct {
	Clock      clock.Source
	Random     entropy.Generator
	Admission  admission.Policy
	Passwords  *Passwords
	Audit      audit.Recorder
	Store      api.CredentialStore
	Proofs     Proofs
	RuntimeCfg runtimecfg.Reader
}

func (s *Accounts) ChangeEmail(ctx context.Context, accountID string, in security.EmailChange) (reply security.Change) {
	event := audit.Event{Action: audit.Define("accounts.email.change")}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	if !identifier.Email.MatchString(in.Old) || !identifier.Email.MatchString(in.New) || in.Password == "" || in.OldCode == "" || in.NewCode == "" {
		return security.Change{Code: security.InvalidEmailChange, Disposition: fault.Rejected}
	}
	if len(in.Password) > MaxPasswordBytes {
		return security.Change{Code: security.PasswordTooLong, Disposition: fault.Rejected}
	}
	record, err := s.Store.ByAccountID(ctx, accountID)
	if err != nil {
		return storeFailure(security.EmailSessionUnavailable, err)
	}
	event.Actor = audit.UUID(record.UUID)
	event.Object = audit.Ref("account", record.UUID)
	if record.IsMemorialized() {
		return security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
	}
	if record.IsDeactivating() || record.IsAnonymized() || record.IsSoftDeleted() {
		return security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return security.Change{Code: security.EmailOriginDenied, Disposition: fault.Rejected}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(accountID))
	if !allowed {
		return security.Change{Code: security.EmailRateLimited, Disposition: fault.Rejected, RetryAfterSeconds: retryAfter}
	}
	defer release()
	if strings.EqualFold(in.Old, in.New) {
		return security.Change{Code: security.EmailUnchanged, Disposition: fault.Rejected}
	}
	if record.EmailLower != strings.ToLower(in.Old) {
		return security.Change{Code: security.OldEmailMismatch, Disposition: fault.Rejected}
	}
	if err := s.Passwords.Compare(ctx, record.Password, in.Password); err != nil {
		if fault.Is(err, ErrPasswordMismatch) {
			return security.Change{Code: security.EmailPasswordMismatch, Disposition: fault.Rejected}
		}
		return security.Change{Code: security.EmailPasswordCheckFailed, Cause: err}
	}
	if err = s.Proofs.VerifyAccount(ctx, record.UUID, record.Token, in.OldCode, "update-email"); err != nil {
		return security.Change{Code: security.OldEmailProofFailed, Cause: err}
	}
	if err = s.Proofs.VerifyEmail(ctx, strings.ToLower(in.New), in.NewCode, "update-email"); err != nil {
		return security.Change{Code: security.NewEmailProofFailed, Cause: err}
	}
	event.Outcome = audit.Unconfirmed
	if err = s.Store.SetEmail(ctx, record, in.New, clock.Now(s.Clock).UnixMilli()); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return storeFailure(security.EmailWriteFailed, err)
	}
	return security.Change{Code: security.EmailChanged}
}

func (s *Accounts) ChangePassword(ctx context.Context, accountID, currentSessionID string, in security.PasswordChange) (reply security.Change) {
	event := audit.Event{Action: audit.Define("accounts.password.change")}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	if in.Old == "" || in.New == "" {
		return security.Change{Code: security.InvalidPasswordChange, Disposition: fault.Rejected}
	}
	if in.New == in.Old {
		return security.Change{Code: security.PasswordUnchanged, Disposition: fault.Rejected}
	}
	if len(in.Old) > MaxPasswordBytes || len(in.New) > MaxPasswordBytes {
		return security.Change{Code: security.PasswordTooLong, Disposition: fault.Rejected}
	}
	policy := LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !ValidatePasswordPolicy(in.New, policy) {
		return security.Change{Code: security.PasswordPolicyFailed, Disposition: fault.Rejected, PolicyMinLength: policy.PasswordMinLength}
	}
	account, err := s.Store.ByAccountID(ctx, accountID)
	if err != nil {
		return storeFailure(security.PasswordSessionUnavailable, err)
	}
	event.Actor = audit.UUID(account.UUID)
	event.Object = audit.Ref("account", account.UUID)
	if account.IsMemorialized() {
		return security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
	}
	if account.IsDeactivating() || account.IsAnonymized() || account.IsSoftDeleted() {
		return security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return security.Change{Code: security.PasswordOriginDenied, Disposition: fault.Rejected}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(accountID))
	if !allowed {
		return security.Change{Code: security.PasswordRateLimited, Disposition: fault.Rejected, RetryAfterSeconds: retryAfter}
	}
	defer release()
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return security.Change{Code: security.PasswordHashBusy, Cause: err}
	}
	defer releaseHash()
	if err := passwords.Compare(ctx, account.Password, in.Old); err != nil {
		if fault.Is(err, ErrPasswordMismatch) {
			return security.Change{Code: security.OldPasswordMismatch, Disposition: fault.Rejected}
		}
		return security.Change{Code: security.OldPasswordCheckFailed, Cause: err}
	}
	factor := strings.ToLower(strings.TrimSpace(account.Factor))
	code := strings.TrimSpace(in.Code)
	switch {
	case factor == "totp" && policy.RequireMFAOnPasswordChange:
		if len(code) != 6 {
			return security.Change{Code: security.PasswordTotpCodeRequired, Disposition: fault.Rejected}
		}
		if s.Proofs == nil {
			return security.Change{Code: security.PasswordProofFailed, Cause: errors.New("verification proof service unavailable")}
		}
		if err = s.Proofs.VerifyAccount(ctx, account.UUID, account.Token, code, "update-password"); err != nil {
			return security.Change{Code: security.PasswordProofFailed, Cause: err}
		}
	case (factor == "email" && policy.RequireMFAOnPasswordChange) || policy.RequireEmailVerificationOnPasswordChange:
		if len(code) != 6 {
			return security.Change{Code: security.PasswordVerificationCodeRequired, Disposition: fault.Rejected}
		}
		if s.Proofs == nil {
			return security.Change{Code: security.PasswordProofFailed, Cause: errors.New("verification proof service unavailable")}
		}
		if err = s.Proofs.VerifyAccount(ctx, account.UUID, account.Token, code, "update-password"); err != nil {
			return security.Change{Code: security.PasswordProofFailed, Cause: err}
		}
	case code != "":
		if len(code) != 6 {
			return security.Change{Code: security.PasswordProofFailed, Disposition: fault.Rejected}
		}
		if s.Proofs != nil {
			if err = s.Proofs.VerifyAccount(ctx, account.UUID, account.Token, code, "update-password"); err != nil {
				return security.Change{Code: security.PasswordProofFailed, Cause: err}
			}
		}
	}
	event.Outcome = audit.Unconfirmed
	now := clock.Now(s.Clock).UnixMilli()
	if err = s.rotatePassword(ctx, passwords, account, in.New, now); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return storeFailure(security.PasswordWriteFailed, err)
	}
	if account.MustChangePassword {
		if mcStore, ok := s.Store.(mustChangePasswordStore); ok {
			// Best-effort clear for mock stores; production SetPassword already unsets mustChangePassword atomically.
			_ = mcStore.SetMustChangePassword(ctx, account.UUID, false, now)
		}
	}
	if err = s.Store.RevokeAllSessions(ctx, account.UUID, currentSessionID, now); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return storeFailure(security.PasswordWriteFailed, err)
	}
	return security.Change{Code: security.PasswordChanged}
}

func (s *Accounts) RecoverPassword(ctx context.Context, in security.PasswordRecovery) (reply security.Change) {
	event := audit.Event{Action: audit.Define("accounts.password.recover")}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	policy := LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !policy.AllowSelfPasswordReset {
		return security.Change{Code: security.PasswordResetDisabled, Disposition: fault.Rejected}
	}
	if !identifier.Email.MatchString(in.Email) || in.New == "" || len(in.Code) != 6 {
		return security.Change{Code: security.InvalidRecovery, Disposition: fault.Rejected}
	}
	if len(in.New) > MaxPasswordBytes {
		return security.Change{Code: security.PasswordTooLong, Disposition: fault.Rejected}
	}
	if !ValidatePasswordPolicy(in.New, policy) {
		return security.Change{Code: security.PasswordPolicyFailed, Disposition: fault.Rejected, PolicyMinLength: policy.PasswordMinLength}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return security.Change{Code: security.RecoveryOriginDenied, Disposition: fault.Rejected}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.Subject{})
	if !allowed {
		return security.Change{Code: security.RecoveryRateLimited, Disposition: fault.Rejected, RetryAfterSeconds: retryAfter}
	}
	defer release()
	account, lookup := s.Store.ByEmail(ctx, in.Email)
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return security.Change{Code: security.RecoveryHashBusy, Cause: err}
	}
	defer releaseHash()
	if err := s.Proofs.VerifyEmail(ctx, strings.ToLower(in.Email), in.Code, "forgot-password"); err != nil {
		return security.Change{Code: security.RecoveryProofFailed, Cause: err}
	}
	if lookup == nil {
		event.Actor = audit.UUID(account.UUID)
		event.Object = audit.Ref("account", account.UUID)
		if account.IsMemorialized() {
			return security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
		}
		if account.IsDeactivating() || account.IsAnonymized() || account.IsSoftDeleted() {
			return security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
		}
		event.Outcome = audit.Unconfirmed
		now := clock.Now(s.Clock).UnixMilli()
		lookup = s.rotatePassword(ctx, passwords, account, in.New, now)
		if lookup == nil {
			lookup = s.Store.RevokeAllSessions(ctx, account.UUID, "", now)
		}
		if lookup != nil {
			event.Outcome = writeFailureOutcome(lookup)
		}
	}
	if lookup != nil {
		return storeFailure(security.RecoveryWriteFailed, lookup)
	}
	return security.Change{Code: security.PasswordRecovered}
}

// AdminResetPassword lets an authorized administrator reset an employee password directly,
// validating against security.login policy and optionally revoking all active sessions.
func (s *Accounts) AdminResetPassword(ctx context.Context, actor access.Principal, uid int64, newPassword string, revokeSessions *bool) (accountID string, revoked bool, reply security.Change) {
	accountID, revoked, _, reply = s.AdminResetPasswordWithOptions(ctx, actor, uid, newPassword, revokeSessions, nil)
	return accountID, revoked, reply
}

type mustChangePasswordStore interface {
	SetMustChangePassword(ctx context.Context, accountID string, required bool, now int64) error
}

type forcedPasswordTokenStore interface {
	ByPasswordChangeToken(ctx context.Context, rawToken string, now int64) (api.Credentials, error)
}

// AdminResetPasswordWithOptions resets an employee password with optional session revocation
// and optional forced-password-change-on-next-login flag.
func (s *Accounts) AdminResetPasswordWithOptions(ctx context.Context, actor access.Principal, uid int64, newPassword string, revokeSessions, mustChangePassword *bool) (accountID string, revoked bool, mustChange bool, reply security.Change) {
	event := audit.Event{
		Action: audit.Define("accounts.admin.password_reset"),
		Actor:  audit.UUID(actor.AccountID),
		Object: audit.UID(uid),
	}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	if uid <= 0 || newPassword == "" {
		return "", false, false, security.Change{Code: security.InvalidPasswordChange, Disposition: fault.Rejected}
	}
	if len(newPassword) > MaxPasswordBytes {
		return "", false, false, security.Change{Code: security.PasswordTooLong, Disposition: fault.Rejected}
	}
	policy := LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !ValidatePasswordPolicy(newPassword, policy) {
		return "", false, false, security.Change{Code: security.PasswordPolicyFailed, Disposition: fault.Rejected, PolicyMinLength: policy.PasswordMinLength}
	}
	lookupStore, ok := s.Store.(api.UIDAccountLookup)
	if !ok {
		return "", false, false, security.Change{Code: security.PasswordWriteFailed, Cause: errors.New("uid lookup unavailable")}
	}
	account, err := lookupStore.ByUID(ctx, uid)
	if err != nil {
		return "", false, false, storeFailure(security.PasswordSessionUnavailable, err)
	}
	if account.IsMemorialized() {
		return account.UUID, false, false, security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
	}
	if account.IsDeactivating() || account.IsAnonymized() || account.IsSoftDeleted() {
		return account.UUID, false, false, security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
	}
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return account.UUID, false, false, security.Change{Code: security.PasswordHashBusy, Cause: err}
	}
	defer releaseHash()
	event.Outcome = audit.Unconfirmed
	now := clock.Now(s.Clock).UnixMilli()
	if err = s.rotatePassword(ctx, passwords, account, newPassword, now); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return account.UUID, false, false, storeFailure(security.PasswordWriteFailed, err)
	}
	shouldMustChange := policy.RequirePasswordChangeOnAdminReset
	if mustChangePassword != nil {
		shouldMustChange = *mustChangePassword
	}
	if shouldMustChange {
		if mcStore, ok := s.Store.(mustChangePasswordStore); ok {
			if err := mcStore.SetMustChangePassword(ctx, account.UUID, true, now); err != nil {
				event.Outcome = writeFailureOutcome(err)
				return account.UUID, false, false, storeFailure(security.PasswordWriteFailed, err)
			}
			mustChange = true
		}
	}
	shouldRevoke := policy.AdminPasswordResetRevokeSessions
	if revokeSessions != nil {
		shouldRevoke = *revokeSessions
	}
	if shouldRevoke {
		if err = s.Store.RevokeAllSessions(ctx, account.UUID, "", now); err != nil {
			event.Outcome = writeFailureOutcome(err)
			return account.UUID, false, mustChange, storeFailure(security.PasswordWriteFailed, err)
		}
		revoked = true
	}
	return account.UUID, revoked, mustChange, security.Change{Code: security.PasswordChanged}
}

// AdminChangeEmail updates an employee's corporate email address after validating format,
// uniqueness, and active lifecycle state, optionally revoking all sessions.
func (s *Accounts) AdminChangeEmail(ctx context.Context, actor access.Principal, uid int64, newEmail string, revokeSessions *bool) (accountID, updatedEmail string, revoked bool, reply security.Change) {
	event := audit.Event{
		Action: audit.Define("accounts.admin.email_changed"),
		Actor:  audit.UUID(actor.AccountID),
		Object: audit.UID(uid),
	}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	trimmed := strings.TrimSpace(newEmail)
	if uid <= 0 || !identifier.Email.MatchString(trimmed) {
		return "", "", false, security.Change{Code: security.InvalidEmailChange, Disposition: fault.Rejected}
	}
	lookupStore, ok := s.Store.(api.UIDAccountLookup)
	if !ok {
		return "", "", false, security.Change{Code: security.EmailWriteFailed, Cause: errors.New("uid lookup unavailable")}
	}
	account, err := lookupStore.ByUID(ctx, uid)
	if err != nil {
		return "", "", false, storeFailure(security.EmailSessionUnavailable, err)
	}
	event.Object = audit.Ref("account", account.UUID)
	if account.IsMemorialized() {
		return account.UUID, "", false, security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
	}
	if account.IsDeactivating() || account.IsAnonymized() || account.IsSoftDeleted() {
		return account.UUID, "", false, security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
	}
	if strings.EqualFold(account.Email, trimmed) {
		return account.UUID, "", false, security.Change{Code: security.EmailUnchanged, Disposition: fault.Rejected}
	}
	exists, err := s.Store.EmailExists(ctx, trimmed)
	if err != nil {
		return account.UUID, "", false, storeFailure(security.EmailWriteFailed, err)
	}
	if exists {
		return account.UUID, "", false, security.Change{Code: security.EmailTaken, Disposition: fault.Rejected}
	}
	now := clock.Now(s.Clock).UnixMilli()
	event.Outcome = audit.Unconfirmed
	if err = s.Store.SetEmail(ctx, account, trimmed, now); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			event.Outcome = audit.Denied
			return account.UUID, "", false, security.Change{Code: security.EmailTaken, Disposition: fault.Rejected}
		}
		event.Outcome = writeFailureOutcome(err)
		return account.UUID, "", false, storeFailure(security.EmailWriteFailed, err)
	}
	shouldRevoke := true
	if revokeSessions != nil {
		shouldRevoke = *revokeSessions
	}
	if shouldRevoke {
		if err = s.Store.RevokeAllSessions(ctx, account.UUID, "", now); err != nil {
			event.Outcome = writeFailureOutcome(err)
			return account.UUID, trimmed, false, storeFailure(security.EmailWriteFailed, err)
		}
		revoked = true
	}
	return account.UUID, trimmed, revoked, security.Change{Code: security.EmailChanged}
}

// CompleteForcedPasswordChange consumes a short-lived pwd_ token issued during login,
// enforces password policy and non-reuse of the current password, clears mustChangePassword, and revokes old sessions.
func (s *Accounts) CompleteForcedPasswordChange(ctx context.Context, changeToken, newPassword string) (reply security.Change) {
	event := audit.Event{Action: audit.Define("accounts.password.forced_change")}
	defer func() {
		if reply.Disposition == fault.NoFailure && reply.Cause != nil {
			reply.Disposition = fault.Classify(reply.Cause)
		}
		if reply.Committed() || event.Outcome != audit.Unconfirmed {
			event.Outcome = reply.AuditOutcome()
		}
		audit.Emit(ctx, s.Audit, event)
	}()
	tok := strings.TrimSpace(changeToken)
	if tok == "" || newPassword == "" {
		return security.Change{Code: security.InvalidPasswordChange, Disposition: fault.Rejected}
	}
	if len(newPassword) > MaxPasswordBytes {
		return security.Change{Code: security.PasswordTooLong, Disposition: fault.Rejected}
	}
	policy := LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !ValidatePasswordPolicy(newPassword, policy) {
		return security.Change{Code: security.PasswordPolicyFailed, Disposition: fault.Rejected, PolicyMinLength: policy.PasswordMinLength}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return security.Change{Code: security.PasswordOriginDenied, Disposition: fault.Rejected}
	}
	tokStore, ok := s.Store.(forcedPasswordTokenStore)
	if !ok {
		return security.Change{Code: security.PasswordWriteFailed, Cause: errors.New("forced password change store unavailable")}
	}
	now := clock.Now(s.Clock).UnixMilli()
	account, err := tokStore.ByPasswordChangeToken(ctx, tok, now)
	if err != nil {
		if api.IsMissing(err) {
			return security.Change{Code: security.PasswordChangeTokenInvalid, Disposition: fault.Rejected}
		}
		return storeFailure(security.PasswordWriteFailed, err)
	}
	event.Actor = audit.UUID(account.UUID)
	event.Object = audit.Ref("account", account.UUID)
	if account.IsMemorialized() {
		return security.Change{Code: security.AccountMemorialized, Disposition: fault.Rejected}
	}
	if account.IsDeactivating() || account.IsAnonymized() || account.IsSoftDeleted() {
		return security.Change{Code: security.AccountFrozen, Disposition: fault.Rejected}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(account.UUID))
	if !allowed {
		return security.Change{Code: security.PasswordRateLimited, Disposition: fault.Rejected, RetryAfterSeconds: retryAfter}
	}
	defer release()
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return security.Change{Code: security.PasswordHashBusy, Cause: err}
	}
	defer releaseHash()
	if err := passwords.Compare(ctx, account.Password, newPassword); err == nil {
		return security.Change{Code: security.PasswordUnchanged, Disposition: fault.Rejected}
	}
	event.Outcome = audit.Unconfirmed
	if err := s.rotatePassword(ctx, passwords, account, newPassword, now); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return storeFailure(security.PasswordWriteFailed, err)
	}
	if err := s.Store.RevokeAllSessions(ctx, account.UUID, "", now); err != nil {
		event.Outcome = writeFailureOutcome(err)
		return storeFailure(security.PasswordWriteFailed, err)
	}
	return security.Change{Code: security.PasswordChanged}
}

func (s *Accounts) rotatePassword(ctx context.Context, passwords *Passwords, account api.Credentials, newPassword string, now int64) error {
	hash, err := passwords.Hash(ctx, newPassword)
	if err != nil {
		return err
	}
	token, _, err := NewSession(s.Random)
	if err != nil {
		return err
	}
	return s.Store.SetPassword(ctx, account, hash, token, "", now)
}

func storeFailure(code security.ChangeCode, err error) security.Change {
	r := security.Change{Code: code, Cause: err}
	if api.IsMissing(err) {
		r.Disposition = fault.Rejected
	}
	return r
}
