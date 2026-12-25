package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
)

const (
	OwnerID                = "domains.federation"
	ColProviders           = "federation_providers"
	ColAuthStates          = "federation_auth_states"
	ColSCIMTokens          = "federation_scim_tokens"
	ColSyncLogs            = "federation_sync_logs"
	ColGuests              = "federation_guests"
	ColServiceAccounts     = "federation_service_accounts"
	ColServiceTokens       = "federation_service_tokens"
)

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ColProviders,
			Indexes: []datastore.IndexSpec{
				{Name: "providerId_unique", Keys: []datastore.IndexKey{{Field: "providerId"}}, Unique: true},
			},
		},
		{
			Collection: ColAuthStates,
			Indexes: []datastore.IndexSpec{
				{Name: "state_unique", Keys: []datastore.IndexKey{{Field: "state"}}, Unique: true},
				{Name: "expire_ttl", Keys: []datastore.IndexKey{{Field: "expireDate"}}, TTL: true, ExpireAfter: 0},
			},
		},
		{
			Collection: ColSCIMTokens,
			Indexes: []datastore.IndexSpec{
				{Name: "tokenId_unique", Keys: []datastore.IndexKey{{Field: "tokenId"}}, Unique: true},
				{Name: "tokenHash_unique", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
			},
		},
		{
			Collection: ColSyncLogs,
			Indexes: []datastore.IndexSpec{
				{Name: "created_desc", Keys: []datastore.IndexKey{{Field: "createdAt", Desc: true}}},
			},
		},
		{
			Collection: ColGuests,
			Indexes: []datastore.IndexSpec{
				{Name: "guestId_unique", Keys: []datastore.IndexKey{{Field: "guestId"}}, Unique: true},
				{Name: "email_idx", Keys: []datastore.IndexKey{{Field: "email"}}},
			},
		},
		{
			Collection: ColServiceAccounts,
			Indexes: []datastore.IndexSpec{
				{Name: "saId_unique", Keys: []datastore.IndexKey{{Field: "serviceAccountId"}}, Unique: true},
				{Name: "clientId_unique", Keys: []datastore.IndexKey{{Field: "clientId"}}, Unique: true},
			},
		},
		{
			Collection: ColServiceTokens,
			Indexes: []datastore.IndexSpec{
				{Name: "tokenHash_unique", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
				{Name: "expire_ttl", Keys: []datastore.IndexKey{{Field: "expireDate"}}, TTL: true, ExpireAfter: 0},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ColProviders, ColAuthStates, ColSCIMTokens, ColSyncLogs, ColGuests, ColServiceAccounts, ColServiceTokens},
		Order:       45,
	}.WithSchemas(Schemas(), nil)
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

type providerDoc struct {
	ProviderID       string              `ds:"providerId"`
	Kind             string              `ds:"kind"`
	Preset           string              `ds:"preset"`
	Name             string              `ds:"name"`
	Enabled          bool                `ds:"enabled"`
	IssuerURL        string              `ds:"issuerUrl,omitempty"`
	ClientID         string              `ds:"clientId,omitempty"`
	ClientSecret     string              `ds:"clientSecret,omitempty"`
	Scopes           []string            `ds:"scopes,omitempty"`
	RedirectURL      string              `ds:"redirectUrl,omitempty"`
	SAMLMetadataURL  string              `ds:"samlMetadataUrl,omitempty"`
	SAMLIdPCertPEM   string              `ds:"samlIdpCertPem,omitempty"`
	SAMLSSOURL       string              `ds:"samlSsoUrl,omitempty"`
	SAMLEntityID     string              `ds:"samlEntityId,omitempty"`
	LDAPURL          string              `ds:"ldapUrl,omitempty"`
	LDAPBindDN       string              `ds:"ldapBindDn,omitempty"`
	LDAPBindPassword string              `ds:"ldapBindPassword,omitempty"`
	LDAPBaseDN       string              `ds:"ldapBaseDn,omitempty"`
	LDAPUserFilter   string              `ds:"ldapUserFilter,omitempty"`
	LDAPGroupFilter  string              `ds:"ldapGroupFilter,omitempty"`
	LDAPUseTLS       bool                `ds:"ldapUseTls,omitempty"`
	EmailClaim       string              `ds:"emailClaim,omitempty"`
	NameClaim        string              `ds:"nameClaim,omitempty"`
	GroupsClaim      string              `ds:"groupsClaim,omitempty"`
	DepartmentClaim  string              `ds:"departmentClaim,omitempty"`
	RoleMapping      map[string][]string `ds:"roleMapping,omitempty"`
	AutoProvision    bool                `ds:"autoProvision"`
	AllowedCIDRs     []string            `ds:"allowedCidrs,omitempty"`
	CreatedAt        int64               `ds:"createdAt"`
	UpdatedAt        int64               `ds:"updatedAt"`
}

type authStateDoc struct {
	State      string    `ds:"state"`
	ProviderID string    `ds:"providerId"`
	Nonce      string    `ds:"nonce"`
	RedirectTo string    `ds:"redirectTo,omitempty"`
	CreatedAt  int64     `ds:"createdAt"`
	ExpiresAt  int64     `ds:"expiresAt"`
	ExpireDate time.Time `ds:"expireDate"`
}

type scimTokenDoc struct {
	TokenID     string `ds:"tokenId"`
	Name        string `ds:"name"`
	TokenPrefix string `ds:"tokenPrefix"`
	TokenHash   string `ds:"tokenHash"`
	Enabled     bool   `ds:"enabled"`
	LastUsedAt  *int64 `ds:"lastUsedAt,omitempty"`
	CreatedBy   string `ds:"createdBy"`
	CreatedAt   int64  `ds:"createdAt"`
	RevokedAt   *int64 `ds:"revokedAt,omitempty"`
}

type syncLogDoc struct {
	LogID     string `ds:"logId"`
	Source    string `ds:"source"`
	Action    string `ds:"action"`
	Target    string `ds:"target"`
	Status    string `ds:"status"`
	Message   string `ds:"message"`
	CreatedAt int64  `ds:"createdAt"`
}

type guestDoc struct {
	GuestID    string   `ds:"guestId"`
	AccountID  string   `ds:"accountId"`
	UID        int64    `ds:"uid"`
	Email      string   `ds:"email"`
	Domain     string   `ds:"domain"`
	Nickname   string   `ds:"nickname,omitempty"`
	InvitedBy  string   `ds:"invitedBy"`
	SpaceIDs   []string `ds:"spaceIds,omitempty"`
	RequireMFA bool     `ds:"requireMfa"`
	Status     string   `ds:"status"`
	ExpiresAt  int64    `ds:"expiresAt"`
	CreatedAt  int64    `ds:"createdAt"`
	UpdatedAt  int64    `ds:"updatedAt"`
}

type serviceAccountDoc struct {
	ServiceAccountID string   `ds:"serviceAccountId"`
	Name             string   `ds:"name"`
	Description      string   `ds:"description,omitempty"`
	ClientID         string   `ds:"clientId"`
	SecretHash       string   `ds:"secretHash"`
	SecretPrefix     string   `ds:"secretPrefix"`
	Scopes           []string `ds:"scopes"`
	Enabled          bool     `ds:"enabled"`
	CreatedBy        string   `ds:"createdBy"`
	LastUsedAt       *int64   `ds:"lastUsedAt,omitempty"`
	CreatedAt        int64    `ds:"createdAt"`
	RevokedAt        *int64   `ds:"revokedAt,omitempty"`
}

type serviceTokenDoc struct {
	TokenID          string    `ds:"tokenId"`
	ServiceAccountID string    `ds:"serviceAccountId"`
	TokenHash        string    `ds:"tokenHash"`
	Scopes           []string  `ds:"scopes"`
	ExpiresAt        int64     `ds:"expiresAt"`
	ExpireDate       time.Time `ds:"expireDate"`
	CreatedAt        int64     `ds:"createdAt"`
	RevokedAt        *int64    `ds:"revokedAt,omitempty"`
}

type Store struct {
	handle datastore.Handle
	cipher secrets.EnvelopeCipher
}

func New(handle datastore.Handle) *Store {
	return &Store{handle: handle}
}

func NewWithCipher(handle datastore.Handle, cipher secrets.EnvelopeCipher) *Store {
	return &Store{handle: handle, cipher: cipher}
}

func providerSecretAAD(providerID, field string) []byte {
	return []byte("federation:provider:" + providerID + ":" + field)
}

func (s *Store) sealSecret(providerID, field, raw string) (string, error) {
	if raw == "" || s == nil || s.cipher == nil || !s.cipher.Enabled() {
		return raw, nil
	}
	if strings.HasPrefix(raw, secrets.EnvelopePrefix) {
		return raw, nil
	}
	return s.cipher.Encrypt([]byte(raw), providerSecretAAD(providerID, field))
}

func (s *Store) openSecret(providerID, field, stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, secrets.EnvelopePrefix) {
		// Transparently return legacy plaintext values when not envelope-encrypted.
		return stored, nil
	}
	if s == nil || s.cipher == nil || !s.cipher.Enabled() {
		return "", secrets.ErrCipherDisabled
	}
	plain, err := s.cipher.Decrypt(stored, providerSecretAAD(providerID, field))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (s *Store) openProviderDoc(doc providerDoc) (api.Provider, error) {
	p := api.Provider(doc)
	var err error
	if p.ClientSecret, err = s.openSecret(p.ProviderID, "clientSecret", p.ClientSecret); err != nil {
		return api.Provider{}, err
	}
	if p.LDAPBindPassword, err = s.openSecret(p.ProviderID, "ldapBindPassword", p.LDAPBindPassword); err != nil {
		return api.Provider{}, err
	}
	return p, nil
}

func (s *Store) ds(ctx context.Context) (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, errors.New("federation datastore unavailable")
	}
	return s.handle.Store()
}

// RevokeAccountGuests marks all external guest bindings for accountID as revoked.
func (s *Store) RevokeAccountGuests(ctx context.Context, accountID string, now int64) error {
	if accountID == "" {
		return nil
	}
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	_, err = st.Collection(ColGuests).UpdateMany(
		ctx,
		datastore.Eq("accountId", accountID),
		datastore.NewUpdate().Set("status", "revoked").Set("updatedAt", now),
	)
	return err
}

// PurgeAccountGuests physically removes all external guest records bound to accountID.
func (s *Store) PurgeAccountGuests(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	_, err = st.Collection(ColGuests).DeleteMany(ctx, datastore.Eq("accountId", accountID))
	return err
}

func (s *Store) UpsertProvider(ctx context.Context, p api.Provider) (api.Provider, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.Provider{}, err
	}
	if strings.TrimSpace(p.ProviderID) == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return api.Provider{}, err
		}
		p.ProviderID = id.String()
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = time.Now().UnixMilli()
	}
	if p.UpdatedAt == 0 {
		p.UpdatedAt = p.CreatedAt
	}
	doc := providerDoc(p)
	col := st.Collection(ColProviders)
	existing, err := datastore.FindAll[providerDoc](ctx, col, datastore.Eq("providerId", p.ProviderID), datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.Provider{}, err
	}
	if len(existing) > 0 {
		doc.CreatedAt = existing[0].CreatedAt
		// Preserve existing secrets when caller submits blank secret field on update.
		if doc.ClientSecret == "" {
			doc.ClientSecret = existing[0].ClientSecret
		}
		if doc.LDAPBindPassword == "" {
			doc.LDAPBindPassword = existing[0].LDAPBindPassword
		}
	}
	if doc.ClientSecret, err = s.sealSecret(doc.ProviderID, "clientSecret", doc.ClientSecret); err != nil {
		return api.Provider{}, err
	}
	if doc.LDAPBindPassword, err = s.sealSecret(doc.ProviderID, "ldapBindPassword", doc.LDAPBindPassword); err != nil {
		return api.Provider{}, err
	}
	if _, err := col.Replace(ctx, datastore.Eq("providerId", doc.ProviderID), doc, datastore.WithUpsert(true)); err != nil {
		return api.Provider{}, err
	}
	return s.openProviderDoc(doc)
}

