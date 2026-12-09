package factorhttp

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

func addDevices(out transport.Routes, guard Guard, resp transport.Responder, s FactorOperations, mail Mail) error {
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/totp", enrollmentHandler(guard, resp, func(w http.ResponseWriter, r *http.Request, inFactor action.Input) {
		writeFactorResult(resp, w, r, s.PrepareTOTP(r.Context(), inFactor), true)
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/totp/confirm", enrollmentHandler(guard, resp, func(w http.ResponseWriter, r *http.Request, inFactor action.Input) {
		var in ConfirmTOTPRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		inFactor.OTPAuth, inFactor.OTP = in.OTPAuth, in.TOTPCode
		writeFactorResult(resp, w, r, s.ConfirmTOTP(r.Context(), inFactor), false)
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
		writeError(resp, w, r, http.StatusGone, "verification.enrollment_required")
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/email/prepare", enrollmentHandler(guard, resp, func(w http.ResponseWriter, r *http.Request, in action.Input) {
		var body struct {
			Password string `json:"password"`
		}
		if !resp.Decode(w, r, &body) {
			return
		}
		in.Password, in.Locales = body.Password, transport.AcceptedLocales(r.Context())
		writeSendResult(resp, w, r, mail.PrepareEnrollment(r.Context(), in))
	})); err != nil {
		return err
	}
	if err := route(out, http.MethodPost, "/api/v1/me/2fa/email/confirm", enrollmentHandler(guard, resp, func(w http.ResponseWriter, r *http.Request, in action.Input) {
		var body struct {
			Code string `json:"verificationCode"`
		}
		if !resp.Decode(w, r, &body) {
			return
		}
		in.Code = body.Code
		writeFactorResult(resp, w, r, s.ConfirmEmail(r.Context(), in), false)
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

// Enrollment credentials are accepted only on the four prepare/confirm routes.
// The account owner verifies their hash, expiry and subject on both lookup and commit.
func enrollmentHandler(guard Guard, resp transport.Responder, next func(http.ResponseWriter, *http.Request, action.Input)) http.HandlerFunc {
	session := guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		if p.AuthMethod == access.AuthPAT {
			writeError(resp, w, r, http.StatusForbidden, "verification.interactive_required")
			return
		}
		next(w, r, action.Input{UUID: p.AccountID})
	})
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Enrollment") {
			session(w, r)
			return
		}
		subject, secret, ok := strings.Cut(strings.TrimPrefix(raw, "enr_"), ".")
		if !strings.HasPrefix(raw, "enr_") || !ok || subject == "" || secret == "" {
			writeError(resp, w, r, http.StatusUnauthorized, "verification.invalid_input")
			return
		}
		next(w, r, action.Input{UUID: subject, Token: raw})
	}
}

func addReset(out transport.Routes, guard Guard, resp transport.Responder, s FactorOperations) error {
	const path = "/api/v1/admin/users/{uid}/2fa/reset"
	h := guard.RequireBearerOnly("admin.users.write", func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		uid, err := strconv.ParseInt(r.PathValue("uid"), 10, 64)
		if err != nil || uid < 1 {
			writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
			return
		}
		var body struct {
			RequestID string `json:"requestId"`
		}
		if !resp.Decode(w, r, &body) {
			return
		}
		id, err := uuid.Parse(body.RequestID)
		if err != nil || id == uuid.Nil {
			writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
			return
		}
		if err = s.ResetEmployee(r.Context(), p, uid, id.String()); err != nil {
			if denial, ok := fault.As[interface {
				error
				RecoveryForbidden() bool
			}](err); ok && denial.RecoveryForbidden() {
				writeError(resp, w, r, http.StatusForbidden, "verification.recovery_forbidden")
				return
			}
			if fault.Classify(err) == fault.Rejected {
				writeError(resp, w, r, http.StatusConflict, "verification.invalid_input")
			} else {
				writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		resp.OK(w, r, struct {
			Reset bool `json:"reset"`
		}{true})
	})
	return out.AddRoute(transport.Route{ID: "POST " + path, Method: http.MethodPost, Path: path, Permission: "admin.users.write", OperationOwner: "verification", OperationName: "POST " + path, Handle: h})
}
