package session

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type Proofs interface {
	VerifyLoginTOTP(context.Context, string, string, string) error
	VerifyEmail(context.Context, string, string, string) error
}

// StepUpProofs optionally verifies an account's active 2FA factor during elevated Bearer issuance.
type StepUpProofs interface {
	VerifyAccount(context.Context, string, string, string, string) error
}

// UsernameMatch is the consumer-owned structural alias for profiles.username-lookup@1.0.0.
type UsernameMatch = struct {
	AccountID string
	UID       int64
	Username  string
}

// UsernameLookup resolves a username to its owning account without importing profiles.
type UsernameLookup interface {
	ResolveByUsername(ctx context.Context, username string) (UsernameMatch, bool, error)
}

// MagicLinkResult is the consumer-owned structural alias for verification.magic-link@1.0.0.
type MagicLinkResult = struct {
	AccountID      string
	EmailLowerCase string
}

// MagicLinkVerifier atomically verifies and consumes a raw email magic-link token.
type MagicLinkVerifier interface {
	ConsumeMagicLink(ctx context.Context, rawToken string) (MagicLinkResult, bool, error)
}

// LoginAlertInput is the consumer-owned structural alias for verification.security-alert@1.0.0.
type LoginAlertInput = struct {
	RecipientEmail string
	Locale         string
	MaskedIP       string
	Region         string
	UserAgent      string
	OccurredAt     string
}

// SecurityAlerter sends best-effort anomalous login alerts over verification's mail pipeline.
type SecurityAlerter interface {
	SendLoginAlert(ctx context.Context, in LoginAlertInput) error
}

// ActiveRegionToucher updates a user's active IP region display on profiles.ip-region@1.0.0.
type ActiveRegionToucher interface {
	TouchActiveRegion(ctx context.Context, accountID, countryCode, regionName string, nowMillis int64) error
}

// ProfileCard is the consumer-owned structural alias for profiles.cards@1.0.0.
type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

// ProfileCards batch-resolves profile usernames without importing profiles.
type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

// TeamsMembership is the narrow consumer-owned interface for teams.membership@1.0.0.
type TeamsMembership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

// teamMembersLister is an optional additive extension on teams.membership@1.0.0
// matching GET /api/v1/admin/users hierarchical team filtering.
type teamMembersLister interface {
	ListTeamMemberAccountIDs(ctx context.Context, teamID string, includeDescendants bool) ([]string, error)
}

// RetentionCheckInput is the consumer-owned structural alias for retention.guard@1.
type RetentionCheckInput = struct {
	SpaceID        string
	NodeID         string
	AncestorIDs    []string
	OwnerAccountID string
	NodeCreatedAt  int64
	Operation      string
	NewTrashDays   int
	ActorIsAdmin   bool
}

// RetentionCheckResult is the consumer-owned structural alias for retention.guard@1.
type RetentionCheckResult = struct {
	Allowed       bool
	BlockedBy     string
	HoldID        string
	PolicyID      string
	CaseNumber    string
	RetainUntilAt int64
	Reason        string
}

// RetentionGuard checks ScopeAccount legal holds before destructive account lifecycle operations.
type RetentionGuard interface {
	CheckAllowed(ctx context.Context, in RetentionCheckInput) (RetentionCheckResult, error)
}

type Accounts struct {
	Clock          clock.Source
	Random         entropy.Generator
	Admission      admission.Policy
	Passwords      *credentials.Passwords
	Audit          audit.Recorder
	Store          api.CredentialStore
	Proofs         Proofs
	UsernameLookup UsernameLookup
	ProfileCards   ProfileCards
	Teams          TeamsMembership
	MagicLink      MagicLinkVerifier
	SecurityAlert  SecurityAlerter
	ActiveRegion   ActiveRegionToucher
	Enqueuer       jobs.Enqueuer
	RuntimeCfg     runtimecfg.Reader
	Retention      RetentionGuard
	LifecycleExec  api.LifecycleExecutor
}
