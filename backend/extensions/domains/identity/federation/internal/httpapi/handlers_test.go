package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/store"
)

type memStore struct {
	providers map[string]api.Provider
	states    map[string]api.AuthState
	scimToks  map[string]api.SCIMToken
	logs      []api.SyncLog
	guests    map[string]api.GuestAccount
	sas       map[string]api.ServiceAccount
	saToks    map[string]api.ServiceToken
}

func newMemStore() *memStore {
	return &memStore{
		providers: map[string]api.Provider{},
		states:    map[string]api.AuthState{},
		scimToks:  map[string]api.SCIMToken{},
		guests:    map[string]api.GuestAccount{},
		sas:       map[string]api.ServiceAccount{},
		saToks:    map[string]api.ServiceToken{},
	}
}

func (m *memStore) UpsertProvider(_ context.Context, p api.Provider) (api.Provider, error) {
	if p.ProviderID == "" {
		p.ProviderID = "prov-1"
	}
	m.providers[p.ProviderID] = p
	return p, nil
}
func (m *memStore) GetProvider(_ context.Context, id string) (api.Provider, error) {
	p, ok := m.providers[id]
	if !ok {
		return api.Provider{}, api.ErrNotFound
	}
	return p, nil
}
func (m *memStore) ListProviders(_ context.Context, enabledOnly bool) ([]api.Provider, error) {
	var out []api.Provider
	for _, p := range m.providers {
		if !enabledOnly || p.Enabled {
			out = append(out, p)
		}
	}
	return out, nil
}
func (m *memStore) DeleteProvider(_ context.Context, id string) error {
	delete(m.providers, id)
	return nil
}
func (m *memStore) SaveAuthState(_ context.Context, st api.AuthState) error {
	m.states[st.State] = st
	return nil
}
func (m *memStore) ConsumeAuthState(_ context.Context, state string, now int64) (api.AuthState, error) {
	st, ok := m.states[state]
	if !ok {
		return api.AuthState{}, api.ErrStateInvalid
	}
	delete(m.states, state)
	if st.ExpiresAt <= now {
		return api.AuthState{}, api.ErrStateInvalid
	}
	return st, nil
}
func (m *memStore) CreateSCIMToken(_ context.Context, tok api.SCIMToken) (api.SCIMToken, error) {
	if tok.TokenID == "" {
		tok.TokenID = "scim-tok-1"
	}
	m.scimToks[tok.TokenID] = tok
	return tok, nil
}
func (m *memStore) ListSCIMTokens(_ context.Context) ([]api.SCIMToken, error) {
	var out []api.SCIMToken
	for _, t := range m.scimToks {
		out = append(out, t)
	}
	return out, nil
}
func (m *memStore) FindSCIMTokenByHash(_ context.Context, hash string) (api.SCIMToken, bool, error) {
	for _, t := range m.scimToks {
		if t.TokenHash == hash && t.Enabled && t.RevokedAt == nil {
			return t, true, nil
		}
	}
	return api.SCIMToken{}, false, nil
}
func (m *memStore) TouchSCIMToken(_ context.Context, _ string, _ int64) error { return nil }
func (m *memStore) RevokeSCIMToken(_ context.Context, id string, now int64) error {
	t, ok := m.scimToks[id]
	if !ok {
		return api.ErrNotFound
	}
	t.Enabled = false
	t.RevokedAt = &now
	m.scimToks[id] = t
	return nil
}
func (m *memStore) AppendSyncLog(_ context.Context, l api.SyncLog) error {
	m.logs = append(m.logs, l)
	return nil
}
func (m *memStore) ListSyncLogs(_ context.Context, _ int) ([]api.SyncLog, error) { return m.logs, nil }
func (m *memStore) CreateGuest(_ context.Context, g api.GuestAccount) (api.GuestAccount, error) {
	if g.GuestID == "" {
		g.GuestID = "guest-1"
	}
	m.guests[g.GuestID] = g
	return g, nil
}
func (m *memStore) GetGuest(_ context.Context, id string) (api.GuestAccount, error) {
	g, ok := m.guests[id]
	if !ok {
		return api.GuestAccount{}, api.ErrNotFound
	}
	return g, nil
}
func (m *memStore) ListGuests(_ context.Context) ([]api.GuestAccount, error) {
	var out []api.GuestAccount
	for _, g := range m.guests {
		out = append(out, g)
	}
	return out, nil
}
func (m *memStore) UpdateGuest(_ context.Context, g api.GuestAccount) (api.GuestAccount, error) {
	m.guests[g.GuestID] = g
	return g, nil
}
func (m *memStore) ListExpiredActiveGuests(_ context.Context, now int64) ([]api.GuestAccount, error) {
	var out []api.GuestAccount
	for _, g := range m.guests {
		if g.Status == api.GuestStatusActive && g.ExpiresAt <= now {
			out = append(out, g)
		}
	}
	return out, nil
}
func (m *memStore) CreateServiceAccount(_ context.Context, sa api.ServiceAccount) (api.ServiceAccount, error) {
	if sa.ServiceAccountID == "" {
		sa.ServiceAccountID = "sa-id-1"
	}
	m.sas[sa.ServiceAccountID] = sa
	return sa, nil
}
func (m *memStore) GetServiceAccount(_ context.Context, id string) (api.ServiceAccount, error) {
	sa, ok := m.sas[id]
	if !ok {
		return api.ServiceAccount{}, api.ErrNotFound
	}
	return sa, nil
}
func (m *memStore) FindServiceAccountByClientID(_ context.Context, clientID string) (api.ServiceAccount, bool, error) {
	for _, sa := range m.sas {
		if sa.ClientID == clientID && sa.Enabled && sa.RevokedAt == nil {
			return sa, true, nil
		}
	}
	return api.ServiceAccount{}, false, nil
}
func (m *memStore) ListServiceAccounts(_ context.Context) ([]api.ServiceAccount, error) {
	var out []api.ServiceAccount
	for _, sa := range m.sas {
		out = append(out, sa)
	}
	return out, nil
}
func (m *memStore) RotateServiceAccountSecret(_ context.Context, saID, hash, prefix string, now int64) error {
	sa, ok := m.sas[saID]
	if !ok {
		return api.ErrNotFound
	}
	sa.SecretHash = hash
	sa.SecretPrefix = prefix
	m.sas[saID] = sa
	for k, tok := range m.saToks {
		if tok.ServiceAccountID == saID {
			tok.RevokedAt = &now
			m.saToks[k] = tok
		}
	}
	return nil
}
func (m *memStore) RevokeServiceAccount(_ context.Context, saID string, now int64) error {
	sa, ok := m.sas[saID]
	if !ok {
		return api.ErrNotFound
	}
	sa.Enabled = false
	sa.RevokedAt = &now
	m.sas[saID] = sa
	for k, tok := range m.saToks {
		if tok.ServiceAccountID == saID {
			tok.RevokedAt = &now
			m.saToks[k] = tok
		}
	}
	return nil
}
func (m *memStore) TouchServiceAccount(_ context.Context, _ string, _ int64) error { return nil }
func (m *memStore) SaveServiceToken(_ context.Context, tok api.ServiceToken) error {
	if tok.TokenID == "" {
		tok.TokenID = "satok-1"
	}
	m.saToks[tok.TokenHash] = tok
	return nil
}
func (m *memStore) FindServiceTokenByHash(_ context.Context, hash string, now int64) (api.ServiceToken, bool, error) {
	tok, ok := m.saToks[hash]
	if !ok || tok.RevokedAt != nil || tok.ExpiresAt <= now {
		return api.ServiceToken{}, false, nil
	}
	return tok, true, nil
}

