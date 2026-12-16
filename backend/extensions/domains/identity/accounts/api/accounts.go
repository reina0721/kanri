// Package api contains the account capabilities used by the selected product units.
package api

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

type Factors interface {
	ValidEmail(string) bool
	FactorSession(context.Context, string, string) (string, string, string, string, string, int64, error)
	FactorByEmail(context.Context, string) (string, string, string, string, string, int64, error)
	BeginFactorReset(context.Context, int64, string, int64) (string, int64, bool, error)
	FinishFactorReset(context.Context, string, int64, int64) error
	EnrollEmail(context.Context, string, string, string, string, int64, int64) error
	EnrollTOTP(context.Context, string, string, int64, int64) error
	FinishTOTPLogin(context.Context, string, string, bool, int64, int64) error
	DisableFactor(context.Context, string, string, string, string, int64, int64) error
}

type Roles interface {
	SetRoles(context.Context, string, []string, int64) error
}
type SessionLock interface {
	LockSession(context.Context, string, string) (int64, func() error, error)
}

// InvitationIssuer serializes an issuer's weekly allowance on the same transaction session.
type InvitationIssuer interface {
	LockIssuer(context.Context, int64, string) (uuid string, created int64, restore func() error, err error)
}

// SessionInfo describes one active multi-device session row.
type SessionInfo struct {
	SessionID         string
	UserAgent         string
	MaskedIP          string
	GeoCountry        string
	GeoRegion         string
	GeoCity           string
	DeviceFingerprint string
	Trusted           bool
	TrustedAt         *int64
	CreatedAt         int64
	LastSeenAt        int64
	ExpiresAt         int64
}

// Credentials carries the values on which the credential compare-and-swap depends.
// The account store owns the persisted representation.
type Credentials struct {
	FactorResetPending               bool     `json:"-"`
	FactorResetKey                   string   `json:"-"`
	FactorRevision                   int64    `json:"-"`
	EnrollmentTokenHash              string   `json:"-"`
	EnrollmentExpiresAt              int64    `json:"-"`
	UUID                             string   `json:"-"`
	UID                              *int64   `json:"-"`
	Email, EmailLower, Password      string   `json:"-"`
	PasswordHint                     *string  `json:"-"`
	Token, Hint                      string   `json:"-"`
	Roles                            []string `json:"-"`
	Factor                           string   `json:"-"`
	Created, PasswordUpdated, Edited int64    `json:"-"`
	Version                          int      `json:"-"`
	RestrictionState                 string   `json:"-"`
	MutedUntil                       *int64   `json:"-"`
	BannedUntil                      *int64   `json:"-"`
	RestrictionReason                string   `json:"-"`
	RestrictedAt                     *int64   `json:"-"`
	RestrictedBy                     string   `json:"-"`
	LifecycleState                   string   `json:"-"`
	DeactivationRequestedAt          *int64   `json:"-"`
	CoolingOffDays                   int      `json:"-"`
	ScheduledDeletionAt              *int64   `json:"-"`
	MemorializedAt                   *int64   `json:"-"`
	MemorialReason                   string   `json:"-"`
	MemorialCommentPolicy            string   `json:"-"`
	DeletedAt                        *int64   `json:"-"`
	DeletedBy                        string   `json:"-"`
	DeleteReason                     string   `json:"-"`
	ScheduledPurgeAt                 *int64   `json:"-"`
	CleanupCompletedAt               *int64   `json:"-"`
	FailedLoginCount                 int      `json:"-"`
	LockedUntil                      *int64   `json:"-"`
	MustChangePassword               bool     `json:"-"`
	PasswordChangeTokenHash          string   `json:"-"`
	PasswordChangeExpiresAt          *int64   `json:"-"`
}

func (c Credentials) IsLocked(nowMillis int64) bool {
	return c.LockedUntil != nil && *c.LockedUntil > nowMillis
}

// AccountLockStore persists failed-login lockout counters and administrative unlocks.
type AccountLockStore interface {
	RecordFailedLogin(ctx context.Context, accountID string, maxAttempts int, lockDurationMs, now int64) (failedCount int, lockedUntil *int64, err error)
	ResetFailedLogins(ctx context.Context, accountID string, now int64) error
	UnlockAccountByUID(ctx context.Context, uid int64, now int64) (string, error)
}

// UIDAccountLookup resolves full credentials by numeric UID for administrative operations.
type UIDAccountLookup interface {
	ByUID(ctx context.Context, uid int64) (Credentials, error)
}

func (c Credentials) EffectiveLifecycleState() string {
	if c.LifecycleState == "" {
		return access.LifecycleActive
	}
	return c.LifecycleState
}

func (c Credentials) IsDeactivating() bool {
	return c.LifecycleState == access.LifecycleDeactivating
}

func (c Credentials) IsSoftDeleted() bool {
	return c.LifecycleState == access.LifecycleSoftDeleted
}

func (c Credentials) IsMemorialized() bool {
	return c.LifecycleState == access.LifecycleMemorialized
}

func (c Credentials) IsAnonymized() bool {
	return c.LifecycleState == access.LifecycleAnonymized
}

func (c Credentials) IsBanned(nowMillis int64) bool {
	if c.RestrictionState != "banned" && c.BannedUntil == nil {
		return false
	}
	if c.BannedUntil == nil {
		return c.RestrictionState == "banned"
	}
	return *c.BannedUntil <= 0 || *c.BannedUntil > nowMillis
}

func (c Credentials) IsMuted(nowMillis int64) bool {
	if c.RestrictionState != "muted" && c.MutedUntil == nil {
		return false
	}
	if c.MutedUntil == nil {
		return c.RestrictionState == "muted"
	}
	return *c.MutedUntil <= 0 || *c.MutedUntil > nowMillis
}

type CredentialStore interface {
	EmailExists(context.Context, string) (bool, error)
	ByEmail(context.Context, string) (Credentials, error)
	ByAccountID(context.Context, string) (Credentials, error)
	BySession(context.Context, string, string) (Credentials, error)
	NextUID(context.Context) (int64, error)
	AssignSpecificUID(context.Context, string, int64) error
	InsertAccount(context.Context, Credentials) error
	CreateSession(ctx context.Context, accountID string, uid int64, rawToken, userAgent string, now, expiresAt int64) (string, error)
	ResolveSession(ctx context.Context, rawToken string) (access.Principal, bool, error)
	ResolveSessionDirect(ctx context.Context, rawToken string) (access.Principal, bool, error)
	ListActiveSessions(ctx context.Context, accountID string, now int64) ([]SessionInfo, error)
	RevokeSession(ctx context.Context, sessionID string, now int64) error
	RevokeOwnedSession(ctx context.Context, accountID, sessionID string, now int64) (bool, error)
	RevokeAllSessions(ctx context.Context, accountID, exceptSessionID string, now int64) error
	Logout(context.Context, string, string, string, string, int64) error
	SetEmail(context.Context, Credentials, string, int64) error
	SetPassword(context.Context, Credentials, string, string, string, int64) error
	SetRestriction(ctx context.Context, uid int64, state string, until *int64, reason, actorID string, now int64) (RestrictedAccount, error)
	ClearRestriction(ctx context.Context, uid int64, actorID string, now int64) (RestrictedAccount, error)
}