func (s *Store) GetProvider(ctx context.Context, providerID string) (api.Provider, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.Provider{}, err
	}
	rows, err := datastore.FindAll[providerDoc](ctx, st.Collection(ColProviders), datastore.Eq("providerId", strings.TrimSpace(providerID)), datastore.WithLimit(1))
	if err != nil {
		return api.Provider{}, err
	}
	if len(rows) == 0 {
		return api.Provider{}, api.ErrNotFound
	}
	return s.openProviderDoc(rows[0])
}

func (s *Store) ListProviders(ctx context.Context, enabledOnly bool) ([]api.Provider, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	var filter datastore.Filter
	if enabledOnly {
		filter = datastore.Eq("enabled", true)
	}
	rows, err := datastore.FindAll[providerDoc](ctx, st.Collection(ColProviders), filter, datastore.WithSort(datastore.SortKey{Field: "createdAt"}))
	if err != nil {
		return nil, err
	}
	out := make([]api.Provider, 0, len(rows))
	for _, r := range rows {
		p, oerr := s.openProviderDoc(r)
		if oerr != nil {
			return nil, oerr
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) DeleteProvider(ctx context.Context, providerID string) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	n, err := st.Collection(ColProviders).DeleteOne(ctx, datastore.Eq("providerId", strings.TrimSpace(providerID)))
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) SaveAuthState(ctx context.Context, ast api.AuthState) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	return st.Collection(ColAuthStates).Insert(ctx, authStateDoc{
		State:      ast.State,
		ProviderID: ast.ProviderID,
		Nonce:      ast.Nonce,
		RedirectTo: ast.RedirectTo,
		CreatedAt:  ast.CreatedAt,
		ExpiresAt:  ast.ExpiresAt,
		ExpireDate: time.UnixMilli(ast.ExpiresAt).UTC(),
	})
}