type fakeAccounts struct {
	byEmail    map[string]api.FederatedAccount
	byID       map[string]api.FederatedAccount
	offboarded []string
}

func (f *fakeAccounts) LookupAccountByEmail(_ context.Context, email string) (api.FederatedAccount, bool, error) {
	a, ok := f.byEmail[strings.ToLower(email)]
	return a, ok, nil
}
func (f *fakeAccounts) LookupAccountByID(_ context.Context, id string) (api.FederatedAccount, bool, error) {
	a, ok := f.byID[id]
	return a, ok, nil
}
func (f *fakeAccounts) EnsureFederatedAccount(_ context.Context, in api.FederatedProvisionInput) (api.FederatedAccount, error) {
	email := strings.ToLower(in.Email)
	if a, ok := f.byEmail[email]; ok {
		return a, nil
	}
	a := api.FederatedAccount{AccountID: "acc-" + email, UID: 1001, Email: email, Roles: in.Roles, Created: true}
	f.byEmail[email] = a
	f.byID[a.AccountID] = a
	return a, nil
}
func (f *fakeAccounts) IssueInteractiveSession(_ context.Context, accountID, _ string) (api.FederatedSession, error) {
	return api.FederatedSession{AccountID: accountID, UID: 1001, SessionID: "sess-1", Token: "tok-1", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()}, nil
}
func (f *fakeAccounts) OffboardAccount(_ context.Context, accountID, _, _ string) error {
	f.offboarded = append(f.offboarded, accountID)
	if a, ok := f.byID[accountID]; ok {
		a.Banned = true
		f.byID[accountID] = a
	}
	return nil
}
func (f *fakeAccounts) ReactivateAccount(_ context.Context, accountID, _ string) error {
	if a, ok := f.byID[accountID]; ok {
		a.Banned = false
		f.byID[accountID] = a
	}
	return nil
}

