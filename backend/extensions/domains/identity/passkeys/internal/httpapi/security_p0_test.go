package httpapi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
)

type nsFakeCfg struct {
	byNS map[string]map[string]any
}

func (f nsFakeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	m, ok := f.byNS[ns]
	if !ok {
		return nil, 0, false, nil
	}
	b, err := json.Marshal(m)
	return b, 1, true, err
}

func TestPasskeysBuildWebAuthnIgnoresSpoofedOriginAndForwardedHeaders(t *testing.T) {
	// Case 1: site.branding.publicBaseUrl takes precedence over Origin & X-Forwarded-* headers.
	h1 := Handlers{
		RuntimeCfg: nsFakeCfg{byNS: map[string]map[string]any{
			"security.passkeys": {"enabled": true, "rpDisplayName": "Kanri"},
			"site.branding":     {"publicBaseUrl": "https://wiki.acme.test/"},
		}},
	}
	req1 := httptest.NewRequest(http.MethodPost, "http://internal:8080/api/v1/auth/passkey/login/begin", nil)
	req1.Host = "internal:8080"
	req1.Header.Set("Origin", "https://attacker.evil")
	req1.Header.Set("X-Forwarded-Host", "attacker.evil")
	req1.Header.Set("X-Forwarded-Proto", "https")

	wa1, err := h1.buildWebAuthnFromRequest(t.Context(), h1.cfg(t.Context()), req1)
	if err != nil {
		t.Fatalf("buildWebAuthnFromRequest: %v", err)
	}
	if wa1.Config.RPID != "wiki.acme.test" || !slices.Equal(wa1.Config.RPOrigins, []string{"https://wiki.acme.test"}) {
		t.Fatalf("expected trusted publicBaseUrl origin, got RPID=%q RPOrigins=%v", wa1.Config.RPID, wa1.Config.RPOrigins)
	}

	// Case 2: Without publicBaseUrl, uses r.Host + r.TLS (never Origin or X-Forwarded-*).
	h2 := Handlers{
		RuntimeCfg: nsFakeCfg{byNS: map[string]map[string]any{
			"security.passkeys": {"enabled": true, "rpDisplayName": "Kanri"},
		}},
	}
	req2 := httptest.NewRequest(http.MethodPost, "https://app.acme.test/api/v1/auth/passkey/login/begin", nil)
	req2.Host = "app.acme.test"
	req2.TLS = &tls.ConnectionState{}
	req2.Header.Set("Origin", "https://phish.evil")
	req2.Header.Set("X-Forwarded-Host", "phish.evil")
	req2.Header.Set("X-Forwarded-Proto", "http")

	wa2, err := h2.buildWebAuthnFromRequest(t.Context(), h2.cfg(t.Context()), req2)
	if err != nil {
		t.Fatalf("buildWebAuthnFromRequest fallback: %v", err)
	}
	if wa2.Config.RPID != "app.acme.test" || !slices.Equal(wa2.Config.RPOrigins, []string{"https://app.acme.test"}) {
		t.Fatalf("expected r.Host + r.TLS origin, got RPID=%q RPOrigins=%v", wa2.Config.RPID, wa2.Config.RPOrigins)
	}
}

type recordingSessionStepUpGranter struct {
	calledSession bool
	calledLegacy  bool
	accountID     string
	sessionID     string
	method        string
}

func (r *recordingSessionStepUpGranter) IssueStepUpGrant(_ context.Context, accountID, method string) (api.StepUpGrantResult, error) {
	r.calledLegacy = true
	r.accountID = accountID
	r.method = method
	return api.StepUpGrantResult{Granted: true, ExpiresAt: 9999, Method: method}, nil
}

func (r *recordingSessionStepUpGranter) IssueSessionStepUpGrant(_ context.Context, accountID, sessionID, method string) (api.StepUpGrantResult, error) {
	r.calledSession = true
	r.accountID = accountID
	r.sessionID = sessionID
	r.method = method
	return api.StepUpGrantResult{Granted: true, ExpiresAt: 8888, Method: method}, nil
}

var _ api.SessionStepUpGranter = (*recordingSessionStepUpGranter)(nil)

func TestPasskeysSessionStepUpGranterContractUsesSessionIDNotWildcard(t *testing.T) {
	granter := &recordingSessionStepUpGranter{}
	h := Handlers{StepUpGrant: granter}

	// Empty session ID must be rejected when session-bound granter is active.
	if _, ok := h.grantPasskeyStepUp(t.Context(), access.Principal{AccountID: "acc-1", SessionID: ""}, 1000); ok {
		t.Fatal("expected empty sessionID to be rejected")
	}

	// Valid session ID binds grant strictly to principal.SessionID (never "*").
	exp, ok := h.grantPasskeyStepUp(t.Context(), access.Principal{AccountID: "acc-1", SessionID: "sess-abc-123"}, 1000)
	if !ok || exp != 8888 || !granter.calledSession || granter.calledLegacy {
		t.Fatalf("unexpected step-up grant behavior: exp=%d ok=%v granter=%+v", exp, ok, granter)
	}
	if granter.sessionID != "sess-abc-123" || granter.sessionID == "*" {
		t.Fatalf("expected session-bound grant, got sessionID=%q", granter.sessionID)
	}
}

func TestPasskeysLifecycleStatesBlockedInFederatedAccount(t *testing.T) {
	for _, tc := range []struct {
		name     string
		acc      api.FederatedAccount
		wantCode string
		wantOK   bool
	}{
		{"active", api.FederatedAccount{AccountID: "a1", LifecycleState: access.LifecycleActive}, "", true},
		{"banned", api.FederatedAccount{AccountID: "a2", Banned: true}, "passkeys.account_banned", false},
		{"soft_deleted", api.FederatedAccount{AccountID: "a3", LifecycleState: access.LifecycleSoftDeleted}, "passkeys.account_deleted", false},
		{"anonymized", api.FederatedAccount{AccountID: "a4", LifecycleState: access.LifecycleAnonymized}, "passkeys.account_deleted", false},
		{"deactivating", api.FederatedAccount{AccountID: "a5", LifecycleState: access.LifecycleDeactivating}, "passkeys.account_deactivating", false},
		{"memorialized", api.FederatedAccount{AccountID: "a6", LifecycleState: access.LifecycleMemorialized}, "passkeys.account_memorialized", false},
		{"mustChangePassword", api.FederatedAccount{AccountID: "a7", MustChangePassword: true}, "passkeys.password_change_required", false},
	} {
		code, ok := checkPasskeyLoginAccount(tc.acc)
		if ok != tc.wantOK || code != tc.wantCode {
			t.Fatalf("%s: expected ok=%v code=%q, got ok=%v code=%q", tc.name, tc.wantOK, tc.wantCode, ok, code)
		}
	}
	_ = strings.TrimSpace
}
