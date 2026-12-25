// Package api defines vendor-neutral models and structural SPI mirrors for
// enterprise identity federation (OIDC, SAML 2.0, LDAP/AD, SCIM 2.0), controlled
// external guests, and OAuth 2.0 non-human service accounts.
package api

import (
	"context"
	"errors"
)

const (
	ServiceTokenPrefix = "kr_sa_"
	SCIMTokenPrefix    = "kr_scim_"

	KindOIDC = "oidc"
	KindSAML = "saml"
	KindLDAP = "ldap"

	GuestStatusActive  = "active"
	GuestStatusExpired = "expired"
	GuestStatusRevoked = "revoked"
)

var (
	ErrNotFound         = errors.New("federation record not found")
	ErrInvalidInput     = errors.New("invalid federation input")
	ErrDisabled         = errors.New("federation feature disabled")
	ErrStateInvalid     = errors.New("invalid or expired authentication state")
	ErrUnauthorized     = errors.New("federation authentication failed")
	ErrDomainDisallowed = errors.New("guest email domain is not allowed")
	ErrConflict         = errors.New("federation record already exists")
)

type Provider struct {
	ProviderID       string
	Kind             string // "oidc" | "saml" | "ldap"
	Preset           string // "feishu" | "dingtalk" | "wecom" | "okta" | "entra_id" | "keycloak" | "google" | "custom"
	Name             string
	Enabled          bool
	IssuerURL        string
	ClientID         string
	ClientSecret     string
	Scopes           []string
	RedirectURL      string
	SAMLMetadataURL  string
	SAMLIdPCertPEM   string
	SAMLSSOURL       string
	SAMLEntityID     string
	LDAPURL          string
	LDAPBindDN       string
	LDAPBindPassword string
	LDAPBaseDN       string
	LDAPUserFilter   string
	LDAPGroupFilter  string
	LDAPUseTLS       bool
	EmailClaim       string
	NameClaim        string
	GroupsClaim      string
	DepartmentClaim  string
	RoleMapping      map[string][]string
	AutoProvision    bool
	AllowedCIDRs     []string
	CreatedAt        int64
	UpdatedAt        int64
}

type AuthState struct {
	State       string
	ProviderID  string
	Nonce       string
	RedirectTo  string
	CreatedAt   int64
	ExpiresAt   int64
}

type SCIMToken struct {
	TokenID     string
	Name        string
	TokenPrefix string
	TokenHash   string
	Enabled     bool
	LastUsedAt  *int64
	CreatedBy   string
	CreatedAt   int64
	RevokedAt   *int64
}

type SyncLog struct {
	LogID     string
	Source    string // "scim" | "ldap" | "sso"
	Action    string
	Target    string
	Status    string // "ok" | "error"
	Message   string
	CreatedAt int64
}

type GuestAccount struct {
	GuestID    string
	AccountID  string
	UID        int64
	Email      string
	Domain     string
	Nickname   string
	InvitedBy  string
	SpaceIDs   []string
	RequireMFA bool
	Status     string // "active" | "expired" | "revoked"
	ExpiresAt  int64
	CreatedAt  int64
	UpdatedAt  int64
}

type ServiceAccount struct {
	ServiceAccountID string
	Name             string
	Description      string
	ClientID         string
	SecretHash       string
	SecretPrefix     string
	Scopes           []string
	Enabled          bool
	CreatedBy        string
	LastUsedAt       *int64
	CreatedAt        int64
	RevokedAt        *int64
}

type ServiceToken struct {
	TokenID          string
	ServiceAccountID string
	TokenHash        string
	Scopes           []string
	ExpiresAt        int64
	CreatedAt        int64
	RevokedAt        *int64
}

// --- Exported structural SPI (unnamed struct alias) for site/runtimeconfig ---

type GuestScopeLookup interface {
	ResolveGuestScope(ctx context.Context, accountID string) (isGuest bool, allowedSpaceIDs []string, err error)
}

type PublicSSOProvider = struct {
	ProviderID string
	Kind       string
	Preset     string
	Name       string
}

type PublicIdentityInfo = struct {
	SSOEnabled    bool
	ForceSSOLogin bool
	LDAPEnabled   bool
	Providers     []PublicSSOProvider
}

// PublicInfoReader is exposed as federation.public-info@1 so site/runtimeconfig
// can project active SSO buttons and forceSsoLogin without importing federation.
type PublicInfoReader interface {
	GetPublicIdentityInfo(ctx context.Context) (PublicIdentityInfo, error)
}

// --- Structural mirrors of sibling leaf SPIs (zero cross-leaf Go imports) ---

type FederatedProvisionInput = struct {
	Email       string
	Username    string
	Nickname    string
	Roles       []string
	ActorID     string
	AllowCreate bool
}