type fakePATRevoker struct{ revoked []string }

func (f *fakePATRevoker) RevokeAllForAccount(_ context.Context, id string) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type fakeSyncWiper struct {
	wiped      []string
	remoteWipe bool
}

func (f *fakeSyncWiper) WipeAllClientsForAccount(_ context.Context, id string, remoteWipe bool, _ int64) error {
	f.wiped = append(f.wiped, id)
	f.remoteWipe = remoteWipe
	return nil
}

type fakeTeams struct {
	removed []string
	groups  []api.ExternalTeamSummary
}

func (f *fakeTeams) UpsertExternalTeam(_ context.Context, in api.ExternalTeamInput) (string, error) {
	id := "team-1"
	f.groups = append(f.groups, api.ExternalTeamSummary{
		TeamID:     id,
		ExternalID: in.ExternalID,
		Source:     in.Source,
		Name:       in.Name,
		Kind:       in.Kind,
	})
	return id, nil
}
func (f *fakeTeams) SyncExternalMembers(_ context.Context, _ string, _ []string, _ string, _ int64) error {
	return nil
}
func (f *fakeTeams) EnsureExternalMember(_ context.Context, _, _, _ string, _ int64) error {
	return nil
}
func (f *fakeTeams) SyncReportingManager(_ context.Context, _, _, _ string, _ int64) error {
	return nil
}
func (f *fakeTeams) RemoveAccountFromSource(_ context.Context, accountID, _ string, _ int64) error {
	f.removed = append(f.removed, accountID)
	return nil
}
func (f *fakeTeams) ListExternalTeams(_ context.Context, _ string, startIndex, count int) ([]api.ExternalTeamSummary, int64, error) {
	total := int64(len(f.groups))
	if startIndex < 1 {
		startIndex = 1
	}
	start := startIndex - 1
	if start >= len(f.groups) {
		return []api.ExternalTeamSummary{}, total, nil
	}
	end := min(start+count, len(f.groups))
	return f.groups[start:end], total, nil
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message}})
}
func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeCfg struct{ values map[string]any }

func (f fakeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	b, err := json.Marshal(f.values)
	return b, 1, true, err
}

var _ runtimecfg.Reader = fakeCfg{}

