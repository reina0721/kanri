package action

import (
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

type Input struct {
	Locales  []string
	UUID     string
	Token    string
	Email    string
	Purpose  string
	OTP      string
	OTPAuth  string
	Password string
	Code     string
}

type FactorCode uint8

const (
	UnknownFactor FactorCode = iota
	CreateSession
	CreateOriginDenied
	CreateRateLimited
	AlreadyEnabled
	DeviceLookupFailed
	StoredDeviceEnabled
	KeyGenerationFailed
	PendingWriteFailed
	EmailMissing
	FactorMailUnavailable
	EmailWriteFailed
	Created
	ConfirmSession
	ConfirmOriginDenied
	ConfirmRateLimited
	ConfirmInvalid
	ConfirmProofFailed
	RecoveryGenerationFailed
	ConfirmWriteFailed
	Confirmed
	DisableInvalid
	DisableOriginDenied
	DisableRateLimited
	DisableSession
	FactorMismatch
	PasswordMismatch
	DisableProofFailed
	DisableTOTPWriteFailed
	DisableEmailWriteFailed
	TOTPDisabled
	EmailConfirmed
	EmailDisabled
)

type MethodData struct {
	OTPAuth  string
	Backup   []string
	Recovery string
}

type Factor struct {
	Code              FactorCode
	Disposition       fault.Kind
	Cause             error
	RetryAfterSeconds int
	ExistingType      string
	Data              *MethodData
}

func (r Factor) Applied() bool {
	return r.Code == EmailConfirmed || r.Code == Created || r.Code == Confirmed || r.Code == EmailDisabled || r.Code == TOTPDisabled
}

type SendCode uint8

const (
	UnknownSend SendCode = iota
	InvalidSend
	SendPasswordInvalid
	MailNotConfigured
	SendOriginDenied
	MailSessionFailed
	OtherFactor
	MailAccountIncomplete
	SendBusy
	CodeGenerationFailed
	TemplateFailed
	MailerMissing
	ReservationFailed
	AttemptsExceeded
	SendsExceeded
	Cooldown
	InvalidReservation
	DeliveryFailed
	RestoreFailed
	Sent
)

type Delivery struct {
	Code                           SendCode
	Disposition                    fault.Kind
	Cause                          error
	RetryAfterSeconds              int
	Cooling, MaxSends, MaxAttempts bool
	CooldownSeconds                int
	TTLSeconds                     int
}

func (r Delivery) Applied() bool { return r.Code == Sent }
