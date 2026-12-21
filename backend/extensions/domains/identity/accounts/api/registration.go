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
	TeamIDs                   []string `json:"-"`
	TeamRole                  string   `json:"-"`
	Department         *string  `json:"-"`
	JobTitle           *string  `json:"-"`
	MustChangePassword *bool    `json:"-"`
	ActorID            string   `json:"-"`
	ActorIsSuperAdmin  bool     `json:"-"`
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
	RegistrationTeamRequired
	RegistrationInvalidTeam
	RegistrationInvalidRole
	RegistrationRoleEscalation
	RegistrationUsernameTaken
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
	TeamIDs     []string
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

// FederatedProvisionInput is an unnamed struct alias exposed via accounts.provisioning@1.
type FederatedProvisionInput = struct {
	Email      string
	Username   string
	Nickname   string
	Roles      []string
	ActorID    string
	AllowCreate bool
}

// FederatedAccount is an unnamed struct alias exposed via accounts.provisioning@1.
type FederatedAccount = struct {
	AccountID          string
	UID                int64
	Email              string
	Roles              []string
	Created            bool
	Banned             bool
	LifecycleState     string
	MustChangePassword bool
}

// FederatedSession is an unnamed struct alias exposed via accounts.provisioning@1.
type FederatedSession = struct {
	AccountID string
	UID       int64
	SessionID string
	Token     string
	ExpiresAt int64
}

// ProvisioningPort is the structural cross-leaf SPI (accounts.provisioning@1) used by
// identity/federation and identity/passkeys for JIT provisioning, session issuance, and offboarding.
type ProvisioningPort interface {
	LookupAccountByEmail(ctx context.Context, email string) (FederatedAccount, bool, error)
	LookupAccountByID(ctx context.Context, accountID string) (FederatedAccount, bool, error)
	EnsureFederatedAccount(ctx context.Context, in FederatedProvisionInput) (FederatedAccount, error)
	IssueInteractiveSession(ctx context.Context, accountID, userAgent string) (FederatedSession, error)
	OffboardAccount(ctx context.Context, accountID, reason, actorID string) error
	ReactivateAccount(ctx context.Context, accountID, actorID string) error
}
