package devices

import (
	"context"
	"errors"

	gonanoid "github.com/matoous/go-nanoid/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
)

func factorRecoveryCodes(ctx context.Context, random entropy.Generator) (*action.MethodData, []string, string, error) {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if random == nil {
		random = entropy.GenerateFunc(gonanoid.Generate)
	}
	recovery, err := random.Generate(alphabet, 24)
	if err != nil {
		return nil, nil, "", err
	}
	recoveryHash, err := proof.HashSaltedCode(recovery)
	if err != nil {
		return nil, nil, "", err
	}
	result := &action.MethodData{Recovery: recovery}
	var hashes []string
	seen := map[string]bool{}
	for len(result.Backup) < 5 {
		if err := ctx.Err(); err != nil {
			return nil, nil, "", err
		}
		code, err := random.Generate(alphabet, 6)
		if err != nil {
			return nil, nil, "", err
		}
		if seen[code] {
			continue
		}
		hash, err := proof.HashSaltedCode(code)
		if err != nil {
			return nil, nil, "", err
		}
		seen[code] = true
		hashes = append(hashes, hash)
		result.Backup = append(result.Backup, code)
	}
	return result, hashes, recoveryHash, nil
}

func (s *Actions) DeleteFactor(ctx context.Context, in action.Input, isTOTP bool) (resp action.Factor) {
	outcome := fault.NoFailure
	var cause error
	event := audit.Event{Action: audit.Define("verification.email.disable")}
	if isTOTP {
		event.Action = audit.Define("verification.totp.disable")
	}
	defer func() {
		resp.Disposition, resp.Cause = outcome, cause
		s.finishAudit(ctx, event, resp.Applied(), outcome)
	}()
	code := in.Code
	if isTOTP {
		code = in.OTP
	}
	fail := func(code action.FactorCode) action.Factor { return action.Factor{Code: code} }
	if in.Password == "" || code == "" {
		outcome = fault.Rejected
		return fail(action.DisableInvalid)
	}
	a, err := s.Devices.Session(ctx, in.UUID, in.Token)
	if err != nil {
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		return fail(action.DisableSession)
	}
	event.Actor = audit.UUID(a.UUID)
	event.Object = audit.Ref("account", a.UUID)
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		outcome = fault.Rejected
		return fail(action.DisableOriginDenied)
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(a.UUID))
	if !allowed {
		outcome = fault.Rejected
		return action.Factor{Code: action.DisableRateLimited, RetryAfterSeconds: retryAfter}
	}
	defer release()
	expected := "email"
	if isTOTP {
		expected = "totp"
	}
	if a.Type != expected {
		outcome = fault.Rejected
		return fail(action.FactorMismatch)
	}
	if s.Passwords == nil {
		cause = errors.New("password verifier unavailable")
		outcome = fault.Dependency
		return fail(action.PasswordMismatch)
	}
	if err = s.Passwords.Compare(ctx, a.Password, in.Password); err != nil {
		if fault.Classify(err) == fault.Rejected {
			outcome = fault.Rejected
		} else {
			cause = err
			outcome = fault.Classify(cause)
		}
		return fail(action.PasswordMismatch)
	}
	if isTOTP {
		p, err := s.CheckTOTP(ctx, a.UUID, "", code, true, false)
		if err != nil {
			cause = err
			outcome = fault.Classify(cause)
			return fail(action.DisableProofFailed)
		}
		event.Outcome = audit.Unconfirmed
		err = s.Devices.DisableTOTP(ctx, a, in.Token, p, s.Now)
		if err != nil {
			cause = proof.FromStore(err)
			outcome = fault.Classify(cause)
			event.Outcome = audit.WriteFailure(err)
			return fail(action.DisableTOTPWriteFailed)
		}
		return action.Factor{Code: action.TOTPDisabled}
	}
	challenge, err := s.CheckEmail(ctx, true, a.UUID, code, "delete-email-2fa")
	if err != nil {
		cause = err
		outcome = fault.Classify(cause)
		return fail(action.DisableProofFailed)
	}
	if challenge.Revision != a.Revision || challenge.AccountID != "" && challenge.AccountID != a.UUID {
		outcome = fault.Rejected
		return fail(action.DisableProofFailed)
	}
	event.Outcome = audit.Unconfirmed
	err = s.Devices.DisableEmail(ctx, a, in.Token, challenge, s.Now)
	if err != nil {
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		event.Outcome = audit.WriteFailure(err)
		return fail(action.DisableEmailWriteFailed)
	}
	return action.Factor{Code: action.EmailDisabled}
}

func (s *Actions) ResetEmployee(ctx context.Context, actor access.Principal, uid int64, requestID string) (err error) {
	event := audit.Event{Action: audit.Define("verification.employee.factor_reset"), Actor: audit.UUID(actor.AccountID), Object: audit.UID(uid), Outcome: audit.Denied}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	if actor.AuthMethod != access.AuthBearer || actor.AccountID == "" || actor.UID == uid || requestID == "" || uid < 1 {
		return rejectedReset{}
	}
	if s.AdminRoles == nil {
		event.Outcome = audit.Failed
		return errors.New("role authority unavailable")
	}
	allowed, err := s.AdminRoles.IsBuiltinSuperAdmin(ctx, actor.AccountID)
	if err != nil {
		event.Outcome = audit.Failed
		return err
	}
	if !allowed {
		return rejectedReset{}
	}
	event.Outcome = audit.Unconfirmed
	err = s.Devices.ResetEmployee(ctx, uid, actor.AccountID+"/"+requestID, s.Now().UnixMilli())
	if err == nil {
		event.Outcome = audit.Succeeded
	} else if fault.Classify(err) == fault.Rejected {
		event.Outcome = audit.Denied
	} else {
		event.Outcome = audit.WriteFailure(err)
	}
	return err
}

type rejectedReset struct{}

func (rejectedReset) Error() string           { return "employee recovery requires a different administrator" }
func (rejectedReset) BusinessRejected() bool  { return true }
func (rejectedReset) RecoveryForbidden() bool { return true }
