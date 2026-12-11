package api

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

// RegistrationInput and RegistrationResult belong to the registration use case.
// The HTTP owner maps the incoming and outgoing wire formats separately.
type RegistrationInput struct {
	Email, Username, VerificationCode, Password, InvitationCode, QuizPassToken, UserAgent string      `json:"-"`
	PasswordHint, Nickname                                                                *string     `json:"-"`
	SessionMeta                                                                           SessionMeta `json:"-"`
}

// BootstrapInput creates the initial super_admin account on a freshly deployed instance.
type BootstrapInput struct {
	Email, Username, Password, UserAgent string      `json:"-"`
	Nickname                             *string     `json:"-"`
	SessionMeta                          SessionMeta `json:"-"`
}

// AdminCreateUserInput allows a platform administrator to directly provision an employee account.
type AdminCreateUserInput struct {
	Email, Username, Password string   `json:"-"`
	Nickname                  *string  `json:"-"`
	Roles                     []string `json:"-"`
	ActorID                   string   `json:"-"`
}

// RegistrationState identifies the decision reached by the registration owner.
type RegistrationState uint8

const (
	RegistrationUnknown RegistrationState = iota
	AccountRegistered
	RegistrationInvalid
	RegistrationPasswordTooLong
	RegistrationPasswordPolicyFailed
	RegistrationOriginDenied
	RegistrationBusy
	InvitationCheckFailed
	InvitationUnavailable
	QuizPassUnavailable
	RegistrationEmailTaken
	RegistrationEmailCheckFailed
	HashReservationFailed
	RegistrationProofFailed
	RegistrationHashFailed
	AccountIDFailed
	SessionCredentialsFailed
	RegistrationPersistFailed
	RegistrationAlreadyBootstrapped
	RegistrationClosed
)

type RegistrationResult struct {
	State             RegistrationState
	Disposition       fault.Kind `json:"-"`
	Cause             error      `json:"-"`
	RetryAfterSeconds int        `json:"-"`
	AccountID         string
	UID               *int64
	SessionID         string
	Token             string `json:"-"`
	ExpiresAt         int64
}

type AdminCreateUserResult struct {
	State       RegistrationState
	Disposition fault.Kind `json:"-"`
	Cause       error      `json:"-"`
	AccountID   string
	UID         int64
	Email       string
	Username    string
	Roles       []string
	CreatedAt   int64
}

type AccountBootstrapStore interface {
	HasAnyAccount(context.Context) (bool, error)
}

type Registration interface {
	Register(context.Context, RegistrationInput) RegistrationResult
}

type EnterpriseProvisioning interface {
	BootstrapAdmin(context.Context, BootstrapInput) RegistrationResult
	AdminCreateUser(context.Context, AdminCreateUserInput) AdminCreateUserResult
}

type BootstrapStatusChecker interface {
	BootstrapStatus(context.Context) (bool, error)
}

// RegistrationPolicyReader is exposed as accounts.registration-policy@1 so site/runtimeconfig
// can project the current public registration mode without importing accounts.
type RegistrationPolicyReader interface {
	GetRegistrationMode(ctx context.Context) (string, error)
}