func (s *Store) ConsumeAuthState(ctx context.Context, state string, now int64) (api.AuthState, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.AuthState{}, err
	}
	col := st.Collection(ColAuthStates)
	rows, err := datastore.FindAll[authStateDoc](ctx, col, datastore.Eq("state", strings.TrimSpace(state)), datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.AuthState{}, err
	}
	if len(rows) == 0 {
		return api.AuthState{}, api.ErrStateInvalid
	}
	// Atomically delete so state can NEVER be replayed!
	deleted, err := col.DeleteOne(ctx, datastore.Eq("state", strings.TrimSpace(state)))
	if err != nil || deleted == 0 {
		return api.AuthState{}, api.ErrStateInvalid
	}
	doc := rows[0]
	if doc.ExpiresAt <= now {
		return api.AuthState{}, api.ErrStateInvalid
	}
	return api.AuthState{
		State:      doc.State,
		ProviderID: doc.ProviderID,
		Nonce:      doc.Nonce,
		RedirectTo: doc.RedirectTo,
		CreatedAt:  doc.CreatedAt,
		ExpiresAt:  doc.ExpiresAt,
	}, nil
}

func (s *Store) CreateSCIMToken(ctx context.Context, tok api.SCIMToken) (api.SCIMToken, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.SCIMToken{}, err
	}
	if tok.TokenID == "" {
		id, _ := uuid.NewV7()
		tok.TokenID = id.String()
	}
	if err := st.Collection(ColSCIMTokens).Insert(ctx, scimTokenDoc(tok)); err != nil {
		return api.SCIMToken{}, err
	}
	return tok, nil
}