func TestSCIMAtomicOffboardingAndUnauthorizedNegativeControl(t *testing.T) {
	ms := newMemStore()
	accs := &fakeAccounts{byEmail: map[string]api.FederatedAccount{}, byID: map[string]api.FederatedAccount{}}
	pats := &fakePATRevoker{}
	wiper := &fakeSyncWiper{}
	teams := &fakeTeams{}

	rawToken := api.SCIMTokenPrefix + "secret123456"
	_, _ = ms.CreateSCIMToken(context.Background(), api.SCIMToken{
		TokenID: "t1", Name: "Okta", TokenPrefix: rawToken[:14], TokenHash: store.HashToken(rawToken), Enabled: true,
	})
	h := Handlers{
		Store: ms, Accounts: accs, PATRevoker: pats, SyncWiper: wiper, Teams: teams, Responder: fakeResponder{},
		RuntimeCfg: fakeCfg{values: map[string]any{"scimEnabled": true, "scimOffboardRemoteWipe": true}},
	}

	// Negative control: invalid token MUST fail with 401
	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/scim/v2/Users", strings.NewReader(`{"userName":"alice@corp.com"}`))
	reqBad.Header.Set("Authorization", "Bearer kr_scim_wrong")
	h.scimCreateUser(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad SCIM token, got %d", recBad.Code)
	}

	// Create user via SCIM
	recCreate := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/scim/v2/Users", strings.NewReader(`{"userName":"alice@corp.com","displayName":"Alice"}`))
	reqCreate.Header.Set("Authorization", "Bearer "+rawToken)
	h.scimCreateUser(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", recCreate.Code, recCreate.Body.String())
	}

	// Deactivate via SCIM PATCH active=false -> atomic offboarding across Accounts + PATs + SyncWipe + Teams
	recPatch := httptest.NewRecorder()
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/scim/v2/Users/acc-alice@corp.com", strings.NewReader(`{"Operations":[{"op":"replace","path":"active","value":false}]}`))
	reqPatch.SetPathValue("id", "acc-alice@corp.com")
	reqPatch.Header.Set("Authorization", "Bearer "+rawToken)
	h.scimPatchUser(recPatch, reqPatch)
	if recPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 on SCIM patch, got %d: %s", recPatch.Code, recPatch.Body.String())
	}
	if len(accs.offboarded) != 1 || len(pats.revoked) != 1 || len(wiper.wiped) != 1 || !wiper.remoteWipe || len(teams.removed) != 1 {
		t.Fatalf("expected atomic offboarding across all 4 hooks, got off=%v pat=%v wipe=%v(remote=%v) teams=%v",
			accs.offboarded, pats.revoked, wiper.wiped, wiper.remoteWipe, teams.removed)
	}
}

func TestGuestDomainAllowlistAndAutoExpirySweep(t *testing.T) {
	ms := newMemStore()
	accs := &fakeAccounts{byEmail: map[string]api.FederatedAccount{}, byID: map[string]api.FederatedAccount{}}
	wiper := &fakeSyncWiper{}
	h := Handlers{
		Store: ms, Accounts: accs, SyncWiper: wiper, Responder: fakeResponder{},
		RuntimeCfg: fakeCfg{values: map[string]any{
			"guestsEnabled": true, "guestAllowedDomains": "partner.org,vendor.io", "guestMaxExpiryDays": 30, "guestRequireMfa": true,
		}},
	}
	admin := access.Principal{AccountID: "admin-1"}

	// Negative control: disallowed domain rejected with 403
	recDenied := httptest.NewRecorder()
	reqDenied := httptest.NewRequest(http.MethodPost, "/api/v1/admin/identity/guests", bytes.NewBufferString(`{"email":"bob@untrusted.com","expiryDays":7}`))
	h.adminCreateGuest(recDenied, reqDenied, admin)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed guest domain, got %d", recDenied.Code)
	}

	// Allowed domain succeeds
	recOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/admin/identity/guests", bytes.NewBufferString(`{"email":"carol@partner.org","expiryDays":7}`))
	h.adminCreateGuest(recOK, reqOK, admin)
	if recOK.Code != http.StatusCreated {
		t.Fatalf("expected 201 for allowed guest domain, got %d", recOK.Code)
	}

	// Force guest expiration and run expiry sweep
	g := ms.guests["guest-1"]
	g.ExpiresAt = time.Now().Add(-time.Minute).UnixMilli()
	ms.guests["guest-1"] = g
	swept, err := h.RunGuestExpirySweep(context.Background())
	if err != nil || swept != 1 {
		t.Fatalf("expected 1 expired guest swept, got %d err=%v", swept, err)
	}
	if ms.guests["guest-1"].Status != api.GuestStatusExpired || len(accs.offboarded) != 1 {
		t.Fatalf("expected guest expired and offboarded, status=%s offboarded=%v", ms.guests["guest-1"].Status, accs.offboarded)
	}
}

