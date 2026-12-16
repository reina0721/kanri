// Package signin contains the account login command and its decisions.
package signin

import "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"

type Input struct {
	Email              string          `json:"-"`
	Identifier         string          `json:"-"`
	Password           string          `json:"-"`
	OTP                string          `json:"-"`
	Code               string          `json:"-"`
	UserAgent          string          `json:"-"`
	DeviceFingerprint  string          `json:"-"`
	CancelDeactivation bool            `json:"-"`
	Locale             string          `json:"-"`
	SessionMeta        api.SessionMeta `json:"-"`
}

type MagicLinkInput struct {
	Token              string          `json:"-"`
	UserAgent          string          `json:"-"`
	DeviceFingerprint  string          `json:"-"`
	CancelDeactivation bool            `json:"-"`
	Locale             string          `json:"-"`
	SessionMeta        api.SessionMeta `json:"-"`
}

type CancelDeactivationInput struct {
	Email             string          `json:"-"`
	Identifier        string          `json:"-"`
	Password          string          `json:"-"`
	UserAgent         string          `json:"-"`
	DeviceFingerprint string          `json:"-"`
	Locale            string          `json:"-"`
	SessionMeta       api.SessionMeta `json:"-"`
}

type Decision uint8

const (
	Unknown Decision = iota
	Authenticated
	InvalidInput
	PasswordTooLong
	OriginDenied
	CapacityDenied
	AccountMissing
	AccountReadFailed
	CredentialsIncomplete
	PasswordMismatch
	PasswordCheckFailed
	TOTPRequired
	TOTPFailed
	EmailCodeRequired
	EmailCodeMalformed
	EmailProofFailed
	AccountBanned
	AccountMemorialized
	AccountDeactivating
	AccountDeleted
	NotDeactivating
	MagicLinkInvalid
	MagicLinkUnavailable
	MagicLinkDisabled
	AccountLocked
	MFAEnrollmentRequired
	PasswordChangeRequired
	SessionCreateFailed
)

type Result struct {
	Decision            Decision
	Cause               error `json:"-"`
	RetryAfterSeconds   int   `json:"-"`
	BannedUntil         *int64
	LockedUntil         *int64
	ScheduledDeletionAt *int64
	Email               string
	PasswordHint        *string `json:"-"`
	Factor              string
	UID                 *int64
	AccountID           string
	SessionID           string
	Token               string `json:"-"`
	ExpiresAt           int64
}