type FederatedAccount = struct {
	AccountID          string
	UID                int64
	Email              string
	Roles              []string
	Created            bool
	Banned             bool
	LifecycleState     string
	MustChangePassword bool
}

type FederatedSession = struct {
	AccountID string
	UID       int64
	SessionID string
	Token     string
	ExpiresAt int64
}

type AccountsProvisioning interface {
	LookupAccountByEmail(ctx context.Context, email string) (FederatedAccount, bool, error)
	LookupAccountByID(ctx context.Context, accountID string) (FederatedAccount, bool, error)
	EnsureFederatedAccount(ctx context.Context, in FederatedProvisionInput) (FederatedAccount, error)
	IssueInteractiveSession(ctx context.Context, accountID, userAgent string) (FederatedSession, error)
	OffboardAccount(ctx context.Context, accountID, reason, actorID string) error
	ReactivateAccount(ctx context.Context, accountID, actorID string) error
}

// FederatedAccountLister optionally extends AccountsProvisioning for paginated SCIM 2.0 /Users listing.
type FederatedAccountLister interface {
	ListFederatedAccounts(ctx context.Context, startIndex, count int) ([]FederatedAccount, int64, error)
}

type ExternalTeamInput = struct {
	ExternalID  string
	Source      string
	Name        string
	Description string
	Kind        string
	ActorID     string
	Now         int64
}

type ExternalTeamSummary = struct {
	TeamID     string
	ExternalID string
	Source     string
	Name       string
	Kind       string
}

type TeamsDirectorySync interface {
	UpsertExternalTeam(ctx context.Context, in ExternalTeamInput) (teamID string, err error)
	SyncExternalMembers(ctx context.Context, teamID string, accountIDs []string, actorID string, now int64) error
	EnsureExternalMember(ctx context.Context, teamID, accountID, actorID string, now int64) error
	SyncReportingManager(ctx context.Context, accountID, managerAccountID, actorID string, now int64) error
	RemoveAccountFromSource(ctx context.Context, accountID, source string, now int64) error
}

// ExternalTeamLister optionally extends TeamsDirectorySync for paginated SCIM 2.0 /Groups listing.
type ExternalTeamLister interface {
	ListExternalTeams(ctx context.Context, source string, startIndex, count int) ([]ExternalTeamSummary, int64, error)
}

type PATRevoker interface {
	RevokeAllForAccount(ctx context.Context, accountID string) error
}

type SyncOffboardWiper interface {
	WipeAllClientsForAccount(ctx context.Context, accountID string, remoteWipe bool, now int64) error
}

type Store interface {
	UpsertProvider(ctx context.Context, p Provider) (Provider, error)
	GetProvider(ctx context.Context, providerID string) (Provider, error)
	ListProviders(ctx context.Context, enabledOnly bool) ([]Provider, error)
	DeleteProvider(ctx context.Context, providerID string) error

	SaveAuthState(ctx context.Context, st AuthState) error
	ConsumeAuthState(ctx context.Context, state string, now int64) (AuthState, error)

	CreateSCIMToken(ctx context.Context, tok SCIMToken) (SCIMToken, error)
	ListSCIMTokens(ctx context.Context) ([]SCIMToken, error)
	FindSCIMTokenByHash(ctx context.Context, hash string) (SCIMToken, bool, error)
	TouchSCIMToken(ctx context.Context, tokenID string, now int64) error
	RevokeSCIMToken(ctx context.Context, tokenID string, now int64) error

	AppendSyncLog(ctx context.Context, l SyncLog) error
	ListSyncLogs(ctx context.Context, limit int) ([]SyncLog, error)

	CreateGuest(ctx context.Context, g GuestAccount) (GuestAccount, error)
	GetGuest(ctx context.Context, guestID string) (GuestAccount, error)
	ListGuests(ctx context.Context) ([]GuestAccount, error)
	UpdateGuest(ctx context.Context, g GuestAccount) (GuestAccount, error)
	ListExpiredActiveGuests(ctx context.Context, now int64) ([]GuestAccount, error)

	CreateServiceAccount(ctx context.Context, sa ServiceAccount) (ServiceAccount, error)
	GetServiceAccount(ctx context.Context, saID string) (ServiceAccount, error)
	FindServiceAccountByClientID(ctx context.Context, clientID string) (ServiceAccount, bool, error)
	ListServiceAccounts(ctx context.Context) ([]ServiceAccount, error)
	RotateServiceAccountSecret(ctx context.Context, saID, secretHash, prefix string, now int64) error
	RevokeServiceAccount(ctx context.Context, saID string, now int64) error
	TouchServiceAccount(ctx context.Context, saID string, now int64) error

	SaveServiceToken(ctx context.Context, tok ServiceToken) error
	FindServiceTokenByHash(ctx context.Context, hash string, now int64) (ServiceToken, bool, error)
}
