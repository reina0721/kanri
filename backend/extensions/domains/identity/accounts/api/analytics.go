package api

import (
	"context"
	"errors"
)

var (
	ErrCannotRevokeCurrentSession = errors.New("cannot revoke your own active administrative session")
	ErrSessionNotFound            = errors.New("active session not found")
)

type DailyActivityPoint struct {
	Date          string
	DAU           int64
	MAURolling30d int64
}

type ActivityAnalytics struct {
	Days                int
	TodayDAU            int64
	WAU7d               int64
	MAU30d              int64
	TotalAccounts       int64
	ActiveSessionsCount int64
	Series              []DailyActivityPoint
}

type SecurityDailyMetric struct {
	Date              string
	LoginSuccesses    int64
	LoginFailures     int64
	LockoutsTriggered int64
}

type SecurityPosture struct {
	Days                 int
	TotalAccounts        int64
	MFAEnabledCount      int64
	MFATOTPCount         int64
	MFAEmailCount        int64
	MFACoveragePercent   float64
	CurrentlyLockedCount int64
	ActiveSessionsCount  int64
	DailyMetrics         []SecurityDailyMetric
}

type OrgSessionInfo struct {
	SessionID  string
	AccountID  string
	UID        int64
	Email      string
	UserAgent  string
	MaskedIP   string
	GeoCountry string
	GeoRegion  string
	GeoCity    string
	Trusted    bool
	TrustedAt  *int64
	CreatedAt  int64
	LastSeenAt int64
	ExpiresAt  int64
}

type OrgSessionFilter struct {
	AccountID  string
	UID        int64
	EmailQuery string
	GeoCountry string
	Trusted    *bool
	Page       int
	PageSize   int
}

type OrgSessionList struct {
	Items []OrgSessionInfo
	Total int64
}

type BulkRevokeSessionsInput struct {
	SessionIDs        []string
	AccountIDs        []string
	InactiveBeforeMs  int64
	ExcludeSessionID  string
	Now               int64
}

type BulkRevokeSessionsResult struct {
	RevokedCount int64
}

// SecurityDashboardSummary is an unnamed struct alias for zero-import cross-leaf dashboard enrichment.
type SecurityDashboardSummary = struct {
	MFACoveragePercent   float64
	ActiveSessionsCount  int64
	CurrentlyLockedCount int64
}

// SecuritySummaryProvider is exposed as accounts.security-summary@1 for cluster admin dashboard enrichment.
type SecuritySummaryProvider interface {
	DashboardSecuritySummary(ctx context.Context) (SecurityDashboardSummary, error)
}

// AnalyticsGovernanceStore is an optional extension implemented by accounts/internal/store.Store.
type AnalyticsGovernanceStore interface {
	RecordSecurityMetric(ctx context.Context, field string, now int64)
	GetActivityAnalytics(ctx context.Context, days int, now int64) (ActivityAnalytics, error)
	GetSecurityPosture(ctx context.Context, days int, now int64) (SecurityPosture, error)
	ListOrgSessions(ctx context.Context, filter OrgSessionFilter, now int64) (OrgSessionList, error)
	AdminRevokeSession(ctx context.Context, sessionID, actorSessionID string, now int64) (string, error)
	AdminBulkRevokeSessions(ctx context.Context, in BulkRevokeSessionsInput) (BulkRevokeSessionsResult, error)
}

// BulkRestrictionInput carries parameters for administrative bulk user ban/unban/mute/unmute.
type BulkRestrictionInput struct {
	UIDs      []int64
	Action    string // "ban" | "unban" | "mute" | "unmute"
	Reason    string
	ExpiresAt *int64
}

// BulkUserFailure records a single UID that failed during a bulk administrative user operation.
type BulkUserFailure struct {
	UID     int64
	Code    string
	Message string
}

// BulkUserOpResult reports per-UID successes and failures for bulk administrative user operations.
type BulkUserOpResult struct {
	SucceededUIDs []int64
	Failed        []BulkUserFailure
}

// AdminUserExportFilter scopes administrative CSV export of employee accounts.
type AdminUserExportFilter struct {
	Status          string
	Query           string
	Role            string
	Department      string
	TeamID          string
	IncludeSubteams bool
	CreatedAfter    *int64
	AccountIDs      []string
	Limit           int
}

// AdminUserExportRow represents one exported account row in administrative CSV exports.
type AdminUserExportRow struct {
	UID               int64
	AccountID         string
	Username          string
	Nickname          string
	Email             string
	Department        string
	JobTitle          string
	Roles             []string
	Status            string
	RestrictionState  string
	MFAEnabled        bool
	AuthenticatorType string
	CreatedAt         int64
	DeletedAt         *int64
	ScheduledPurgeAt  *int64
	LastLoginAt       int64
}

// AdminUserExportStore is an optional store extension for bounded administrative CSV export and compliance posture rows.
type AdminUserExportStore interface {
	ExportAccounts(ctx context.Context, status string, limit int, now int64) ([]AdminUserExportRow, error)
	ListLockedAccounts(ctx context.Context, now int64, limit int) ([]Credentials, error)
}
