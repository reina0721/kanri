// Package access defines the modern session resolution and logical permission
// contracts shared across authentication and authorization boundaries.
package access

import (
	"context"
	"strings"
)

// AuthMethod identifies how the current principal authenticated.
type AuthMethod string

const (
	AuthCookie         AuthMethod = "cookie"
	AuthBearer         AuthMethod = "bearer"
	AuthPAT            AuthMethod = "pat"
	AuthServiceAccount AuthMethod = "service_account"
)

const (
	LifecycleActive       = "active"
	LifecycleDeactivating = "deactivating"
	LifecycleSoftDeleted  = "soft_deleted"
	LifecycleAnonymized   = "anonymized"
	LifecycleMemorialized = "memorialized"

	RatingAll    = "all"
	RatingTeen   = "teen"
	RatingMature = "mature"
	RatingAdult  = "adult"
)

// Principal is the authenticated identity produced by SessionResolver.
type Principal struct {
	AccountID      string
	UID            int64
	SessionID      string
	AuthMethod     AuthMethod
	MutedUntil     *int64 // UnixMilli; nil = not muted, <=0 = permanent mute, >0 = expires at timestamp
	BannedUntil    *int64 // UnixMilli; nil = not banned, <=0 = permanent ban, >0 = expires at timestamp
	LifecycleState string // "", "active", "deactivating", "soft_deleted", "anonymized", "memorialized"
	AgeVerified    bool
	IsMinor        bool
	YouthMode      bool
	ScopeList      string // space-delimited scopes for Personal Access Tokens (keeps Principal comparable)
	AllowedSpaces  string // optional space-delimited allowed space IDs for scoped PATs/MCP tokens (empty = all user-accessible spaces)
	TokenID        string // PAT identifier when AuthMethod == AuthPAT
}

// AllowedSpaceIDs returns the parsed space allowlist for a scoped token principal.
func (p Principal) AllowedSpaceIDs() []string {
	if p.AllowedSpaces == "" {
		return nil
	}
	return strings.Fields(p.AllowedSpaces)
}

// SpaceAllowed reports whether a scoped token is permitted to access spaceID.
// Session principals or tokens with an empty allowlist return true (subject to normal ACLs).
func (p Principal) SpaceAllowed(spaceID string) bool {
	if spaceID == "" || !p.IsScopedToken() || p.AllowedSpaces == "" {
		return true
	}
	for _, s := range strings.Fields(p.AllowedSpaces) {
		if s == spaceID || s == "*" {
			return true
		}
	}
	return false
}

// Scopes returns the parsed scope list for a PAT principal.
func (p Principal) Scopes() []string {
	if p.ScopeList == "" {
		return nil
	}
	return strings.Fields(p.ScopeList)
}

// IsScopedToken reports whether the principal authenticated with a scoped non-session token (PAT or OAuth2 Service Account).
func (p Principal) IsScopedToken() bool {
	return p.AuthMethod == AuthPAT || p.AuthMethod == AuthServiceAccount
}

// HasScope reports whether the principal holds scope (Cookie/Bearer session principals hold all user scopes).
func (p Principal) HasScope(scope string) bool {
	if scope == "" || !p.IsScopedToken() {
		return true
	}
	for _, s := range strings.Fields(p.ScopeList) {
		if s == scope || s == "*" {
			return true
		}
	}
	return false
}

// IsDeactivating reports whether the account is currently frozen in its cooling-off period.
func (p Principal) IsDeactivating() bool {
	return p.LifecycleState == LifecycleDeactivating
}

// IsSoftDeleted reports whether the account has been soft-deleted by an administrator.
func (p Principal) IsSoftDeleted() bool {
	return p.LifecycleState == LifecycleSoftDeleted
}

// IsMemorialized reports whether the account is permanently protected as a memorial account.
func (p Principal) IsMemorialized() bool {
	return p.LifecycleState == LifecycleMemorialized
}

