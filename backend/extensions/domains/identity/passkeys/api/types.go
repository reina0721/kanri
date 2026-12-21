// Package api defines vendor-neutral models and structural SPIs for
// FIDO2 / WebAuthn Passkeys passwordless login and biometric Step-Up verification.
package api

import (
	"context"
	"errors"
)

const (
	ChallengeRegister = "register"
	ChallengeLogin    = "login"
	ChallengeStepUp   = "step_up"
)

var (
	ErrNotFound         = errors.New("passkey record not found")
	ErrDisabled         = errors.New("passkeys feature disabled")
	ErrLimitReached     = errors.New("maximum passkeys limit reached")
	ErrChallengeInvalid = errors.New("invalid or expired webauthn challenge")
	ErrVerifyFailed     = errors.New("webauthn verification failed")
)

type Credential struct {
	CredentialID    string // base64url encoded raw ID
	RawID           []byte
	AccountID       string
	Name            string
	PublicKey       []byte
	AttestationType string
	AAGUID          []byte
	SignCount       uint32
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	CreatedAt       int64
	LastUsedAt      *int64
}

type Challenge struct {
	ChallengeID string
	Kind        string
	AccountID   string
	SessionJSON []byte
	CreatedAt   int64
	ExpiresAt   int64
}

// --- Exported structural SPI for site/runtimeconfig ---

type PublicPasskeyInfo = struct {
	Enabled          bool
	UserVerification string
}

type PublicInfoReader interface {
	GetPublicPasskeyInfo(ctx context.Context) (PublicPasskeyInfo, error)
}

// --- Structural mirrors of sibling leaf SPIs ---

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

type FederatedSession = struct {
	AccountID string
	UID       int64
	SessionID string
	Token     string
	ExpiresAt int64
}

type AccountsProvisioning interface {
	LookupAccountByEmail(ctx context.Context, email string) (FederatedAccount, bool, error)
	LookupAccountByID(ctx context.Context, accountID string) (FederatedAccount, bool, error)
	IssueInteractiveSession(ctx context.Context, accountID, userAgent string) (FederatedSession, error)
}

type StepUpGrantResult = struct {
	Granted   bool
	ExpiresAt int64
	Method    string
}

type DLPStepUpGranter interface {
	IssueStepUpGrant(ctx context.Context, accountID, method string) (StepUpGrantResult, error)
}

// SessionStepUpGranter optionally extends DLPStepUpGranter to bind passkey step-up
// grants strictly to the caller's active session ID rather than a wildcard session.
type SessionStepUpGranter interface {
	IssueSessionStepUpGrant(ctx context.Context, accountID, sessionID, method string) (StepUpGrantResult, error)
}

type Store interface {
	SaveCredential(ctx context.Context, cred Credential) error
	GetCredential(ctx context.Context, credentialID string) (Credential, error)
	ListCredentialsByAccount(ctx context.Context, accountID string) ([]Credential, error)
	UpdateCredentialUsage(ctx context.Context, credentialID string, signCount uint32, lastUsedAt int64) error
	DeleteCredential(ctx context.Context, accountID, credentialID string) error

	SaveChallenge(ctx context.Context, ch Challenge) error
	ConsumeChallenge(ctx context.Context, challengeID string, now int64) (Challenge, error)
}