func (s *Store) ListSCIMTokens(ctx context.Context) ([]api.SCIMToken, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[scimTokenDoc](ctx, st.Collection(ColSCIMTokens), datastore.Filter{}, datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}))
	if err != nil {
		return nil, err
	}
	out := make([]api.SCIMToken, len(rows))
	for i, r := range rows {
		out[i] = api.SCIMToken(r)
	}
	return out, nil
}

func (s *Store) FindSCIMTokenByHash(ctx context.Context, hash string) (api.SCIMToken, bool, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.SCIMToken{}, false, err
	}
	rows, err := datastore.FindAll[scimTokenDoc](ctx, st.Collection(ColSCIMTokens),
		datastore.And(datastore.Eq("tokenHash", hash), datastore.Eq("enabled", true), datastore.Eq("revokedAt", nil)),
		datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.SCIMToken{}, false, err
	}
	if len(rows) == 0 {
		return api.SCIMToken{}, false, nil
	}
	return api.SCIMToken(rows[0]), true, nil
}

func (s *Store) TouchSCIMToken(ctx context.Context, tokenID string, now int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	_, err = st.Collection(ColSCIMTokens).UpdateOne(ctx, datastore.Eq("tokenId", tokenID), datastore.NewUpdate().Set("lastUsedAt", now))
	return err
}

func (s *Store) RevokeSCIMToken(ctx context.Context, tokenID string, now int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	matched, err := st.Collection(ColSCIMTokens).UpdateOne(ctx, datastore.Eq("tokenId", strings.TrimSpace(tokenID)), datastore.NewUpdate().Set("enabled", false).Set("revokedAt", now))
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) AppendSyncLog(ctx context.Context, l api.SyncLog) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	if l.LogID == "" {
		id, _ := uuid.NewV7()
		l.LogID = id.String()
	}
	return st.Collection(ColSyncLogs).Insert(ctx, syncLogDoc(l))
}

