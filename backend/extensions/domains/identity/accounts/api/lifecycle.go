package api

import "context"

const (
	RegistrationModeInviteOnly = "invite_only"
	RegistrationModeOpen       = "open"
	RegistrationModeQuizPass   = "quiz_pass"
	RegistrationModeClosed     = "closed"

	MemorialCommentsOpen          = "open"
	MemorialCommentsFollowersOnly = "followers_only"
	MemorialCommentsClosed        = "closed"
)

// AccountLifecycle is the narrow cross-leaf projection exposed via accounts.lifecycle@1.0.0.
// Declared as an unnamed struct alias so sibling leaves bind statically without
// importing accounts/api.
type AccountLifecycle = struct {
	State                 string
	MemorializedAt        int64
	MemorialCommentPolicy string
}

// Lifecycle exposes narrow read-only lifecycle and memorial-state lookups for sibling domains.
type Lifecycle interface {
	GetLifecycle(ctx context.Context, accountID string) (AccountLifecycle, bool, error)
	BatchLifecycle(ctx context.Context, accountIDs []string) (map[string]AccountLifecycle, error)
}

// SessionMeta captures non-PII client network, offline GeoIP, and device attributes for a session.
type SessionMeta struct {
	UserAgent         string
	MaskedIP          string
	IPHash            string
	GeoCountry        string
	GeoRegion         string
	GeoCity           string
	DeviceFingerprint string
}

// SessionSignal captures prior login signals used for anomalous-login detection.
type SessionSignal struct {
	DeviceFingerprint string
	GeoCountry        string
	GeoRegion         string
	Trusted           bool
}

// RegistrationPolicy describes the current registration admission mode.
type RegistrationPolicy struct {
	Mode      string
	UpdatedAt int64
	UpdatedBy string
}

// QuizQuestion represents one question in the entrance quiz bank.
type QuizQuestion struct {
	QuestionID   string
	Prompt       string
	Options      []string
	CorrectIndex int
	Active       bool
}

// DeactivationRecord describes an account's scheduled cooling-off deactivation state.
type DeactivationRecord struct {
	AccountID               string
	UID                     int64
	LifecycleState          string
	DeactivationRequestedAt int64
	CoolingOffDays          int
	ScheduledDeletionAt     int64
}

// MemorialRecord describes an account's memorialization state.
type MemorialRecord struct {
	AccountID             string
	UID                   int64
	LifecycleState        string
	MemorializedAt        *int64
	MemorialReason        string
	MemorialCommentPolicy string
}

// IdentifierLookup extends CredentialStore with numeric UID lookups.
type IdentifierLookup interface {
	ByUID(ctx context.Context, uid int64) (Credentials, error)
}

// ElevatedSessionStore verifies the current parent session in the same transaction
// that creates the elevated credential.
type ElevatedSessionStore interface {
	CreateElevatedSession(ctx context.Context, account Credentials, parentSessionID, rawToken string, meta SessionMeta, now, expiresAt int64) (string, error)
}

// SessionSecurityStore extends CredentialStore with enriched session metadata and device trust.
type SessionSecurityStore interface {
	CreateSessionWithMeta(ctx context.Context, accountID string, uid int64, rawToken string, meta SessionMeta, now, expiresAt int64) (string, error)
	ListRecentSessionSignals(ctx context.Context, accountID string, limit int) ([]SessionSignal, error)
	SetSessionTrusted(ctx context.Context, accountID, sessionID string, trusted bool, now int64) (bool, error)
}

// RegistrationPolicyStore extends CredentialStore with dynamic registration mode and entrance quiz storage.
type RegistrationPolicyStore interface {
	GetRegistrationPolicy(ctx context.Context) (RegistrationPolicy, error)
	SetRegistrationPolicy(ctx context.Context, mode, updatedBy string, now int64) (RegistrationPolicy, error)
	ListQuizQuestions(ctx context.Context, activeOnly bool) ([]QuizQuestion, error)
	ReplaceQuizQuestions(ctx context.Context, questions []QuizQuestion, updatedBy string, now int64) ([]QuizQuestion, error)
	CreateQuizPass(ctx context.Context, tokenHash string, score int, passed bool, now, expiresAt int64) error
	CheckQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error)
	ConsumeQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error)
}

// LifecycleManagerStore extends CredentialStore with deactivation cooling-off and memorialization state transitions.
type LifecycleManagerStore interface {
	RequestDeactivation(ctx context.Context, accountID string, coolingOffDays int, now, scheduledDeletionAt int64) (DeactivationRecord, error)
	CancelDeactivation(ctx context.Context, accountID string, now int64) (bool, error)
	ListDueDeactivations(ctx context.Context, now int64, limit int) ([]string, error)
	FinalizeDeactivation(ctx context.Context, accountID string, now int64) (bool, error)
	SetMemorialized(ctx context.Context, uid int64, reason, commentPolicy, actorID string, now int64) (MemorialRecord, error)
	ClearMemorialized(ctx context.Context, uid int64, actorID string, now int64) (MemorialRecord, error)
}

// SoftDeleteRecord captures the state of an admin soft-deleted or restored account.
type SoftDeleteRecord struct {
	AccountID        string
	UID              int64
	LifecycleState   string
	DeletedAt        *int64
	DeletedBy        string
	DeleteReason     string
	ScheduledPurgeAt *int64
}

// HardDeleteResult reports completion of an irreversible physical account purge.
type HardDeleteResult struct {
	AccountID string
	UID       int64
	Purged    bool
}

// AccountDeletionMeta is an unnamed struct alias returned by optional BatchDeletionMetaByAccountIDs
// so profiles can hydrate deletion metadata without altering accounts.status-directory@1.
type AccountDeletionMeta = struct {
	DeletedAt        *int64
	DeletedBy        string
	DeleteReason     string
	ScheduledPurgeAt *int64
}

// LifecycleAdminStore optionally extends CredentialStore with admin soft-delete, restore,
// physical hard-delete, super_admin counting, and retry-safe cleanup tracking.
type LifecycleAdminStore interface {
	SoftDeleteAccount(ctx context.Context, uid int64, reason, actorID string, now int64, scheduledPurgeAt *int64) (SoftDeleteRecord, error)
	RestoreSoftDeletedAccount(ctx context.Context, uid int64, actorID string, now int64) (SoftDeleteRecord, error)
	HardDeleteAccount(ctx context.Context, accountID string, uid int64) error
	ListDueSoftDeletePurges(ctx context.Context, now int64, limit int) ([]Credentials, error)
	MarkCleanupCompleted(ctx context.Context, accountID string, now int64) error
	ListPendingAnonymizationCleanup(ctx context.Context, limit int) ([]string, error)
	CountActiveSuperAdmins(ctx context.Context) (int64, error)
}

// LifecycleExecutor exposes the sealed accounts.cleanup@1 runner from domains.accounts.lifecycle-worker
// to domains.accounts.security-http for synchronous admin soft-delete and hard-delete orchestration.
type LifecycleExecutor interface {
	RunSoftDeleteHooks(ctx context.Context, accountID string) error
	RunHardDeleteHooks(ctx context.Context, accountID string) error
}
