package httpapi

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/store"
)

type directHTTPClient struct {
	client *http.Client
}

func (d directHTTPClient) Do(req *http.Request) (*http.Response, error) { return d.client.Do(req) }
func (d directHTTPClient) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return d.client.Do(req)
}

func signTestRS256JWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	payJSON, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(payJSON)
	h := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		t.Fatalf("SignPKCS1v15: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestOIDCRejectsMissingNonceInIDToken(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	var srv *httptest.Server
	var idTokenToReturn string
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 srv.URL,
				"authorization_endpoint": srv.URL + "/auth",
				"token_endpoint":         srv.URL + "/token",
				"jwks_uri":               srv.URL + "/jwks",
			})
		case "/jwks":
			n := base64.RawURLEncoding.EncodeToString(priv.N.Bytes())
			e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes())
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256", "n": n, "e": e,
				}},
			})
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "at-1",
				"token_type":   "Bearer",
				"id_token":     idTokenToReturn,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := api.Provider{ProviderID: "oidc-1", Kind: api.KindOIDC, IssuerURL: srv.URL, ClientID: "client-1", ClientSecret: "sec-1"}
	safe := directHTTPClient{client: srv.Client()}

	// Missing nonce in id_token MUST be rejected when expectedNonce is non-empty.
	idTokenToReturn = signTestRS256JWT(t, priv, "k1", map[string]any{
		"iss":   srv.URL,
		"sub":   "user-1",
		"aud":   "client-1",
		"exp":   time.Now().Add(time.Hour).Unix(),
		"iat":   time.Now().Unix(),
		"email": "alice@corp.test",
	})
	if _, err := oidcExchangeAndVerify(t.Context(), safe, p, "https://app.test/cb", "code-1", "expected-nonce-xyz"); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for missing id_token nonce, got %v", err)
	}

	// Matching nonce succeeds.
	idTokenToReturn = signTestRS256JWT(t, priv, "k1", map[string]any{
		"iss":   srv.URL,
		"sub":   "user-1",
		"aud":   "client-1",
		"exp":   time.Now().Add(time.Hour).Unix(),
		"iat":   time.Now().Unix(),
		"email": "alice@corp.test",
		"nonce": "expected-nonce-xyz",
	})
	claims, err := oidcExchangeAndVerify(t.Context(), safe, p, "https://app.test/cb", "code-1", "expected-nonce-xyz")
	if err != nil || claims.Email != "alice@corp.test" {
		t.Fatalf("expected matching nonce to succeed, got claims=%+v err=%v", claims, err)
	}
}

func TestSAMLReplayGuardRejectsReplayedAndEmptyAssertionID(t *testing.T) {
	g := NewSAMLReplayGuard(10)
	now := time.Now().UnixMilli()
	exp := now + 60_000
	if g.RecordIfNew("prov-1", "", now, exp) {
		t.Fatal("empty assertionID must be rejected")
	}
	if !g.RecordIfNew("prov-1", "_assert-1", now, exp) {
		t.Fatal("first assertion must be accepted")
	}
	if g.RecordIfNew("prov-1", "_assert-1", now+1000, exp) {
		t.Fatal("replayed assertion must be rejected")
	}
	if !g.RecordIfNew("prov-1", "_assert-1", exp+1, exp+60_000) {
		t.Fatal("expired assertion ID should be evictable after NotOnOrAfter")
	}
}

type listableFakeAccounts struct {
	*fakeAccounts
}

func (f *listableFakeAccounts) ListFederatedAccounts(_ context.Context, startIndex, count int) ([]api.FederatedAccount, int64, error) {
	var all []api.FederatedAccount
	for _, a := range f.byID {
		all = append(all, a)
	}
	total := int64(len(all))
	start := max(startIndex-1, 0)
	if start >= len(all) {
		return []api.FederatedAccount{}, total, nil
	}
	end := min(start+count, len(all))
	return all[start:end], total, nil
}