func (s *Store) ListSyncLogs(ctx context.Context, limit int) ([]api.SyncLog, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := datastore.FindAll[syncLogDoc](ctx, st.Collection(ColSyncLogs), datastore.Filter{},
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}), datastore.WithLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	out := make([]api.SyncLog, len(rows))
	for i, r := range rows {
		out[i] = api.SyncLog(r)
	}
	return out, nil
}

func (s *Store) CreateGuest(ctx context.Context, g api.GuestAccount) (api.GuestAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.GuestAccount{}, err
	}
	if g.GuestID == "" {
		id, _ := uuid.NewV7()
		g.GuestID = id.String()
	}
	if err := st.Collection(ColGuests).Insert(ctx, guestDoc(g)); err != nil {
		return api.GuestAccount{}, err
	}
	return g, nil
}

func (s *Store) GetGuest(ctx context.Context, guestID string) (api.GuestAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.GuestAccount{}, err
	}
	rows, err := datastore.FindAll[guestDoc](ctx, st.Collection(ColGuests), datastore.Eq("guestId", strings.TrimSpace(guestID)), datastore.WithLimit(1))
	if err != nil {
		return api.GuestAccount{}, err
	}
	if len(rows) == 0 {
		return api.GuestAccount{}, api.ErrNotFound
	}
	return api.GuestAccount(rows[0]), nil
}

// ResolveGuestScope checks whether accountID belongs to an external guest account and returns
// its active allowed space ceiling so access/acl blocks PrincipalAllUsers and enforces allowlisting.
func (s *Store) ResolveGuestScope(ctx context.Context, accountID string) (bool, []string, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false, nil, nil
	}
	st, err := s.ds(ctx)
	if err != nil {
		return false, nil, err
	}
	rows, err := datastore.FindAll[guestDoc](ctx, st.Collection(ColGuests), datastore.Eq("accountId", accountID), datastore.WithLimit(1))
	if err != nil {
		return false, nil, err
	}
	if len(rows) == 0 {
		return false, nil, nil
	}
	g := rows[0]
	if !strings.EqualFold(strings.TrimSpace(g.Status), "active") {
		return true, nil, nil
	}
	if g.ExpiresAt > 0 && g.ExpiresAt <= time.Now().UTC().UnixMilli() {
		return true, nil, nil
	}
	out := make([]string, 0, len(g.SpaceIDs))
	for _, sid := range g.SpaceIDs {
		if trimmed := strings.TrimSpace(sid); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return true, out, nil
}

func (s *Store) ListGuests(ctx context.Context) ([]api.GuestAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[guestDoc](ctx, st.Collection(ColGuests), datastore.Filter{}, datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}))
	if err != nil {
		return nil, err
	}
	out := make([]api.GuestAccount, len(rows))
	for i, r := range rows {
		out[i] = api.GuestAccount(r)
	}
	return out, nil
}

func (s *Store) UpdateGuest(ctx context.Context, g api.GuestAccount) (api.GuestAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.GuestAccount{}, err
	}
	matched, err := st.Collection(ColGuests).UpdateOne(ctx, datastore.Eq("guestId", g.GuestID),
		datastore.NewUpdate().Set("status", g.Status).Set("expiresAt", g.ExpiresAt).Set("spaceIds", g.SpaceIDs).Set("requireMfa", g.RequireMFA).Set("updatedAt", g.UpdatedAt))
	if err != nil {
		return api.GuestAccount{}, err
	}
	if matched == 0 {
		return api.GuestAccount{}, api.ErrNotFound
	}
	return g, nil
}

func (s *Store) ListExpiredActiveGuests(ctx context.Context, now int64) ([]api.GuestAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[guestDoc](ctx, st.Collection(ColGuests),
		datastore.And(datastore.Eq("status", api.GuestStatusActive), datastore.Lte("expiresAt", now)))
	if err != nil {
		return nil, err
	}
	out := make([]api.GuestAccount, len(rows))
	for i, r := range rows {
		out[i] = api.GuestAccount(r)
	}
	return out, nil
}

func (s *Store) CreateServiceAccount(ctx context.Context, sa api.ServiceAccount) (api.ServiceAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.ServiceAccount{}, err
	}
	if sa.ServiceAccountID == "" {
		id, _ := uuid.NewV7()
		sa.ServiceAccountID = id.String()
	}
	if err := st.Collection(ColServiceAccounts).Insert(ctx, serviceAccountDoc(sa)); err != nil {
		return api.ServiceAccount{}, err
	}
	return sa, nil
}

