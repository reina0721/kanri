package http

import (
	stdhttp "net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/locales"
)

type Guard interface {
	Optional(func(stdhttp.ResponseWriter, *stdhttp.Request, *access.Principal)) stdhttp.HandlerFunc
	RequireSession(func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc
	RequirePermission(string, func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc
}

type CookiePolicy interface {
	SetSessionForRequest(w stdhttp.ResponseWriter, r *stdhttp.Request, rawToken string, ttl time.Duration)
	ClearSessionForRequest(w stdhttp.ResponseWriter, r *stdhttp.Request)
}

type AuthSessionData struct {
	AccountID string `json:"accountId"`
	UID       int64  `json:"uid"`
	SessionID string `json:"sessionId"`
	Factor    string `json:"factor,omitempty"`
	ExpiresAt string `json:"expiresAt"`
}

type ElevatedBearerData struct {
	Token     string `json:"token"`
	SessionID string `json:"sessionId"`
	ExpiresAt string `json:"expiresAt"`
}

type AdminCreatedUserData struct {
	AccountID string   `json:"accountId"`
	UID       int64    `json:"uid"`
	Email     string   `json:"email"`
	Username  string   `json:"username"`
	Roles     []string `json:"roles"`
	TeamIDs   []string `json:"teamIds,omitempty"`
	CreatedAt string   `json:"createdAt"`
}

type SessionStatusData struct {
	Authenticated bool   `json:"authenticated"`
	AccountID     string `json:"accountId,omitempty"`
	UID           *int64 `json:"uid,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	AuthMethod    string `json:"authMethod,omitempty"`
}

type ActiveSessionData struct {
	SessionID  string  `json:"sessionId"`
	UserAgent  string  `json:"userAgent,omitempty"`
	MaskedIP   string  `json:"maskedIp,omitempty"`
	GeoCountry string  `json:"geoCountry,omitempty"`
	GeoRegion  string  `json:"geoRegion,omitempty"`
	GeoCity    string  `json:"geoCity,omitempty"`
	Trusted    bool    `json:"trusted"`
	TrustedAt  *string `json:"trustedAt,omitempty"`
	CreatedAt  string  `json:"createdAt"`
	LastSeenAt string  `json:"lastSeenAt"`
	ExpiresAt  string  `json:"expiresAt"`
	Current    bool    `json:"current"`
}

type SessionTrustData struct {
	SessionID string `json:"sessionId"`
	Trusted   bool   `json:"trusted"`
}

type RegistrationPolicyData struct {
	Mode      string `json:"mode"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type PublicQuizQuestionData struct {
	QuestionID string   `json:"questionId"`
	Prompt     string   `json:"prompt"`
	Options    []string `json:"options"`
}

type EntranceQuizData struct {
	Questions any `json:"questions"`
}

type EntranceQuizSubmitData struct {
	Passed        bool   `json:"passed"`
	Score         int    `json:"score"`
	Correct       int    `json:"correct"`
	Total         int    `json:"total"`
	QuizPassToken string `json:"quizPassToken,omitempty"`
	ExpiresAt     string `json:"expiresAt,omitempty"`
}

type DeactivationData struct {
	AccountID               string `json:"accountId"`
	UID                     int64  `json:"uid"`
	LifecycleState          string `json:"lifecycleState"`
	DeactivationRequestedAt string `json:"deactivationRequestedAt"`
	CoolingOffDays          int    `json:"coolingOffDays"`
	ScheduledDeletionAt     string `json:"scheduledDeletionAt"`
}

type MemorialData struct {
	AccountID             string  `json:"accountId"`
	UID                   int64   `json:"uid"`
	LifecycleState        string  `json:"lifecycleState"`
	MemorializedAt        *string `json:"memorializedAt,omitempty"`
	MemorialReason        string  `json:"memorialReason,omitempty"`
	MemorialCommentPolicy string  `json:"memorialCommentPolicy,omitempty"`
}

type SoftDeleteData struct {
	AccountID        string  `json:"accountId"`
	UID              int64   `json:"uid"`
	LifecycleState   string  `json:"lifecycleState"`
	DeletedAt        *string `json:"deletedAt,omitempty"`
	DeletedBy        string  `json:"deletedBy,omitempty"`
	DeleteReason     string  `json:"deleteReason,omitempty"`
	ScheduledPurgeAt *string `json:"scheduledPurgeAt,omitempty"`
}

type HardDeleteData struct {
	AccountID string `json:"accountId"`
	UID       int64  `json:"uid"`
	Purged    bool   `json:"purged"`
}

type RestrictionData struct {
	AccountID         string  `json:"accountId"`
	UID               int64   `json:"uid"`
	RestrictionState  string  `json:"restrictionState"`
	MutedUntil        *string `json:"mutedUntil,omitempty"`
	BannedUntil       *string `json:"bannedUntil,omitempty"`
	RestrictionReason string  `json:"restrictionReason,omitempty"`
	RestrictedAt      *string `json:"restrictedAt,omitempty"`
}

type UnlockAccountData struct {
	AccountID string `json:"accountId"`
	UID       int64  `json:"uid"`
	Unlocked  bool   `json:"unlocked"`
}

type AvailabilityData struct {
	Email     string `json:"email"`
	Available bool   `json:"available"`
}

type EmailUpdatedData struct {
	Email string `json:"email"`
}

type PasswordUpdatedData struct {
	Updated bool `json:"updated"`
}

type PasswordResetData struct {
	Reset bool `json:"reset"`
}

type BootstrapStatusData struct {
	Bootstrapped bool `json:"bootstrapped"`
}

type AdminPasswordResetData struct {
	AccountID          string `json:"accountId"`
	UID                int64  `json:"uid"`
	Reset              bool   `json:"reset"`
	SessionsRevoked    bool   `json:"sessionsRevoked"`
	MustChangePassword bool   `json:"mustChangePassword"`
}

type AdminChangeEmailData struct {
	AccountID       string `json:"accountId"`
	UID             int64  `json:"uid"`
	Email           string `json:"email"`
	SessionsRevoked bool   `json:"sessionsRevoked"`
}

type AdminLogoutAllData struct {
	AccountID       string `json:"accountId"`
	UID             int64  `json:"uid"`
	RevokedSessions int    `json:"revokedSessions"`
}

type BulkUserFailureData struct {
	UID     int64  `json:"uid"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type BulkUserOpData struct {
	SucceededUIDs []int64               `json:"succeededUids"`
	Failed        []BulkUserFailureData `json:"failed"`
}

type RecycleBinSummaryData struct {
	TotalSoftDeleted                  int64 `json:"totalSoftDeleted"`
	ExpiredReadyToPurge               int64 `json:"expiredReadyToPurge"`
	ExpiringWithin7Days               int64 `json:"expiringWithin7Days"`
	RetentionDays                     int   `json:"retentionDays"`
	AutoPurgeEnabled                  bool  `json:"autoPurgeEnabled"`
	AllowAdminHardDelete              bool  `json:"allowAdminHardDelete"`
	RequireSoftDeleteBeforeHardDelete bool  `json:"requireSoftDeleteBeforeHardDelete"`
	BatchPurgeMaxUsers                int   `json:"batchPurgeMaxUsers"`
}

type PurgeExpiredRecycleBinData struct {
	PurgedUIDs           []int64               `json:"purgedUids"`
	SkippedLegalHoldUIDs []int64               `json:"skippedLegalHoldUids"`
	Failed               []BulkUserFailureData `json:"failed"`
	RemainingExpired     int64                 `json:"remainingExpired"`
}

type AccountDeleteImpactData struct {
	AccountID        string                      `json:"accountId"`
	UID              int64                       `json:"uid"`
	Email            string                      `json:"email"`
	Username         string                      `json:"username,omitempty"`
	LifecycleState   string                      `json:"lifecycleState"`
	IsSuperAdmin     bool                        `json:"isSuperAdmin"`
	IsLastSuperAdmin bool                        `json:"isLastSuperAdmin"`
	LegalHoldActive  bool                        `json:"legalHoldActive"`
	LegalHoldReason  string                      `json:"legalHoldReason,omitempty"`
	ActiveSessions   int64                       `json:"activeSessions"`
	DomainCounts     map[string]map[string]int64 `json:"domainCounts"`
	Blocks           []string                    `json:"blocks"`
}

type BulkDeleteImpactData struct {
	TotalAccounts       int                       `json:"totalAccounts"`
	LegalHoldCount      int                       `json:"legalHoldCount"`
	LastSuperAdminCount int                       `json:"lastSuperAdminCount"`
	MemorializedCount   int                       `json:"memorializedCount"`
	ActiveSessions      int64                     `json:"activeSessions"`
	OwnedSpaces         int64                     `json:"ownedSpaces"`
	OwnedNodes          int64                     `json:"ownedNodes"`
	ActiveShares        int64                     `json:"activeShares"`
	TeamMemberships     int64                     `json:"teamMemberships"`
	ActivePATs          int64                     `json:"activePats"`
	SyncClients         int64                     `json:"syncClients"`
	ActiveLocks         int64                     `json:"activeLocks"`
	Items               []AccountDeleteImpactData `json:"items"`
}

func formatRFC3339Millis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func formatOptionalMillis(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := formatRFC3339Millis(*ms)
	return &s
}

func (e endpoints) writeError(w stdhttp.ResponseWriter, r *stdhttp.Request, status int, code string, params map[string]any) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(e.responder, w, r, locales.Catalog(), status, code, params)
}

func (e endpoints) writeRateLimited(w stdhttp.ResponseWriter, r *stdhttp.Request, retryAfterSeconds int) {
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteRetryAfterError(e.responder, w, r, locales.Catalog(), stdhttp.StatusTooManyRequests, retryAfterSeconds, "accounts.rate_limited", nil)
}
