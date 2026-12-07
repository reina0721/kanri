package factorhttp

import (
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

func addDevices(out transport.Routes, guard Guard, resp transport.Responder, s FactorOperations) error {
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/totp", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		writeFactorResult(resp, w, r, s.CreateFactor(r.Context(), action.Input{UUID: p.AccountID}, true), true)
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/totp/confirm", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		var in ConfirmTOTPRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		writeFactorResult(resp, w, r, s.ConfirmTOTP(r.Context(), action.Input{
			UUID:    p.AccountID,
			OTPAuth: in.OTPAuth,
			OTP:     in.TOTPCode,
		}), false)
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/totp/disable", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		var in DisableTOTPRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		writeFactorResult(resp, w, r, s.DeleteFactor(r.Context(), action.Input{
			UUID:     p.AccountID,
			Password: in.Password,
			OTP:      in.TOTPCode,
		}, true), false)
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/email", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		writeFactorResult(resp, w, r, s.CreateFactor(r.Context(), action.Input{UUID: p.AccountID}, false), true)
	})); err != nil {
		return err
	}
	return route(out, http.MethodPost, "/api/v1/me/2fa/email/disable", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		var in DisableEmail2FARequest
		if !resp.Decode(w, r, &in) {
			return
		}
		writeFactorResult(resp, w, r, s.DeleteFactor(r.Context(), action.Input{
			UUID:     p.AccountID,
			Password: in.Password,
			Code:     in.VerificationCode,
		}, false), false)
	}))
}
