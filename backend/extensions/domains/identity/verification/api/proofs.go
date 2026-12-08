// Package api declares the verification capabilities consumed by other units.
package api

import "context"

// Codes verifies one-time proofs for registration, login and credential changes.
// A refused proof may implement BusinessRejected() bool. Callers select public
// text locally and use errors.Is/As to inspect cancellation or a storage cause.
type Codes interface {
	VerifyEmail(ctx context.Context, email, code, purpose string) error
	VerifyAccount(ctx context.Context, uuid, token, code, purpose string) error
	VerifyLoginTOTP(ctx context.Context, uuid, token, code string) error
}

// FactorCondition describes the authoritative result of a factor lookup.
type FactorCondition uint8

const (
	FactorUnknown FactorCondition = iota
	FactorEmailRequired
	FactorAccountUnavailable
	FactorSessionUnavailable
	FactorDeviceUnavailable
	FactorDisabled
	FactorEmailEnabled
	FactorTOTPEnabled
)

type FactorState struct {
	Condition FactorCondition
	Created   *int64
	Cause     error `json:"-"`
}

type FactorStates interface {
	StateByEmail(ctx context.Context, email string) FactorState
	StateBySession(ctx context.Context, uuid, token string) FactorState
}

// Proofs is the contract of verification.proof@2. Consumers of codes alone
// can request the narrower Codes interface.
type Proofs interface {
	Codes
	FactorStates
	VerifyStepUpTOTP(ctx context.Context, uuid, code string) error
}
