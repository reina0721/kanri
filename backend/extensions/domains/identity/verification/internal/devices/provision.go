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
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
)

type enrollmentStep func(context.Context, api.FactorAccount, action.Input, *audit.Event) action.Factor

func (s *Actions) PrepareTOTP(ctx context.Context, in action.Input) action.Factor {
	return s.withInactiveAccount(ctx, in, audit.Define("verification.totp.prepare"), s.prepareTOTP)
}

func (s *Actions) ConfirmEmail(ctx context.Context, in action.Input) action.Factor {
	return s.withInactiveAccount(ctx, in, audit.Define("verification.email.enable"), s.confirmEmail)
}

func (s *Actions) withInactiveAccount(ctx context.Context, in action.Input, name audit.Action, step enrollmentStep) (r action.Factor) {
	event := audit.Event{Action: name}
	defer func() { s.finishAudit(ctx, event, r.Applied(), r.Disposition) }()
	a, err := s.Devices.Session(ctx, in.UUID, in.Token)
	if err != nil {
		return factorFailure(action.CreateSession, proof.FromStore(err))
	}
	event.Actor, event.Object = audit.UUID(a.UUID), audit.Ref("account", a.UUID)
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return action.Factor{Code: action.CreateOriginDenied, Disposition: fault.Rejected}
	}
	release, allowed, retry := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(a.UUID))
	if !allowed {
		return action.Factor{Code: action.CreateRateLimited, Disposition: fault.Rejected, RetryAfterSeconds: retry}
	}
	defer release()
	if a.Type == "totp" || a.Type == "email" {
		return action.Factor{Code: action.AlreadyEnabled, Disposition: fault.Rejected, ExistingType: a.Type}
	}
	return step(ctx, a, in, &event)
}

func factorFailure(code action.FactorCode, err error) action.Factor {
	return action.Factor{Code: code, Cause: err, Disposition: fault.Classify(err)}
}

func (s *Actions) prepareTOTP(ctx context.Context, a api.FactorAccount, _ action.Input, event *audit.Event) action.Factor {
	enabled, err := s.Devices.HasEnabledTOTP(ctx, a.UUID)
	if err != nil {
		return factorFailure(action.DeviceLookupFailed, err)
	}
	if enabled {
		return action.Factor{Code: action.StoredDeviceEnabled, ExistingType: "totp", Disposition: fault.Rejected}
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Kanri", AccountName: cmp.Or(a.Email, a.UUID, "Kanri"), SecretSize: 20, Rand: entropy.Reader(s.Bytes)})
	if err != nil {
		return factorFailure(action.KeyGenerationFailed, err)
	}
	secret := key.Secret()
	uri := "otpauth://totp/" + url.PathEscape("Kanri:"+a.Email) + "?" + url.Values{"secret": {secret}, "issuer": {"Kanri"}}.Encode()
	event.Outcome = audit.Unconfirmed
	if err = s.Devices.SavePendingTOTP(ctx, a.UUID, secret, uri, a.Revision, s.Now().UnixMilli()); err != nil {
		event.Outcome = audit.WriteFailure(err)
		return factorFailure(action.PendingWriteFailed, err)
	}
	return action.Factor{Code: action.Created, Data: &action.MethodData{OTPAuth: uri}}
}

func (s *Actions) confirmEmail(ctx context.Context, a api.FactorAccount, in action.Input, event *audit.Event) action.Factor {
	if a.EmailLower == "" {
		return action.Factor{Code: action.EmailMissing, Disposition: fault.Rejected}
	}
	if s.MailReadiness == nil {
		return action.Factor{Code: action.FactorMailUnavailable, Disposition: fault.Dependency}
	}
	ready, err := s.MailReadiness.Ready(ctx)
	if err != nil {
		return factorFailure(action.EmailWriteFailed, err)
	}
	if !ready {
		return action.Factor{Code: action.FactorMailUnavailable, Disposition: fault.Dependency}
	}
	ch, err := s.CheckEmail(ctx, true, a.UUID, in.Code, "enable-email-2fa")
	if err != nil {
		return factorFailure(action.ConfirmProofFailed, err)
	}
	if ch.Recipient != a.EmailLower || ch.Revision != a.Revision {
		return action.Factor{Code: action.ConfirmProofFailed, Disposition: fault.Rejected}
	}
	event.Outcome = audit.Unconfirmed
	if err = s.Devices.ConfirmEmail(ctx, a, in.Token, ch, s.Now().UnixMilli()); err != nil {
		event.Outcome = audit.WriteFailure(err)
		return factorFailure(action.EmailWriteFailed, proof.FromStore(err))
	}
	return action.Factor{Code: action.EmailConfirmed}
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
