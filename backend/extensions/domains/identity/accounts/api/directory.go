package api

import "context"

// AccountSummary is the narrow cross-leaf projection exposed via accounts.directory@1
// so profiles and rbac never read user-auths directly.
// Declared as an unnamed struct alias so sibling consumers bind statically without
// importing accounts/api.
type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

// Directory provides narrow read-only account lookups for sibling domains.
type Directory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
	ByUID(ctx context.Context, uid int64) (AccountSummary, bool, error)
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
	BatchByUIDs(ctx context.Context, uids []int64) (map[int64]AccountSummary, error)
}

// AccountAdminStatus is the optional administrative status projection exposed via
// accounts.status-directory@1 so profiles can display and filter account states
// without breaking existing consumers of accounts.directory@1.
type AccountAdminStatus = struct {
	AccountID         string
	UID               int64
	Email             string
	RestrictionState  string
	MutedUntil        *int64
	BannedUntil       *int64
	RestrictionReason string
	LockedUntil       *int64
	FailedLoginCount  int
	LifecycleState    string
}

// StatusDirectory provides batch status hydration and email/status filtering for admin listings.
type StatusDirectory interface {
	BatchStatusByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountAdminStatus, error)
	MatchAccountIDs(ctx context.Context, emailQuery, status string, nowMillis int64) ([]string, error)
}
