// Package api defines vendor-neutral domain models, errors, and narrow ports
// for Personal Access Tokens (domains.pats).
package api

import (
	"context"
	"errors"
)

const (
	// TokenPrefix is the mandatory prefix recognized by sessionguard for PAT authentication.
	TokenPrefix = "kr_pat_"
	// DisplayPrefixLen is the safe leading substring retained for user identification.
	DisplayPrefixLen = 12
)

var (
	ErrNotFound     = errors.New("pat not found")
	ErrLimitReached = errors.New("personal access token limit reached")
	ErrDuplicate    = errors.New("personal access token hash conflict")
	ErrClosed       = errors.New("pat resolver already closed")
)

// TokenRecord represents one persisted Personal Access Token.
// TokenHash is strictly internal for lookup/invalidation and MUST NEVER be serialized
// to user-facing HTTP responses or personal data exports.
type TokenRecord struct {
	TokenID        string
	AccountID      string
	UID            int64
	Name           string
	TokenPrefix    string
	TokenHash      string
	Scopes         []string
	ExpiresAt      int64
	LastUsedAt     *int64
	CreatedAt      int64
	RevokedAt      *int64
	LifecycleState string
	MutedUntil     *int64
	BannedUntil    *int64
}

// CreateTokenInput holds validated attributes for persisting a new PAT.
type CreateTokenInput struct {
	AccountID   string
	UID         int64
	Name        string
	TokenPrefix string
	TokenHash   string
	Scopes      []string
	ExpiresAt   int64
	MaxActive   int
	Now         int64
}

// AccountSummary structurally matches accounts.directory@1 via unnamed struct alias.
type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

// AccountDirectory structurally matches accounts.directory@1.
type AccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
	ByUID(ctx context.Context, uid int64) (AccountSummary, bool, error)
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
	BatchByUIDs(ctx context.Context, uids []int64) (map[int64]AccountSummary, error)
}

// AccountLifecycleState structurally matches accounts.lifecycle@1 via unnamed struct alias.
type AccountLifecycleState = struct {
	State                 string
	MemorializedAt        int64
	MemorialCommentPolicy string
}

// AccountLifecycle structurally matches accounts.lifecycle@1.
type AccountLifecycle interface {
	GetLifecycle(ctx context.Context, accountID string) (AccountLifecycleState, bool, error)
	BatchLifecycle(ctx context.Context, accountIDs []string) (map[string]AccountLifecycleState, error)
}

// AccountRestriction structurally matches accounts.restrictions@1 RestrictedAccount.
type AccountRestriction = struct {
	AccountID         string
	UID               int64
	Email             string
	Roles             []string
	RestrictionState  string
	MutedUntil        *int64
	BannedUntil       *int64
	RestrictionReason string
	RestrictedAt      *int64
}

// AccountRestrictions structurally matches accounts.restrictions@1 lookup.
type AccountRestrictions interface {
	GetRestriction(ctx context.Context, accountID string) (AccountRestriction, bool, error)
}

// Store defines the persistence operations owned by domains.pats.
type Store interface {
	CreateToken(ctx context.Context, in CreateTokenInput) (TokenRecord, error)
	ListByAccount(ctx context.Context, accountID string) ([]TokenRecord, error)
	FindByHash(ctx context.Context, tokenHash string) (TokenRecord, bool, error)
	RevokeToken(ctx context.Context, accountID, tokenID string, now int64) (TokenRecord, error)
	BatchUpdateLastUsed(ctx context.Context, updates map[string]int64) error
	ExportAccountData(ctx context.Context, accountID string) ([]TokenRecord, error)
	CleanupAccountData(ctx context.Context, accountID string) ([]string, error)
}

// CacheInvalidator evicts cached PAT lookup entries upon revocation or account cleanup.
type CacheInvalidator interface {
	InvalidateHash(tokenHash string)
	Purge()
}
