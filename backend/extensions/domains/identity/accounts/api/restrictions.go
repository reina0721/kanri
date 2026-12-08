package api

import "context"

// RestrictedAccount is the narrow cross-leaf projection exposed via accounts.restrictions@1
// so identity/profiles can serve GET /api/v1/admin/users/blocked without reading user-auths directly.
type RestrictedAccount = struct {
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

// Restrictions exposes paginated queries and point lookups over muted or banned accounts.
type Restrictions interface {
	ListRestricted(ctx context.Context, state string, page, pageSize int, now int64) ([]RestrictedAccount, int64, error)
	GetRestriction(ctx context.Context, accountID string) (RestrictedAccount, bool, error)
}
