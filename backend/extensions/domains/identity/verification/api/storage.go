package api

import (
	"context"
	"time"
)

type FactorAccount struct {
	Revision   int64
	UUID       string
	Email      string
	EmailLower string
	Type       string
	Password   string
}
type TOTPDevice struct {
	Revision     int64
	ID           string
	UUID         string
	Enabled      bool
	Secret       string
	OTPAuth      string
	Backups      []string
	Recovery     string
	Created      int64
	LastUsedStep int64
}
type EmailChallenge struct {
	DeliveryID string

	AccountID string

	Revision    int64
	Recipient   string
	ID          string
	Code        string
	Created     int64
	LastAttempt *int64
	Sends       int
	Attempts    int
	Used        bool
}

// VerifiedTOTP identifies the claimed device and single-use proof the caller checked.
type VerifiedTOTP struct {
	Device      TOTPDevice
	BackupHash  string
	Recovery    bool
	MatchedStep int64
}
type EmailReservationInput struct {
	AccountID string

	Revision                           int64
	Bound                              bool
	Owner, Email, Purpose, Actor, Code string
}

type DeliveryReservation struct {
	ID      string
	Restore func(context.Context) (bool, error)
	Finish  func(context.Context, string) error
	Resolve func(context.Context, string, bool, error) error
}

type FactorRepository interface {
	AccountByEmail(context.Context, string) (FactorAccount, error)
	Session(context.Context, string, string) (FactorAccount, error)
	ClaimTOTP(context.Context, string, string, time.Time, int, time.Duration) (TOTPDevice, error)
	ClaimEmail(context.Context, bool, string, string, time.Time, int, time.Duration) (EmailChallenge, error)
	ConsumeEmail(context.Context, bool, EmailChallenge) error
	ResetTOTP(context.Context, VerifiedTOTP, int64) error
	CompleteTOTPLogin(context.Context, FactorAccount, string, VerifiedTOTP, func() time.Time) error
}
type DeviceRepository interface {
	ResetEmployee(context.Context, int64, string, int64) error
	AccountByEmail(context.Context, string) (FactorAccount, error)
	Session(context.Context, string, string) (FactorAccount, error)
	EnabledTOTP(context.Context, string) (TOTPDevice, error)
	HasEnabledTOTP(context.Context, string) (bool, error)
	SavePendingTOTP(context.Context, string, string, string, int64, int64) error
	ConfirmEmail(context.Context, FactorAccount, string, EmailChallenge, int64) error
	ConfirmTOTP(context.Context, string, string, TOTPDevice, []string, string, int64) error
	DisableTOTP(context.Context, FactorAccount, string, VerifiedTOTP, func() time.Time) error
	DisableEmail(context.Context, FactorAccount, string, EmailChallenge, func() time.Time) error
}
type EmailRepository interface {
	AccountByEmail(context.Context, string) (FactorAccount, error)
	ValidEmail(string) bool
	Session(context.Context, string, string) (FactorAccount, error)
	ReserveEmail(context.Context, EmailReservationInput, func() time.Time, func(EmailChallenge, time.Time) (int, int, bool)) (func(context.Context) error, error)
}
type DeliveryRepository interface {
	ReserveCommitted(context.Context, EmailReservationInput, func() time.Time, func(EmailChallenge, time.Time) (int, int, bool)) (*DeliveryReservation, error)
}
type FactorStorage interface {
	FactorRepository
	DeviceRepository
	EmailRepository
}

type Receipt struct {
	ID          string
	Kind        string
	Outcome     string
	Restoration string
	ReservedAt  time.Time
	Revision    int64
}

type ReceiptReview interface {
	Pending(context.Context, time.Time, string) ([]Receipt, error)
	Acknowledge(context.Context, string, time.Time, int64) (bool, error)
}
type DeliveryStorage interface {
	DeliveryRepository
	Prepare(context.Context) error
}
