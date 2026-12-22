// Package api exposes narrow profile contracts consumed by sibling extensions.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound      = errors.New("profile not found")
	ErrUsernameTaken = errors.New("username already taken")
)

type Names interface {
	NameAvailable(ctx context.Context, name, excludeUUID string) (bool, error)
}

type UsernameMatch = struct {
	AccountID string
	UID       int64
	Username  string
}

type UsernameLookup interface {
	ResolveByUsername(ctx context.Context, username string) (UsernameMatch, bool, error)
	BatchByUsernames(ctx context.Context, usernames []string) (map[string]UsernameMatch, error)
}

type Registration interface {
	NormalizeUsername(string) string
	Seed(ctx context.Context, uuid string, uid int64, username string, nickname *string, created int64) error
}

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

type Cards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
	BatchByUIDs(ctx context.Context, uids []int64) (map[int64]ProfileCard, error)
}

type CardInvalidator interface {
	InvalidateCard(accountID string, uid int64)
}

type UserPreferences = struct {
	Locale          string
	Timezone        string
	ThemeType       string
	ReducedMotion   bool
	DefaultViewMode string
	EditorMode      string
}

type Preferences interface {
	PreferencesByAccountID(ctx context.Context, accountID string) (UserPreferences, bool, error)
}

type ActiveRegionRecorder interface {
	TouchActiveRegion(ctx context.Context, accountID, countryCode, regionName string, nowMillis int64) error
}

type IPRegion struct {
	CountryCode string
	RegionName  string
	UpdatedAt   int64
}

type TeamBadge struct {
	TeamID string
	Slug   string
	Name   string
	Kind   string
}

type Profile struct {
	AccountID         string
	UID               int64
	Email             string
	Roles             []string
	InheritedRoles    []string
	EffectiveRoles    []string
	ManagerAccountID  string
	PrimaryTeamID     string
	Username          string
	Nickname          string
	Avatar            string
	JobTitle          string
	Department        string
	Signature         string
	IPRegion          *IPRegion
	RestrictionState  string
	MutedUntil        *int64
	BannedUntil       *int64
	RestrictionReason string
	LockedUntil       *int64
	FailedLoginCount  int
	LifecycleState    string
	DeletedAt          *int64
	DeletedBy          string
	DeleteReason       string
	ScheduledPurgeAt   *int64
	AuthenticatorType  string
	MustChangePassword bool
	LastLoginAt        *int64
	LastLoginIP        string
	ActiveSessionCount int
	Teams              []TeamBadge
	CreatedAt          int64
	UpdatedAt          int64
}

type UploadIgnoreConfig struct {
	EnabledPresets        []string          `json:"enabledPresets,omitempty"`
	GlobalPatterns        string            `json:"globalPatterns,omitempty"`
	SpacePatterns         map[string]string `json:"spacePatterns,omitempty"`
	RespectLocalGitignore *bool             `json:"respectLocalGitignore,omitempty"`
	RespectSpaceIgnore    *bool             `json:"respectSpaceIgnore,omitempty"`
	PreflightMode         string            `json:"preflightMode,omitempty"`
}

type Settings struct {
	Locale          string
	Timezone        string
	ThemeType       string
	AccentColor     string
	ReducedMotion   bool
	DefaultViewMode string
	EditorMode      string
	UploadIgnore    *UploadIgnoreConfig
	UpdatedAt       int64
}

type ProfilePatch struct {
	Username   *string
	Nickname   *string
	Avatar     *string
	JobTitle   *string
	Department *string
	Signature  *string
	EditedAt   int64
}

type AdminUsersQuery struct {
	Page            int
	PageSize        int
	UID             *int64
	Query           string
	Status          string
	TeamID          string
	IncludeSubteams bool
	Role            string
	Department      string
	SortBy          string
	SortOrder       string
	CreatedAfter      *int64
	CreatedBefore     *int64
	AllowedTeamIDs    []string
	AllowedAccountIDs []string
	ScopeRestricted   bool
}

type DirectoryQuery struct {
	Page         int
	PageSize     int
	Query        string
	IncludeEmail bool
}

type MeProvider interface {
	BuildMePayload(ctx context.Context, accountID string) (any, error)
}

type Store interface {
	GetMe(ctx context.Context, accountID string) (Profile, Settings, error)
	CountUsers(ctx context.Context) (int64, error)
	UpdateProfile(ctx context.Context, accountID string, uid int64, patch ProfilePatch) (Profile, error)
	GetSettings(ctx context.Context, accountID string) (Settings, error)
	UpdateSettings(ctx context.Context, accountID string, uid int64, fields map[string]any, now int64) (Settings, error)
	GetPublicProfile(ctx context.Context, uid int64) (Profile, error)
	SearchDirectory(ctx context.Context, q DirectoryQuery) ([]Profile, int64, error)
	AdminListUsers(ctx context.Context, q AdminUsersQuery) ([]Profile, int64, error)
	AdminUpdateProfile(ctx context.Context, uid int64, patch ProfilePatch) (Profile, error)
	TouchActiveRegion(ctx context.Context, accountID, countryCode, regionName string, nowMillis int64) error
}