func (s *Store) GetServiceAccount(ctx context.Context, saID string) (api.ServiceAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.ServiceAccount{}, err
	}
	rows, err := datastore.FindAll[serviceAccountDoc](ctx, st.Collection(ColServiceAccounts), datastore.Eq("serviceAccountId", strings.TrimSpace(saID)), datastore.WithLimit(1))
	if err != nil {
		return api.ServiceAccount{}, err
	}
	if len(rows) == 0 {
		return api.ServiceAccount{}, api.ErrNotFound
	}
	return api.ServiceAccount(rows[0]), nil
}

func (s *Store) FindServiceAccountByClientID(ctx context.Context, clientID string) (api.ServiceAccount, bool, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.ServiceAccount{}, false, err
	}
	rows, err := datastore.FindAll[serviceAccountDoc](ctx, st.Collection(ColServiceAccounts),
		datastore.And(datastore.Eq("clientId", strings.TrimSpace(clientID)), datastore.Eq("enabled", true), datastore.Eq("revokedAt", nil)),
		datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.ServiceAccount{}, false, err
	}
	if len(rows) == 0 {
		return api.ServiceAccount{}, false, nil
	}
	return api.ServiceAccount(rows[0]), true, nil
}

func (s *Store) ListServiceAccounts(ctx context.Context) ([]api.ServiceAccount, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[serviceAccountDoc](ctx, st.Collection(ColServiceAccounts), datastore.Filter{}, datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}))
	if err != nil {
		return nil, err
	}
	out := make([]api.ServiceAccount, len(rows))
	for i, r := range rows {
		out[i] = api.ServiceAccount(r)
	}
	return out, nil
}

func (s *Store) RotateServiceAccountSecret(ctx context.Context, saID, secretHash, prefix string, now int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	matched, err := st.Collection(ColServiceAccounts).UpdateOne(ctx, datastore.Eq("serviceAccountId", saID),
		datastore.NewUpdate().Set("secretHash", secretHash).Set("secretPrefix", prefix))
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	_, _ = st.Collection(ColServiceTokens).UpdateMany(ctx, datastore.Eq("serviceAccountId", saID), datastore.NewUpdate().Set("revokedAt", now))
	return nil
}

func (s *Store) RevokeServiceAccount(ctx context.Context, saID string, now int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	matched, err := st.Collection(ColServiceAccounts).UpdateOne(ctx, datastore.Eq("serviceAccountId", saID),
		datastore.NewUpdate().Set("enabled", false).Set("revokedAt", now))
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	_, _ = st.Collection(ColServiceTokens).UpdateMany(ctx, datastore.Eq("serviceAccountId", saID), datastore.NewUpdate().Set("revokedAt", now))
	return nil
}

func (s *Store) TouchServiceAccount(ctx context.Context, saID string, now int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	_, err = st.Collection(ColServiceAccounts).UpdateOne(ctx, datastore.Eq("serviceAccountId", saID), datastore.NewUpdate().Set("lastUsedAt", now))
	return err
}

func (s *Store) SaveServiceToken(ctx context.Context, tok api.ServiceToken) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	if tok.TokenID == "" {
		id, _ := uuid.NewV7()
		tok.TokenID = id.String()
	}
	return st.Collection(ColServiceTokens).Insert(ctx, serviceTokenDoc{
		TokenID:          tok.TokenID,
		ServiceAccountID: tok.ServiceAccountID,
		TokenHash:        tok.TokenHash,
		Scopes:           tok.Scopes,
		ExpiresAt:        tok.ExpiresAt,
		ExpireDate:       time.UnixMilli(tok.ExpiresAt).UTC(),
		CreatedAt:        tok.CreatedAt,
	})
}

func (s *Store) FindServiceTokenByHash(ctx context.Context, hash string, now int64) (api.ServiceToken, bool, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.ServiceToken{}, false, err
	}
	rows, err := datastore.FindAll[serviceTokenDoc](ctx, st.Collection(ColServiceTokens),
		datastore.And(datastore.Eq("tokenHash", hash), datastore.Eq("revokedAt", nil), datastore.Gt("expiresAt", now)),
		datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.ServiceToken{}, false, err
	}
	if len(rows) == 0 {
		return api.ServiceToken{}, false, nil
	}
	d := rows[0]
	return api.ServiceToken{
		TokenID:          d.TokenID,
		ServiceAccountID: d.ServiceAccountID,
		TokenHash:        d.TokenHash,
		Scopes:           d.Scopes,
		ExpiresAt:        d.ExpiresAt,
		CreatedAt:        d.CreatedAt,
	}, true, nil
}
