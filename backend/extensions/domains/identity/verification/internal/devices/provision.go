package devices

import (
	"cmp"
	"context"
	"net/url"

	"github.com/pquerna/otp/totp"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
)

func (s *Actions) CreateFactor(ctx context.Context, in action.Input, isTOTP bool) (resp action.Factor) {
	outcome := fault.NoFailure
	var cause error
	event := audit.Event{Action: audit.Define("verification.email.enable")}
	if isTOTP {
		event.Action = audit.Define("verification.totp.prepare")
	}
	defer func() {
		resp.Disposition, resp.Cause = outcome, cause
		s.finishAudit(ctx, event, resp.Applied(), outcome)
	}()
	a, err := s.Devices.Session(ctx, in.UUID, in.Token)
	resp.Code = action.CreateSession
	if err != nil {
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		return resp
	}
	event.Actor = audit.UUID(a.UUID)
	event.Object = audit.Ref("account", a.UUID)
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		resp.Code = action.CreateOriginDenied
		outcome = fault.Rejected
		return resp
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(a.UUID))
	if !allowed {
		resp.Code = action.CreateRateLimited
		resp.RetryAfterSeconds = retryAfter
		outcome = fault.Rejected
		return resp
	}
	defer release()
	if a.Type == "email" || a.Type == "totp" {
		outcome = fault.Rejected
		resp.ExistingType = a.Type
		resp.Code = action.AlreadyEnabled
		return resp
	}
	now := s.Now().UnixMilli()
	if isTOTP {
		enabled, err := s.Devices.HasEnabledTOTP(ctx, a.UUID)
		if err != nil {
			cause = err
			outcome = fault.Classify(cause)
			resp.Code = action.DeviceLookupFailed
			return resp
		}
		if enabled {
			outcome = fault.Rejected
			resp.ExistingType = "totp"
			resp.Code = action.StoredDeviceEnabled
			return resp
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: "Kanri", AccountName: cmp.Or(a.Email, a.UUID, "Kanri"), SecretSize: 20, Rand: entropy.Reader(s.Bytes)})
		if err != nil {
			cause = err
			outcome = fault.Classify(cause)
			resp.Code = action.KeyGenerationFailed
			return resp
		}
		secret := key.Secret()
		uri := "otpauth://totp/" + url.PathEscape("Kanri:"+a.Email) + "?" + url.Values{"secret": {secret}, "issuer": {"Kanri"}}.Encode()
		event.Outcome = audit.Unconfirmed
		err = s.Devices.SavePendingTOTP(ctx, a.UUID, secret, uri, now)
		if err != nil {
			event.Outcome = audit.WriteFailure(err)
			cause = err
			outcome = fault.Classify(cause)
			resp.Code = action.PendingWriteFailed
			return resp
		}
		resp.Data = &action.MethodData{OTPAuth: uri}
	} else {
		if a.EmailLower == "" {
			outcome = fault.Rejected
			resp.Code = action.EmailMissing
			return resp
		}
		event.Outcome = audit.Unconfirmed
		if err := s.Devices.EnableEmail(ctx, a.UUID, in.Token, now); err != nil {
			event.Outcome = audit.WriteFailure(err)
			cause = proof.FromStore(err)
			outcome = fault.Classify(cause)
			resp.Code = action.EmailWriteFailed
			return resp
		}
		resp.Data = &action.MethodData{Email: a.Email, EmailLower: a.EmailLower}
	}
	resp.Code = action.Created
	return resp
}
func (s *Actions) ConfirmTOTP(ctx context.Context, in action.Input) (resp action.Factor) {
	outcome := fault.NoFailure
	var cause error
	event := audit.Event{Action: audit.Define("verification.totp.enable")}
	defer func() {
		resp.Disposition, resp.Cause = outcome, cause
		s.finishAudit(ctx, event, resp.Applied(), outcome)
	}()
	resp = action.Factor{Code: action.ConfirmSession}
	a, err := s.Devices.Session(ctx, in.UUID, in.Token)
	if err != nil {
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		return resp
	}
	event.Actor = audit.UUID(a.UUID)
	event.Object = audit.Ref("account", a.UUID)
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		resp.Code = action.ConfirmOriginDenied
		outcome = fault.Rejected
		return resp
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(a.UUID))
	if !allowed {
		resp.Code = action.ConfirmRateLimited
		resp.RetryAfterSeconds = retryAfter
		outcome = fault.Rejected
		return resp
	}
	defer release()
	resp.Code = action.ConfirmInvalid
	if in.OTPAuth == "" || a.Type == "email" || a.Type == "totp" {
		outcome = fault.Rejected
		return resp
	}
	resp.Code = action.ConfirmProofFailed
	p, err := s.CheckTOTP(ctx, a.UUID, in.OTPAuth, in.OTP, false, false)
	if err != nil {
		cause = err
		outcome = fault.Classify(cause)
		return resp
	}
	resp.Code = action.RecoveryGenerationFailed
	result, hashes, recovery, err := factorRecoveryCodes(ctx, s.Random)
	if err != nil {
		cause = err
		outcome = fault.Classify(cause)
		return resp
	}
	now := s.Now().UnixMilli()
	event.Outcome = audit.Unconfirmed
	err = s.Devices.ConfirmTOTP(ctx, a.UUID, in.Token, p.Device, hashes, recovery, now)
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		resp.Code = action.ConfirmWriteFailed
		return resp
	}
	return action.Factor{Code: action.Confirmed, Data: result}
}

func (s *Actions) finishAudit(ctx context.Context, event audit.Event, success bool, outcome fault.Kind) {
	switch {
	case success:
		event.Outcome = audit.Succeeded
	case outcome == fault.Rejected && event.Outcome != audit.Unconfirmed:
		event.Outcome = audit.Denied
	case event.Outcome == "":
		event.Outcome = audit.Failed
	}
	audit.Emit(ctx, s.Audit, event)
}