// IsFrozen reports whether normal authenticated actions must be blocked due to lifecycle state.
func (p Principal) IsFrozen() bool {
	return p.LifecycleState == LifecycleDeactivating ||
		p.LifecycleState == LifecycleSoftDeleted ||
		p.LifecycleState == LifecycleAnonymized ||
		p.LifecycleState == LifecycleMemorialized
}

// ComplianceDecision describes the server-side outcome of age-rating and youth-mode access evaluation.
type ComplianceDecision struct {
	Allowed   bool
	Code      string // semantic error code suffix (e.g. "age_restricted", "youth_curfew", "youth_quota_exceeded", "youth_pool_only")
	YouthOnly bool   // true when active youth mode restricts public listings to youth-approved content
}

// ComplianceEvaluator checks age-rating access and youth-mode schedule/quota policies for a request.
type ComplianceEvaluator func(ctx context.Context, principal *Principal, contentRating string, youthApproved bool) (ComplianceDecision, error)

// IsMuted reports whether the principal is actively muted at nowMillis.
func (p Principal) IsMuted(nowMillis int64) bool {
	if p.MutedUntil == nil {
		return false
	}
	return *p.MutedUntil <= 0 || *p.MutedUntil > nowMillis
}

// IsBanned reports whether the principal is actively banned at nowMillis.
func (p Principal) IsBanned(nowMillis int64) bool {
	if p.BannedUntil == nil {
		return false
	}
	return *p.BannedUntil <= 0 || *p.BannedUntil > nowMillis
}

// SessionResolver verifies an opaque session token (cookie or Bearer) and
// returns the owning Principal. Implementations may apply bounded short-TTL L1 caching.
type SessionResolver func(ctx context.Context, rawToken string) (Principal, bool, error)

// DirectSessionResolver verifies an opaque session token directly against primary storage,
// bypassing any read-through session cache (used by RequireBearerOnly high-sensitivity routes).
type DirectSessionResolver func(ctx context.Context, rawToken string) (Principal, bool, error)

// PermissionCheck evaluates whether Principal holds a logical permission code
// (for example "admin.secrets.read"). Implementations may apply bounded short-TTL L1 caching.
type PermissionCheck func(ctx context.Context, principal Principal, permission string) (bool, error)

// DirectPermissionCheck evaluates RBAC permissions directly against primary storage,
// bypassing any read-through permission cache (used by RequireBearerOnly high-sensitivity routes).
type DirectPermissionCheck func(ctx context.Context, principal Principal, permission string) (bool, error)

// PATResolver verifies a personal access token (e.g. "kr_pat_...") and returns a scoped Principal.
type PATResolver func(ctx context.Context, rawToken string) (Principal, bool, error)

// ServiceTokenResolver verifies an OAuth 2.0 client-credentials / service-account token (e.g. "kr_sa_...")
// and returns a non-human scoped Principal.
type ServiceTokenResolver func(ctx context.Context, rawToken string) (Principal, bool, error)

// CapabilityDecision describes a fine-grained single-capability restriction outcome
// (for example restricting "danmaku", "profile_edit", "dm", "comment", or "recommend_demote").
type CapabilityDecision struct {
	Allowed   bool
	Reason    string
	ExpiresAt *int64
}

// CapabilityGuard checks whether an account has an active restriction on a single capability.
type CapabilityGuard func(ctx context.Context, accountID, capability string) (CapabilityDecision, error)

// CaptchaGuard verifies whether a high-risk action requires a human-verification token
// and validates the supplied challenge token when required.
type CaptchaGuard func(ctx context.Context, action, remotePeer, accountID, token string) (allowed bool, required bool, err error)

// LevelGuard evaluates whether an account meets the minimum community level threshold for an action.
type LevelGuard func(ctx context.Context, accountID, action string) (allowed bool, requiredLevel int, currentLevel int, err error)