func TestOAuthServiceAccountClientCredentialsAndResolver(t *testing.T) {
	ms := newMemStore()
	h := Handlers{
		Store: ms, Responder: fakeResponder{},
		RuntimeCfg: fakeCfg{values: map[string]any{"serviceAccountsEnabled": true, "oauthTokenTtlSeconds": 1800}},
	}
	admin := access.Principal{AccountID: "admin-1"}

	// Create Service Account
	recSA := httptest.NewRecorder()
	reqSA := httptest.NewRequest(http.MethodPost, "/api/v1/admin/identity/service-accounts", strings.NewReader(`{"name":"CI Bot","scopes":["spaces:read","spaces:write"]}`))
	h.adminCreateServiceAccount(recSA, reqSA, admin)
	if recSA.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", recSA.Code)
	}
	var saEnv struct {
		Data struct {
			ServiceAccountID string `json:"serviceAccountId"`
			ClientID         string `json:"clientId"`
			ClientSecret     string `json:"clientSecret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recSA.Body.Bytes(), &saEnv)

	// Negative control: wrong secret -> 401
	formBad := url.Values{"grant_type": {"client_credentials"}, "client_id": {saEnv.Data.ClientID}, "client_secret": {"wrong"}}
	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.oauthToken(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad client_secret, got %d", recBad.Code)
	}

	// Valid credentials -> mint kr_sa_... token scoped to requested subset
	formOK := url.Values{"grant_type": {"client_credentials"}, "client_id": {saEnv.Data.ClientID}, "client_secret": {saEnv.Data.ClientSecret}, "scope": {"spaces:read"}}
	recTok := httptest.NewRecorder()
	reqTok := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(formOK.Encode()))
	reqTok.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.oauthToken(recTok, reqTok)
	if recTok.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recTok.Code, recTok.Body.String())
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	_ = json.Unmarshal(recTok.Body.Bytes(), &tokResp)
	if !strings.HasPrefix(tokResp.AccessToken, api.ServiceTokenPrefix) || tokResp.Scope != "spaces:read" {
		t.Fatalf("unexpected oauth token response: %+v", tokResp)
	}

	// Resolve token via sessionguard.service-token-resolver@1
	p, ok, err := h.ResolveServiceToken(context.Background(), tokResp.AccessToken)
	if err != nil || !ok || p.AuthMethod != access.AuthServiceAccount || !p.HasScope("spaces:read") || p.HasScope("spaces:write") {
		t.Fatalf("unexpected service principal: ok=%v err=%v principal=%+v", ok, err, p)
	}

	// Revoke service account -> token immediately stops resolving
	recRev := httptest.NewRecorder()
	reqRev := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/identity/service-accounts/"+saEnv.Data.ServiceAccountID, nil)
	reqRev.SetPathValue("saId", saEnv.Data.ServiceAccountID)
	h.adminRevokeServiceAccount(recRev, reqRev, admin)
	if recRev.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", recRev.Code)
	}
	if _, ok2, _ := h.ResolveServiceToken(context.Background(), tokResp.AccessToken); ok2 {
		t.Fatalf("expected revoked service account token to fail resolution")
	}
}

func TestOIDCAntiReplayStateConsumption(t *testing.T) {
	ms := newMemStore()
	now := time.Now().UnixMilli()
	_ = ms.SaveAuthState(context.Background(), api.AuthState{
		State: "once-only", ProviderID: "prov-1", Nonce: "n1", RedirectTo: "/", CreatedAt: now, ExpiresAt: now + 60000,
	})
	if _, err := ms.ConsumeAuthState(context.Background(), "once-only", now); err != nil {
		t.Fatalf("first consume should succeed: %v", err)
	}
	if _, err := ms.ConsumeAuthState(context.Background(), "once-only", now); err == nil {
		t.Fatalf("replay consume MUST fail")
	}
}