func TestSCIMListUsersGroupsAndNilAccountsGuardAndGuestDefaults(t *testing.T) {
	ms := newMemStore()
	rawToken := api.SCIMTokenPrefix + "listtoken12345"
	_, _ = ms.CreateSCIMToken(t.Context(), api.SCIMToken{
		TokenID: "t1", Name: "Okta", TokenPrefix: rawToken[:14], TokenHash: store.HashToken(rawToken), Enabled: true,
	})

	// Nil Accounts guard on scimPutUser / scimPatchUser returns 500 instead of panicking.
	hNil := Handlers{Store: ms, Responder: fakeResponder{}, RuntimeCfg: fakeCfg{values: map[string]any{"scimEnabled": true}}}
	recPut := httptest.NewRecorder()
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/scim/v2/Users/u1", strings.NewReader(`{"active":false}`))
	reqPut.SetPathValue("id", "u1")
	reqPut.Header.Set("Authorization", "Bearer "+rawToken)
	hNil.scimPutUser(recPut, reqPut)
	if recPut.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil Accounts in scimPutUser, got %d", recPut.Code)
	}
	recPatch := httptest.NewRecorder()
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/scim/v2/Users/u1", strings.NewReader(`{"Operations":[]}`))
	reqPatch.SetPathValue("id", "u1")
	reqPatch.Header.Set("Authorization", "Bearer "+rawToken)
	hNil.scimPatchUser(recPatch, reqPatch)
	if recPatch.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil Accounts in scimPatchUser, got %d", recPatch.Code)
	}

	// Unfiltered SCIM list users & groups returns paginated items.
	accs := &listableFakeAccounts{fakeAccounts: &fakeAccounts{
		byEmail: map[string]api.FederatedAccount{},
		byID:    map[string]api.FederatedAccount{},
	}}
	_, _ = accs.EnsureFederatedAccount(t.Context(), api.FederatedProvisionInput{Email: "alice@corp.test", AllowCreate: true})
	teams := &fakeTeams{}
	h := Handlers{
		Store: ms, Accounts: accs, Teams: teams, Responder: fakeResponder{},
		RuntimeCfg: fakeCfg{values: map[string]any{"scimEnabled": true, "guestsEnabled": true, "guestMaxExpiryDays": 30}},
	}

	recUsers := httptest.NewRecorder()
	reqUsers := httptest.NewRequest(http.MethodGet, "/api/v1/scim/v2/Users", nil)
	reqUsers.Header.Set("Authorization", "Bearer "+rawToken)
	h.scimListUsers(recUsers, reqUsers)
	var listResp struct {
		TotalResults int              `json:"totalResults"`
		Resources    []map[string]any `json:"Resources"`
	}
	_ = json.Unmarshal(recUsers.Body.Bytes(), &listResp)
	if listResp.TotalResults != 1 || len(listResp.Resources) != 1 {
		t.Fatalf("expected 1 SCIM user without filter, got %+v", listResp)
	}

	// Create group via SCIM -> uses kind="department" and shows up in scimListGroups.
	recCG := httptest.NewRecorder()
	reqCG := httptest.NewRequest(http.MethodPost, "/api/v1/scim/v2/Groups", strings.NewReader(`{"displayName":"Platform Eng"}`))
	reqCG.Header.Set("Authorization", "Bearer "+rawToken)
	h.scimCreateGroup(recCG, reqCG)
	if recCG.Code != http.StatusCreated || len(teams.groups) != 1 || teams.groups[0].Kind != "department" {
		t.Fatalf("expected SCIM group created with kind=department, code=%d groups=%+v", recCG.Code, teams.groups)
	}
	recLG := httptest.NewRecorder()
	reqLG := httptest.NewRequest(http.MethodGet, "/api/v1/scim/v2/Groups", nil)
	reqLG.Header.Set("Authorization", "Bearer "+rawToken)
	h.scimListGroups(recLG, reqLG)
	var grpResp struct {
		TotalResults int              `json:"totalResults"`
		Resources    []map[string]any `json:"Resources"`
	}
	_ = json.Unmarshal(recLG.Body.Bytes(), &grpResp)
	if grpResp.TotalResults != 1 || len(grpResp.Resources) != 1 {
		t.Fatalf("expected 1 SCIM group without filter, got %+v", grpResp)
	}

	// Guest creation assigns seeded "user" role (not unseeded "guest") and rejects invalid spaceIds.
	admin := access.Principal{AccountID: "admin-1"}
	recBadSpace := httptest.NewRecorder()
	reqBadSpace := httptest.NewRequest(http.MethodPost, "/api/v1/admin/identity/guests", bytes.NewBufferString(`{"email":"g@partner.test","spaceIds":["bad space"]}`))
	h.adminCreateGuest(recBadSpace, reqBadSpace, admin)
	if recBadSpace.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid guest spaceId, got %d", recBadSpace.Code)
	}
	recGoodGuest := httptest.NewRecorder()
	reqGoodGuest := httptest.NewRequest(http.MethodPost, "/api/v1/admin/identity/guests", bytes.NewBufferString(`{"email":"g@partner.test","spaceIds":["space-1","space-1"]}`))
	h.adminCreateGuest(recGoodGuest, reqGoodGuest, admin)
	if recGoodGuest.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid guest, got %d", recGoodGuest.Code)
	}
	createdAcc := accs.byEmail["g@partner.test"]
	if len(createdAcc.Roles) != 1 || createdAcc.Roles[0] != "user" {
		t.Fatalf("expected guest account role=[user], got %v", createdAcc.Roles)
	}
}
