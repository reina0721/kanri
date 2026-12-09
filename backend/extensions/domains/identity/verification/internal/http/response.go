package factorhttp

import (
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/locales"
)

type TwoFactorStatusData struct {
	Enabled   bool   `json:"enabled"`
	Method    string `json:"method"`
	CreatedAt string `json:"createdAt,omitempty"`
}

type TOTPProvisionData struct {
	OTPAuth string `json:"otpAuth"`
}

type TOTPConfirmedData struct {
	BackupCodes  []string `json:"backupCodes"`
	RecoveryCode string   `json:"recoveryCode"`
}

type TwoFactorDisabledData struct {
	Disabled bool `json:"disabled"`
}

type VerificationCodeSentData struct {
	Sent             bool `json:"sent"`
	ExpiresInSeconds int  `json:"expiresInSeconds,omitempty"`
	CooldownSeconds  int  `json:"cooldownSeconds,omitempty"`
}

func writeError(resp transport.Responder, w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(resp, w, r, locales.Catalog(), status, code, nil)
}

func writeState(resp transport.Responder, w http.ResponseWriter, r *http.Request, state api.FactorState) {
	w.Header().Set("Cache-Control", "no-store")
	switch state.Condition {
	case api.FactorDisabled:
		resp.OK(w, r, TwoFactorStatusData{Enabled: false, Method: "none"})
	case api.FactorEmailEnabled:
		resp.OK(w, r, TwoFactorStatusData{Enabled: true, Method: "email"})
	case api.FactorTOTPEnabled:
		data := TwoFactorStatusData{Enabled: true, Method: "totp"}
		if state.Created != nil && *state.Created > 0 {
			data.CreatedAt = time.UnixMilli(*state.Created).UTC().Format(time.RFC3339)
		}
		resp.OK(w, r, data)
	case api.FactorEmailRequired:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
	case api.FactorAccountUnavailable, api.FactorSessionUnavailable:
		writeError(resp, w, r, http.StatusNotFound, "verification.account_not_found")
	default:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
	}
}

func writeFactorResult(resp transport.Responder, w http.ResponseWriter, r *http.Request, res action.Factor, createdStatus bool) {
	w.Header().Set("Cache-Control", "no-store")
	switch res.Code {
	case action.Created:
		var data any
		if res.Data != nil && res.Data.OTPAuth != "" {
			data = TOTPProvisionData{OTPAuth: res.Data.OTPAuth}
		}
		if createdStatus {
			resp.Created(w, r, data)
		} else {
			resp.OK(w, r, data)
		}
	case action.EmailConfirmed:
		resp.OK(w, r, TwoFactorStatusData{Enabled: true, Method: "email"})
	case action.Confirmed:
		data := TOTPConfirmedData{}
		if res.Data != nil {
			data.BackupCodes = res.Data.Backup
			data.RecoveryCode = res.Data.Recovery
		}
		resp.OK(w, r, data)
	case action.TOTPDisabled, action.EmailDisabled:
		resp.OK(w, r, TwoFactorDisabledData{Disabled: true})
	case action.ConfirmInvalid, action.DisableInvalid:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
	case action.CreateOriginDenied, action.ConfirmOriginDenied, action.DisableOriginDenied:
		writeError(resp, w, r, http.StatusForbidden, "verification.origin_denied")
	case action.CreateRateLimited, action.ConfirmRateLimited, action.DisableRateLimited:
		retry := res.RetryAfterSeconds
		if retry < 1 {
			retry = 1
		}
		transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "verification.rate_limited", nil)
	case action.CreateSession, action.ConfirmSession, action.DisableSession:
		writeError(resp, w, r, http.StatusNotFound, "verification.account_not_found")
	case action.AlreadyEnabled, action.StoredDeviceEnabled:
		writeError(resp, w, r, http.StatusConflict, "verification.factor_already_enabled")
	case action.FactorMismatch:
		writeError(resp, w, r, http.StatusConflict, "verification.factor_not_enabled")
	case action.FactorMailUnavailable:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.mail_not_configured")
	case action.EmailMissing:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.email_missing")
	case action.PasswordMismatch:
		if res.Cause != nil {
			writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
			return
		}
		writeError(resp, w, r, http.StatusUnauthorized, "verification.invalid_password")
	case action.ConfirmProofFailed, action.DisableProofFailed:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_code")
	default:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
	}
}

func writeSendResult(resp transport.Responder, w http.ResponseWriter, r *http.Request, res action.Delivery) {
	w.Header().Set("Cache-Control", "no-store")
	switch res.Code {
	case action.Sent:
		resp.OK(w, r, VerificationCodeSentData{Sent: true, ExpiresInSeconds: res.TTLSeconds, CooldownSeconds: res.CooldownSeconds})
	case action.MailNotConfigured:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.mail_not_configured")
	case action.SendPasswordInvalid:
		writeError(resp, w, r, http.StatusUnauthorized, "verification.invalid_password")
	case action.InvalidSend:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
	case action.SendOriginDenied:
		writeError(resp, w, r, http.StatusForbidden, "verification.origin_denied")
	case action.MailSessionFailed:
		writeError(resp, w, r, http.StatusNotFound, "verification.account_not_found")
	case action.OtherFactor:
		writeError(resp, w, r, http.StatusConflict, "verification.other_factor_active")
	case action.MailAccountIncomplete:
		writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.email_missing")
	case action.SendBusy:
		retry := res.RetryAfterSeconds
		if retry < 1 {
			retry = 1
		}
		transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "verification.rate_limited", nil)
	case action.Cooldown:
		retry := res.CooldownSeconds
		if retry <= 0 {
			retry = 60
		}
		transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "verification.cooldown_active", nil)
	case action.SendsExceeded:
		writeError(resp, w, r, http.StatusTooManyRequests, "verification.daily_send_limit")
	case action.AttemptsExceeded:
		writeError(resp, w, r, http.StatusTooManyRequests, "verification.daily_verify_limit")
	case action.DeliveryFailed, action.RestoreFailed:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.delivery_failed")
	default:
		writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
	}
}
