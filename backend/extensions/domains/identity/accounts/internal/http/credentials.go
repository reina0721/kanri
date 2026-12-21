package http

import (
	stdhttp "net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

func (e endpoints) changeEmail(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	var in ChangeEmailRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res := e.actions.ChangeEmail(r.Context(), principal.AccountID, security.EmailChange{
		Old:      in.OldEmail,
		New:      in.NewEmail,
		Password: in.Password,
		OldCode:  in.OldVerificationCode,
		NewCode:  in.NewVerificationCode,
	})
	if res.Code == security.EmailChanged {
		w.Header().Set("Cache-Control", "no-store")
		e.responder.OK(w, r, EmailUpdatedData{Email: in.NewEmail})
		return
	}
	e.writeChangeError(w, r, res)
}

func (e endpoints) changePassword(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	var in ChangePasswordRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res := e.actions.ChangePassword(r.Context(), principal.AccountID, principal.SessionID, security.PasswordChange{
		Old:  in.OldPassword,
		New:  in.NewPassword,
		Code: in.VerificationCode,
	})
	if res.Code == security.PasswordChanged {
		w.Header().Set("Cache-Control", "no-store")
		e.responder.OK(w, r, PasswordUpdatedData{Updated: true})
		return
	}
	e.writeChangeError(w, r, res)
}

func (e endpoints) passwordReset() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var in PasswordResetRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		res := e.actions.RecoverPassword(r.Context(), security.PasswordRecovery{
			Email: in.Email,
			New:   in.NewPassword,
			Code:  in.VerificationCode,
		})
		if res.Code == security.PasswordRecovered {
			w.Header().Set("Cache-Control", "no-store")
			e.responder.OK(w, r, PasswordResetData{Reset: true})
			return
		}
		e.writeChangeError(w, r, res)
	}
}

func (e endpoints) writeChangeError(w stdhttp.ResponseWriter, r *stdhttp.Request, res security.Change) {
	switch res.Code {
	case security.InvalidEmailChange, security.InvalidPasswordChange, security.InvalidRecovery:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
	case security.PasswordTooLong:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
	case security.PasswordPolicyFailed:
		var params map[string]any
		if res.PolicyMinLength > 0 {
			params = map[string]any{"minLength": res.PolicyMinLength}
		}
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_policy_failed", params)
	case security.PasswordTotpCodeRequired:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.totp_code_required", nil)
	case security.PasswordVerificationCodeRequired:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.verification_code_required", nil)
	case security.EmailOriginDenied, security.PasswordOriginDenied, security.RecoveryOriginDenied:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.origin_denied", nil)
	case security.AccountMemorialized:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_memorialized", nil)
	case security.AccountFrozen:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_deactivating", nil)
	case security.PasswordResetDisabled:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.password_reset_disabled", nil)
	case security.EmailUnchanged:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.email_unchanged", nil)
	case security.EmailTaken:
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.email_taken", nil)
	case security.PasswordUnchanged:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_unchanged", nil)
	case security.PasswordChangeTokenInvalid:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.password_change_token_invalid", nil)
	case security.OldEmailMismatch:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.old_email_mismatch", nil)
	case security.EmailPasswordMismatch, security.OldPasswordMismatch:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.old_password_invalid", nil)
	case security.OldEmailProofFailed, security.NewEmailProofFailed, security.PasswordProofFailed, security.RecoveryProofFailed:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.verification_failed", nil)
	case security.EmailRateLimited, security.PasswordRateLimited, security.RecoveryRateLimited, security.PasswordHashBusy, security.RecoveryHashBusy:
		e.writeRateLimited(w, r, res.RetryAfterSeconds)
	default:
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
	}
}
