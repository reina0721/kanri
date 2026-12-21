package security

import (
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

type EmailChange struct {
	Old, New, Password, OldCode, NewCode string `json:"-"`
}
type PasswordChange struct {
	Old, New, Code string `json:"-"`
}
type PasswordRecovery struct {
	Email, New, Code string `json:"-"`
}

type ChangeCode uint8

const (
	UnknownChange ChangeCode = iota
	InvalidEmailChange
	EmailSessionUnavailable
	EmailOriginDenied
	EmailRateLimited
	EmailUnchanged
	OldEmailMismatch
	EmailPasswordMismatch
	EmailPasswordCheckFailed
	OldEmailProofFailed
	NewEmailProofFailed
	EmailWriteFailed
	EmailChanged
	InvalidPasswordChange
	PasswordSessionUnavailable
	PasswordOriginDenied
	PasswordRateLimited
	PasswordHashBusy
	PasswordProofFailed
	OldPasswordMismatch
	OldPasswordCheckFailed
	PasswordTooLong
	PasswordPolicyFailed
	PasswordWriteFailed
	PasswordChanged
	InvalidRecovery
	RecoveryOriginDenied
	RecoveryRateLimited
	RecoveryHashBusy
	RecoveryProofFailed
	RecoveryWriteFailed
	PasswordRecovered
	AccountMemorialized
	AccountFrozen
	PasswordResetDisabled
	EmailTaken
	PasswordUnchanged
	PasswordChangeTokenInvalid
	PasswordTotpCodeRequired
	PasswordVerificationCodeRequired
)

type Change struct {
	Code              ChangeCode
	Cause             error `json:"-"`
	Disposition       fault.Kind
	RetryAfterSeconds int `json:"-"`
	PolicyMinLength   int `json:"-"`
}

func (r Change) Committed() bool {
	return r.Code == EmailChanged || r.Code == PasswordChanged || r.Code == PasswordRecovered
}
func (r Change) AuditOutcome() audit.Outcome {
	if r.Committed() {
		return audit.Succeeded
	}
	if r.Disposition == fault.Rejected {
		return audit.Denied
	}
	return audit.Failed
}
