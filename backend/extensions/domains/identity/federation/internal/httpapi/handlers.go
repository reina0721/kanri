// Package httpapi implements enterprise SSO (OIDC/SAML 2.0/LDAP), SCIM 2.0,
// controlled external guests, and OAuth 2.0 service-account HTTP endpoints.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/config"
	ldapclient "github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/ldap"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/locales"
	samlclient "github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/saml"
)

var (
	auditProviderUpsert  = audit.Define("identity.federation.provider.upsert")
	auditProviderDelete  = audit.Define("identity.federation.provider.delete")
	auditSSOSignIn       = audit.Define("identity.federation.sso.signin")
	auditLDAPLogin       = audit.Define("identity.federation.ldap.login")
	auditLDAPSync        = audit.Define("identity.federation.ldap.sync")
	auditSCIMTokenCreate = audit.Define("identity.federation.scim.token.create")
	auditSCIMTokenRevoke = audit.Define("identity.federation.scim.token.revoke")
	auditSCIMOffboard    = audit.Define("identity.federation.scim.offboard")
	auditGuestCreate     = audit.Define("identity.federation.guest.create")
	auditGuestRevoke     = audit.Define("identity.federation.guest.revoke")
	auditSACreate        = audit.Define("identity.federation.service_account.create")
	auditSARotate        = audit.Define("identity.federation.service_account.rotate")
	auditSARevoke        = audit.Define("identity.federation.service_account.revoke")
)

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type CookiePolicy interface {
	SetSessionForRequest(w http.ResponseWriter, r *http.Request, rawToken string, ttl time.Duration)
}

const (
	defaultSAMLReplayTTL     = 10 * time.Minute
	maxSAMLReplayGuardSize   = 10000
	maxSAMLReplayTTLDuration = 24 * time.Hour
)

// SAMLReplayGuard is a bounded, thread-safe in-memory replay cache for SAML Assertion IDs.
type SAMLReplayGuard struct {
	mu      sync.Mutex
	seen    map[string]int64
	maxSize int
}

// NewSAMLReplayGuard constructs a bounded SAML Assertion ID replay cache.
func NewSAMLReplayGuard(maxSize int) *SAMLReplayGuard {
	if maxSize <= 0 {
		maxSize = maxSAMLReplayGuardSize
	}
	return &SAMLReplayGuard{
		seen:    make(map[string]int64),
		maxSize: maxSize,
	}
}

// RecordIfNew records assertionID under providerID until expiresAtMs and returns false if already seen.
func (g *SAMLReplayGuard) RecordIfNew(providerID, assertionID string, nowMs, expiresAtMs int64) bool {
	if g == nil {
		return true
	}
	key := strings.TrimSpace(providerID) + ":" + strings.TrimSpace(assertionID)
	if strings.TrimSpace(assertionID) == "" {
		return false
	}
	if expiresAtMs <= nowMs {
		expiresAtMs = nowMs + defaultSAMLReplayTTL.Milliseconds()
	}
	maxExp := nowMs + maxSAMLReplayTTLDuration.Milliseconds()
	if expiresAtMs > maxExp {
		expiresAtMs = maxExp
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if exp, exists := g.seen[key]; exists && exp > nowMs {
		return false
	}
	if len(g.seen) >= g.maxSize {
		for k, exp := range g.seen {
			if exp <= nowMs {
				delete(g.seen, k)
			}
		}
		if len(g.seen) >= g.maxSize {
			// Evict earliest-expiring entry to maintain strict memory bound.
			var oldestKey string
			var oldestExp int64
			for k, exp := range g.seen {
				if oldestKey == "" || exp < oldestExp {
					oldestKey, oldestExp = k, exp
				}
			}
			if oldestKey != "" {
				delete(g.seen, oldestKey)
			}
		}
	}
	g.seen[key] = expiresAtMs
	return true
}

var defaultSAMLReplayGuard = NewSAMLReplayGuard(maxSAMLReplayGuardSize)

type Handlers struct {
	Store       api.Store
	Accounts    api.AccountsProvisioning
	Teams       api.TeamsDirectorySync
	PATRevoker  api.PATRevoker
	SyncWiper   api.SyncOffboardWiper
	SafeHTTP    SafeHTTPClient
	Guard       Guard
	Cookies     CookiePolicy
	Responder   transport.Responder
	Audit       audit.Recorder
	Clock       clock.Source
	Random      io.Reader
	RuntimeCfg  runtimecfg.Reader
	ReplayGuard *SAMLReplayGuard
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		// Public / Auth SSO & LDAP & OAuth 2.0 endpoints
		{Method: http.MethodGet, Path: "/api/v1/auth/sso/providers", Handle: http.HandlerFunc(h.publicListProviders)},
		{Method: http.MethodGet, Path: "/api/v1/auth/sso/{providerId}/start", Handle: http.HandlerFunc(h.ssoStart)},
		{Method: http.MethodGet, Path: "/api/v1/auth/sso/{providerId}/callback", Handle: http.HandlerFunc(h.ssoOIDCCallback)},
		{Method: http.MethodPost, Path: "/api/v1/auth/sso/{providerId}/callback", Handle: http.HandlerFunc(h.ssoSAMLCallback)},
		{Method: http.MethodGet, Path: "/api/v1/auth/sso/{providerId}/metadata", Handle: http.HandlerFunc(h.samlMetadata)},
		{Method: http.MethodPost, Path: "/api/v1/auth/ldap/login", Handle: http.HandlerFunc(h.ldapLogin)},
		{Method: http.MethodPost, Path: "/api/v1/oauth/token", Handle: http.HandlerFunc(h.oauthToken)},

		// SCIM 2.0 endpoints (authenticated with kr_scim_... bearer token)
		{Method: http.MethodGet, Path: "/api/v1/scim/v2/ServiceProviderConfig", Handle: http.HandlerFunc(h.scimServiceProviderConfig)},
		{Method: http.MethodGet, Path: "/api/v1/scim/v2/Users", Handle: http.HandlerFunc(h.scimListUsers)},
		{Method: http.MethodPost, Path: "/api/v1/scim/v2/Users", Handle: http.HandlerFunc(h.scimCreateUser)},
		{Method: http.MethodGet, Path: "/api/v1/scim/v2/Users/{id}", Handle: http.HandlerFunc(h.scimGetUser)},
		{Method: http.MethodPut, Path: "/api/v1/scim/v2/Users/{id}", Handle: http.HandlerFunc(h.scimPutUser)},
		{Method: http.MethodPatch, Path: "/api/v1/scim/v2/Users/{id}", Handle: http.HandlerFunc(h.scimPatchUser)},
		{Method: http.MethodDelete, Path: "/api/v1/scim/v2/Users/{id}", Handle: http.HandlerFunc(h.scimDeleteUser)},
		{Method: http.MethodGet, Path: "/api/v1/scim/v2/Groups", Handle: http.HandlerFunc(h.scimListGroups)},
		{Method: http.MethodPost, Path: "/api/v1/scim/v2/Groups", Handle: http.HandlerFunc(h.scimCreateGroup)},
		{Method: http.MethodPut, Path: "/api/v1/scim/v2/Groups/{id}", Handle: http.HandlerFunc(h.scimPutGroup)},
		{Method: http.MethodPatch, Path: "/api/v1/scim/v2/Groups/{id}", Handle: http.HandlerFunc(h.scimPatchGroup)},
		{Method: http.MethodDelete, Path: "/api/v1/scim/v2/Groups/{id}", Handle: http.HandlerFunc(h.scimDeleteGroup)},

		// Admin Identity Federation endpoints
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/presets", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListPresets)},
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/providers", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListProviders)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/providers", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminCreateProvider)},
		{Method: http.MethodPut, Path: "/api/v1/admin/identity/providers/{providerId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminUpdateProvider)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/identity/providers/{providerId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminDeleteProvider)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/providers/{providerId}/test", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminTestProvider)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/providers/{providerId}/sync", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminSyncLDAPProvider)},
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/sync-logs", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListSyncLogs)},

		// Admin SCIM tokens
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/scim/tokens", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListSCIMTokens)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/scim/tokens", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminCreateSCIMToken)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/identity/scim/tokens/{tokenId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminRevokeSCIMToken)},

		// Admin Controlled External Guests
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/guests", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListGuests)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/guests", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminCreateGuest)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/identity/guests/{guestId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminUpdateGuest)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/identity/guests/{guestId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminRevokeGuest)},

		// Admin OAuth 2.0 Service Accounts
		{Method: http.MethodGet, Path: "/api/v1/admin/identity/service-accounts", Permission: "admin.identity.read", Handle: h.Guard.RequirePermission("admin.identity.read", h.adminListServiceAccounts)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/service-accounts", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminCreateServiceAccount)},
		{Method: http.MethodPost, Path: "/api/v1/admin/identity/service-accounts/{saId}/rotate-secret", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminRotateServiceAccountSecret)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/identity/service-accounts/{saId}", Permission: "admin.identity.write", Handle: h.Guard.RequirePermission("admin.identity.write", h.adminRevokeServiceAccount)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "federation"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) now() time.Time {
	return clock.Now(h.Clock)
}

func (h Handlers) randHex(bytesLen int) string {
	src := h.Random
	if src == nil {
		src = rand.Reader
	}
	b := make([]byte, bytesLen)
	_, _ = io.ReadFull(src, b)
	return hex.EncodeToString(b)
}

func (h Handlers) cfg(ctx context.Context) cfgpkg.Settings {
	return cfgpkg.Load(ctx, h.RuntimeCfg)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) GetPublicIdentityInfo(ctx context.Context) (api.PublicIdentityInfo, error) {
	cfg := h.cfg(ctx)
	info := api.PublicIdentityInfo{
		SSOEnabled:    cfg.SSOEnabled,
		ForceSSOLogin: cfg.SSOEnabled && cfg.ForceSSOLogin,
		Providers:     []api.PublicSSOProvider{},
	}
	if !cfg.SSOEnabled || h.Store == nil {
		return info, nil
	}
	providers, err := h.Store.ListProviders(ctx, true)
	if err != nil {
		return info, err
	}
	for _, p := range providers {
		if p.Kind == api.KindLDAP {
			info.LDAPEnabled = true
		}
		info.Providers = append(info.Providers, api.PublicSSOProvider{
			ProviderID: p.ProviderID,
			Kind:       p.Kind,
			Preset:     p.Preset,
			Name:       p.Name,
		})
	}
	return info, nil
}

func (h Handlers) publicListProviders(w http.ResponseWriter, r *http.Request) {
	info, err := h.GetPublicIdentityInfo(r.Context())
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(info.Providers))
	for _, p := range info.Providers {
		items = append(items, map[string]any{
			"providerId": p.ProviderID,
			"kind":       p.Kind,
			"preset":     p.Preset,
			"name":       p.Name,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"ssoEnabled":    info.SSOEnabled,
		"forceSsoLogin": info.ForceSSOLogin,
		"ldapEnabled":   info.LDAPEnabled,
		"providers":     items,
	})
}

func (h Handlers) publicOrigin(ctx context.Context, r *http.Request) string {
	// Prefer configured site.branding.publicBaseUrl so spoofed Host or forwarded
	// headers cannot redirect OIDC/SAML callbacks to an attacker origin.
	if h.RuntimeCfg != nil {
		var branding struct {
			PublicBaseURL string `json:"publicBaseUrl"`
		}
		if loaded, _, err := runtimecfg.Load(ctx, h.RuntimeCfg, "site.branding", branding); err == nil {
			if raw := strings.TrimRight(strings.TrimSpace(loaded.PublicBaseURL), "/"); raw != "" {
				if u, pErr := url.Parse(raw); pErr == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
					return u.Scheme + "://" + u.Host
				}
			}
		}
	}
	return requestOrigin(r)
}

func requestOrigin(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fwd != "" {
			first, _, _ := strings.Cut(fwd, ",")
			switch strings.ToLower(strings.TrimSpace(first)) {
			case "http":
				scheme = "http"
			case "https":
				scheme = "https"
			}
		}
	}
	// Prefer r.Host (reverse proxies forward Host via proxy_set_header Host $http_host)
	// instead of blindly trusting arbitrary X-Forwarded-Host headers.
	host := strings.TrimSpace(r.Host)
	if host == "" {
		if fwdHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwdHost != "" {
			first, _, _ := strings.Cut(fwdHost, ",")
			candidate := strings.TrimSpace(first)
			if !strings.ContainsAny(candidate, " \t\r\n/@\\") {
				host = candidate
			}
		}
	}
	return scheme + "://" + host
}

func safeRedirectPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	return raw
}

func (h Handlers) ssoStart(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.SSOEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.disabled")
		return
	}
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	if !p.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.provider_disabled")
		return
	}

	now := h.now()
	state := h.randHex(24)
	nonce := h.randHex(16)
	redirectTo := safeRedirectPath(r.URL.Query().Get("redirect"))
	if err := h.Store.SaveAuthState(r.Context(), api.AuthState{
		State:      state,
		ProviderID: p.ProviderID,
		Nonce:      nonce,
		RedirectTo: redirectTo,
		CreatedAt:  now.UnixMilli(),
		ExpiresAt:  now.Add(10 * time.Minute).UnixMilli(),
	}); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}

	origin := h.publicOrigin(r.Context(), r)
	callbackURL := strings.TrimSpace(p.RedirectURL)
	if callbackURL == "" {
		callbackURL = fmt.Sprintf("%s/api/v1/auth/sso/%s/callback", origin, url.PathEscape(p.ProviderID))
	}

	var authURL string
	switch p.Kind {
	case api.KindOIDC:
		authURL, err = oidcBuildAuthURL(r.Context(), h.SafeHTTP, p, callbackURL, state, nonce)
	case api.KindSAML:
		spEntity := fmt.Sprintf("%s/api/v1/auth/sso/%s/metadata", origin, url.PathEscape(p.ProviderID))
		authURL, err = samlclient.BuildAuthURL(p, spEntity, callbackURL, state)
	default:
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	if err != nil {
		h.writeErr(w, r, http.StatusBadGateway, "federation.auth_failed")
		return
	}
	if r.URL.Query().Get("mode") == "json" {
		h.Responder.OK(w, r, map[string]any{"authorizationUrl": authURL, "state": state})
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (h Handlers) ssoOIDCCallback(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.SSOEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.disabled")
		return
	}
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if state == "" || code == "" {
		h.writeErr(w, r, http.StatusBadRequest, "federation.state_invalid")
		return
	}
	authState, err := h.Store.ConsumeAuthState(r.Context(), state, h.now().UnixMilli())
	if err != nil || authState.ProviderID != providerID {
		h.writeErr(w, r, http.StatusBadRequest, "federation.state_invalid")
		return
	}
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil || !p.Enabled || p.Kind != api.KindOIDC {
		h.writeErr(w, r, http.StatusForbidden, "federation.provider_disabled")
		return
	}
	callbackURL := strings.TrimSpace(p.RedirectURL)
	if callbackURL == "" {
		callbackURL = fmt.Sprintf("%s/api/v1/auth/sso/%s/callback", h.publicOrigin(r.Context(), r), url.PathEscape(p.ProviderID))
	}
	claims, err := oidcExchangeAndVerify(r.Context(), h.SafeHTTP, p, callbackURL, code, authState.Nonce)
	if err != nil || claims.Email == "" {
		h.writeErr(w, r, http.StatusUnauthorized, "federation.auth_failed")
		return
	}
	h.completeInteractiveSSO(w, r, cfg, p, claims.Email, claims.Name, claims.Groups, claims.Department, authState.RedirectTo)
}

func (h Handlers) ssoSAMLCallback(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.SSOEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.disabled")
		return
	}
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	if err := r.ParseForm(); err != nil {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	encoded := strings.TrimSpace(r.FormValue("SAMLResponse"))
	relayState := strings.TrimSpace(r.FormValue("RelayState"))
	if encoded == "" {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	redirectTo := "/"
	if relayState != "" {
		authState, err := h.Store.ConsumeAuthState(r.Context(), relayState, h.now().UnixMilli())
		if err != nil || authState.ProviderID != providerID {
			h.writeErr(w, r, http.StatusBadRequest, "federation.state_invalid")
			return
		}
		redirectTo = authState.RedirectTo
	}
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil || !p.Enabled || p.Kind != api.KindSAML {
		h.writeErr(w, r, http.StatusForbidden, "federation.provider_disabled")
		return
	}
	origin := h.publicOrigin(r.Context(), r)
	spEntity := fmt.Sprintf("%s/api/v1/auth/sso/%s/metadata", origin, url.PathEscape(p.ProviderID))
	acsURL := strings.TrimSpace(p.RedirectURL)
	if acsURL == "" {
		acsURL = fmt.Sprintf("%s/api/v1/auth/sso/%s/callback", origin, url.PathEscape(p.ProviderID))
	}
	claims, err := samlclient.VerifyResponse(p, spEntity, acsURL, encoded)
	if err != nil || claims.Email == "" {
		h.writeErr(w, r, http.StatusUnauthorized, "federation.auth_failed")
		return
	}
	replayGuard := h.ReplayGuard
	if replayGuard == nil {
		replayGuard = defaultSAMLReplayGuard
	}
	nowMs := h.now().UnixMilli()
	expMs := nowMs + defaultSAMLReplayTTL.Milliseconds()
	if !claims.NotOnOrAfter.IsZero() {
		expMs = claims.NotOnOrAfter.UnixMilli()
	}
	if !replayGuard.RecordIfNew(p.ProviderID, claims.AssertionID, nowMs, expMs) {
		h.writeErr(w, r, http.StatusUnauthorized, "federation.auth_failed")
		return
	}
	h.completeInteractiveSSO(w, r, cfg, p, claims.Email, claims.Name, claims.Groups, claims.Department, redirectTo)
}

func (h Handlers) samlMetadata(w http.ResponseWriter, r *http.Request) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil {
		h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
		return
	}
	origin := h.publicOrigin(r.Context(), r)
	spEntity := fmt.Sprintf("%s/api/v1/auth/sso/%s/metadata", origin, url.PathEscape(p.ProviderID))
	acsURL := strings.TrimSpace(p.RedirectURL)
	if acsURL == "" {
		acsURL = fmt.Sprintf("%s/api/v1/auth/sso/%s/callback", origin, url.PathEscape(p.ProviderID))
	}
	xmlBytes, err := samlclient.MetadataXML(p, spEntity, acsURL)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(xmlBytes)
}

func (h Handlers) ldapLogin(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.SSOEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.disabled")
		return
	}
	var req struct {
		ProviderID string `json:"providerId"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	var provider api.Provider
	var err error
	if strings.TrimSpace(req.ProviderID) != "" {
		provider, err = h.Store.GetProvider(r.Context(), req.ProviderID)
	} else {
		list, lerr := h.Store.ListProviders(r.Context(), true)
		err = api.ErrNotFound
		if lerr == nil {
			for _, item := range list {
				if item.Kind == api.KindLDAP {
					provider = item
					err = nil
					break
				}
			}
		}
	}
	if err != nil || !provider.Enabled || provider.Kind != api.KindLDAP {
		h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
		return
	}
	user, err := ldapclient.Authenticate(provider, req.Username, req.Password)
	if err != nil || user.Email == "" {
		h.writeErr(w, r, http.StatusUnauthorized, "federation.ldap_failed")
		return
	}
	acc, sess, errCode, status := h.provisionAndIssueSession(r.Context(), cfg, provider, user.Email, user.Username, user.Name, user.Groups, user.Department, r.UserAgent())
	if errCode != "" {
		h.writeErr(w, r, status, errCode)
		return
	}
	if h.Cookies != nil {
		ttl := time.Until(time.UnixMilli(sess.ExpiresAt))
		if ttl <= 0 {
			ttl = 7 * 24 * time.Hour
		}
		h.Cookies.SetSessionForRequest(w, r, sess.Token, ttl)
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLDAPLogin,
		Actor:   audit.UUID(acc.AccountID),
		Object:  audit.Ref("provider", provider.ProviderID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"accountId": sess.AccountID,
		"uid":       sess.UID,
		"sessionId": sess.SessionID,
		"expiresAt": time.UnixMilli(sess.ExpiresAt).UTC().Format(time.RFC3339),
		"provider":  provider.Name,
	})
}

func (h Handlers) completeInteractiveSSO(w http.ResponseWriter, r *http.Request, cfg cfgpkg.Settings, p api.Provider, email, name string, groups []string, dept, redirectTo string) {
	acc, sess, errCode, status := h.provisionAndIssueSession(r.Context(), cfg, p, email, "", name, groups, dept, r.UserAgent())
	if errCode != "" {
		h.writeErr(w, r, status, errCode)
		return
	}
	if h.Cookies != nil {
		ttl := time.Until(time.UnixMilli(sess.ExpiresAt))
		if ttl <= 0 {
			ttl = 7 * 24 * time.Hour
		}
		h.Cookies.SetSessionForRequest(w, r, sess.Token, ttl)
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSSOSignIn,
		Actor:   audit.UUID(acc.AccountID),
		Object:  audit.Ref("provider", p.ProviderID),
		Outcome: audit.Succeeded,
	})
	if r.URL.Query().Get("mode") == "json" {
		h.Responder.OK(w, r, map[string]any{
			"accountId": sess.AccountID,
			"uid":       sess.UID,
			"sessionId": sess.SessionID,
			"expiresAt": time.UnixMilli(sess.ExpiresAt).UTC().Format(time.RFC3339),
			"redirect":  safeRedirectPath(redirectTo),
		})
		return
	}
	http.Redirect(w, r, safeRedirectPath(redirectTo), http.StatusFound)
}

func (h Handlers) provisionAndIssueSession(ctx context.Context, cfg cfgpkg.Settings, p api.Provider, email, username, name string, groups []string, dept, userAgent string) (api.FederatedAccount, api.FederatedSession, string, int) {
	if h.Accounts == nil {
		return api.FederatedAccount{}, api.FederatedSession{}, "federation.internal_error", http.StatusInternalServerError
	}
	roles := mapRoles(p.RoleMapping, groups, cfg.DefaultSSORole)
	allowCreate := cfg.AutoProvisionJIT && p.AutoProvision
	acc, err := h.Accounts.EnsureFederatedAccount(ctx, api.FederatedProvisionInput{
		Email:       email,
		Username:    username,
		Nickname:    name,
		Roles:       roles,
		ActorID:     "federation:" + p.ProviderID,
		AllowCreate: allowCreate,
	})
	if err != nil {
		if !allowCreate {
			return api.FederatedAccount{}, api.FederatedSession{}, "federation.jit_disabled", http.StatusForbidden
		}
		return api.FederatedAccount{}, api.FederatedSession{}, "federation.auth_failed", http.StatusUnauthorized
	}
	if acc.Banned ||
		acc.LifecycleState == access.LifecycleSoftDeleted ||
		acc.LifecycleState == access.LifecycleAnonymized ||
		acc.LifecycleState == access.LifecycleDeactivating ||
		acc.LifecycleState == access.LifecycleMemorialized {
		return api.FederatedAccount{}, api.FederatedSession{}, "federation.account_banned", http.StatusForbidden
	}
	// Sync groups / department into Teams directory when configured.
	if h.Teams != nil {
		nowMs := h.now().UnixMilli()
		syncList := append([]string(nil), groups...)
		if dept != "" {
			syncList = append(syncList, dept)
		}
		for _, g := range syncList {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			kind := "group"
			if g == dept {
				kind = "department"
			}
			if tid, terr := h.Teams.UpsertExternalTeam(ctx, api.ExternalTeamInput{
				ExternalID: p.ProviderID + ":" + strings.ToLower(g),
				Source:     p.Kind,
				Name:       g,
				Kind:       kind,
				ActorID:    acc.AccountID,
				Now:        nowMs,
			}); terr == nil && tid != "" {
				// Best-effort additive team membership sync during interactive SSO sign-in.
				_ = h.Teams.EnsureExternalMember(ctx, tid, acc.AccountID, acc.AccountID, nowMs)
			}
		}
	}
	sess, err := h.Accounts.IssueInteractiveSession(ctx, acc.AccountID, userAgent)
	if err != nil {
		return api.FederatedAccount{}, api.FederatedSession{}, "federation.internal_error", http.StatusInternalServerError
	}
	return acc, sess, "", http.StatusOK
}

func mapRoles(mapping map[string][]string, groups []string, fallback string) []string {
	roleSet := map[string]struct{}{}
	for _, g := range groups {
		if mapped, ok := mapping[g]; ok {
			for _, r := range mapped {
				if r = strings.TrimSpace(r); r != "" {
					roleSet[r] = struct{}{}
				}
			}
		}
	}
	if len(roleSet) == 0 && strings.TrimSpace(fallback) != "" {
		roleSet[strings.TrimSpace(fallback)] = struct{}{}
	}
	out := make([]string, 0, len(roleSet))
	for r := range roleSet {
		out = append(out, r)
	}
	return out
}

// --- Admin Provider Management ---

type providerPayload struct {
	Kind             string              `json:"kind"`
	Preset           string              `json:"preset"`
	Name             string              `json:"name"`
	Enabled          bool                `json:"enabled"`
	IssuerURL        string              `json:"issuerUrl"`
	ClientID         string              `json:"clientId"`
	ClientSecret     string              `json:"clientSecret"`
	Scopes           []string            `json:"scopes"`
	RedirectURL      string              `json:"redirectUrl"`
	SAMLMetadataURL  string              `json:"samlMetadataUrl"`
	SAMLIdPCertPEM   string              `json:"samlIdpCertPem"`
	SAMLSSOURL       string              `json:"samlSsoUrl"`
	SAMLEntityID     string              `json:"samlEntityId"`
	LDAPURL          string              `json:"ldapUrl"`
	LDAPBindDN       string              `json:"ldapBindDn"`
	LDAPBindPassword string              `json:"ldapBindPassword"`
	LDAPBaseDN       string              `json:"ldapBaseDn"`
	LDAPUserFilter   string              `json:"ldapUserFilter"`
	LDAPGroupFilter  string              `json:"ldapGroupFilter"`
	LDAPUseTLS       bool                `json:"ldapUseTls"`
	EmailClaim       string              `json:"emailClaim"`
	NameClaim        string              `json:"nameClaim"`
	GroupsClaim      string              `json:"groupsClaim"`
	DepartmentClaim  string              `json:"departmentClaim"`
	RoleMapping      map[string][]string `json:"roleMapping"`
	AutoProvision    bool                `json:"autoProvision"`
	AllowedCIDRs     []string            `json:"allowedCidrs"`
}

func providerToView(p api.Provider) map[string]any {
	return map[string]any{
		"providerId":       p.ProviderID,
		"kind":             p.Kind,
		"preset":           p.Preset,
		"name":             p.Name,
		"enabled":          p.Enabled,
		"issuerUrl":        p.IssuerURL,
		"clientId":         p.ClientID,
		"hasClientSecret":  p.ClientSecret != "",
		"scopes":           p.Scopes,
		"redirectUrl":      p.RedirectURL,
		"samlMetadataUrl":  p.SAMLMetadataURL,
		"hasSamlIdpCert":   p.SAMLIdPCertPEM != "",
		"samlSsoUrl":       p.SAMLSSOURL,
		"samlEntityId":     p.SAMLEntityID,
		"ldapUrl":          p.LDAPURL,
		"ldapBindDn":       p.LDAPBindDN,
		"hasLdapPassword":  p.LDAPBindPassword != "",
		"ldapBaseDn":       p.LDAPBaseDN,
		"ldapUserFilter":   p.LDAPUserFilter,
		"ldapGroupFilter":  p.LDAPGroupFilter,
		"ldapUseTls":       p.LDAPUseTLS,
		"emailClaim":       p.EmailClaim,
		"nameClaim":        p.NameClaim,
		"groupsClaim":      p.GroupsClaim,
		"departmentClaim":  p.DepartmentClaim,
		"roleMapping":      p.RoleMapping,
		"autoProvision":    p.AutoProvision,
		"allowedCidrs":     p.AllowedCIDRs,
		"createdAt":        p.CreatedAt,
		"updatedAt":        p.UpdatedAt,
	}
}

func (h Handlers) adminListPresets(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	h.Responder.OK(w, r, map[string]any{"items": oidcPresets()})
}

func (h Handlers) adminListProviders(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	list, err := h.Store.ListProviders(r.Context(), false)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	views := make([]map[string]any, 0, len(list))
	for _, p := range list {
		views = append(views, providerToView(p))
	}
	h.Responder.OK(w, r, map[string]any{"items": views})
}

func (h Handlers) adminCreateProvider(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	h.upsertProvider(w, r, principal, "")
}

func (h Handlers) adminUpdateProvider(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	h.upsertProvider(w, r, principal, strings.TrimSpace(r.PathValue("providerId")))
}

func (h Handlers) upsertProvider(w http.ResponseWriter, r *http.Request, principal access.Principal, providerID string) {
	var req providerPayload
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if (kind != api.KindOIDC && kind != api.KindSAML && kind != api.KindLDAP) || strings.TrimSpace(req.Name) == "" {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	now := h.now().UnixMilli()
	saved, err := h.Store.UpsertProvider(r.Context(), api.Provider{
		ProviderID:       providerID,
		Kind:             kind,
		Preset:           strings.TrimSpace(req.Preset),
		Name:             strings.TrimSpace(req.Name),
		Enabled:          req.Enabled,
		IssuerURL:        strings.TrimSpace(req.IssuerURL),
		ClientID:         strings.TrimSpace(req.ClientID),
		ClientSecret:     req.ClientSecret,
		Scopes:           req.Scopes,
		RedirectURL:      strings.TrimSpace(req.RedirectURL),
		SAMLMetadataURL:  strings.TrimSpace(req.SAMLMetadataURL),
		SAMLIdPCertPEM:   req.SAMLIdPCertPEM,
		SAMLSSOURL:       strings.TrimSpace(req.SAMLSSOURL),
		SAMLEntityID:     strings.TrimSpace(req.SAMLEntityID),
		LDAPURL:          strings.TrimSpace(req.LDAPURL),
		LDAPBindDN:       strings.TrimSpace(req.LDAPBindDN),
		LDAPBindPassword: req.LDAPBindPassword,
		LDAPBaseDN:       strings.TrimSpace(req.LDAPBaseDN),
		LDAPUserFilter:   strings.TrimSpace(req.LDAPUserFilter),
		LDAPGroupFilter:  strings.TrimSpace(req.LDAPGroupFilter),
		LDAPUseTLS:       req.LDAPUseTLS,
		EmailClaim:       strings.TrimSpace(req.EmailClaim),
		NameClaim:        strings.TrimSpace(req.NameClaim),
		GroupsClaim:      strings.TrimSpace(req.GroupsClaim),
		DepartmentClaim:  strings.TrimSpace(req.DepartmentClaim),
		RoleMapping:      req.RoleMapping,
		AutoProvision:    req.AutoProvision,
		AllowedCIDRs:     req.AllowedCIDRs,
		UpdatedAt:        now,
	})
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditProviderUpsert,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("provider", saved.ProviderID),
		Outcome: audit.Succeeded,
	})
	if providerID == "" {
		h.Responder.Created(w, r, providerToView(saved))
		return
	}
	h.Responder.OK(w, r, providerToView(saved))
}

func (h Handlers) adminDeleteProvider(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	if err := h.Store.DeleteProvider(r.Context(), providerID); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditProviderDelete,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("provider", providerID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminTestProvider(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil {
		h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
		return
	}
	switch p.Kind {
	case api.KindLDAP:
		count, err := ldapclient.TestConnection(p)
		if err != nil {
			h.Responder.OK(w, r, map[string]any{"ok": false, "errorCode": "ldap_probe_failed"})
			return
		}
		h.Responder.OK(w, r, map[string]any{"ok": true, "sampleEntries": count})
	case api.KindOIDC:
		callbackURL := strings.TrimSpace(p.RedirectURL)
		if callbackURL == "" {
			callbackURL = fmt.Sprintf("%s/api/v1/auth/sso/%s/callback", h.publicOrigin(r.Context(), r), url.PathEscape(p.ProviderID))
		}
		if _, err := oidcBuildAuthURL(r.Context(), h.SafeHTTP, p, callbackURL, "probe", "probe"); err != nil {
			h.Responder.OK(w, r, map[string]any{"ok": false, "errorCode": "oidc_probe_failed"})
			return
		}
		h.Responder.OK(w, r, map[string]any{"ok": true})
	case api.KindSAML:
		origin := h.publicOrigin(r.Context(), r)
		if _, err := samlclient.BuildSP(p, origin+"/sp", origin+"/acs"); err != nil {
			h.Responder.OK(w, r, map[string]any{"ok": false, "errorCode": "saml_probe_failed"})
			return
		}
		h.Responder.OK(w, r, map[string]any{"ok": true})
	}
}

func (h Handlers) adminSyncLDAPProvider(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	p, err := h.Store.GetProvider(r.Context(), providerID)
	if err != nil || p.Kind != api.KindLDAP {
		h.writeErr(w, r, http.StatusNotFound, "federation.provider_not_found")
		return
	}
	usersSynced, groupsSynced, err := h.SyncSingleLDAPProvider(r.Context(), p, principal.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusBadGateway, "federation.ldap_failed")
		return
	}
	h.Responder.OK(w, r, map[string]any{"usersSynced": usersSynced, "groupsSynced": groupsSynced})
}

func (h Handlers) SyncSingleLDAPProvider(ctx context.Context, p api.Provider, actorID string) (int, int, error) {
	now := h.now().UnixMilli()
	snap, err := ldapclient.FetchDirectory(p)
	if err != nil {
		_ = h.Store.AppendSyncLog(ctx, api.SyncLog{
			Source: "ldap", Action: "directory_sync", Target: p.Name, Status: "error", Message: "ldap_sync_failed", CreatedAt: now,
		})
		return 0, 0, err
	}
	cfg := h.cfg(ctx)
	dnToAccount := map[string]string{}
	usersSynced := 0
	for _, u := range snap.Users {
		if h.Accounts == nil {
			break
		}
		acc, aerr := h.Accounts.EnsureFederatedAccount(ctx, api.FederatedProvisionInput{
			Email:       u.Email,
			Username:    u.Username,
			Nickname:    u.Name,
			Roles:       mapRoles(p.RoleMapping, u.Groups, cfg.DefaultSSORole),
			ActorID:     actorID,
			AllowCreate: true,
		})
		if aerr == nil {
			dnToAccount[u.DN] = acc.AccountID
			usersSynced++
		}
	}
	groupsSynced := 0
	if h.Teams != nil {
		for _, g := range snap.Groups {
			tid, terr := h.Teams.UpsertExternalTeam(ctx, api.ExternalTeamInput{
				ExternalID: p.ProviderID + ":" + g.DN,
				Source:     "ldap",
				Name:       g.Name,
				Kind:       "department",
				ActorID:    actorID,
				Now:        now,
			})
			if terr != nil {
				continue
			}
			var memberIDs []string
			for _, mdn := range g.MemberDNs {
				if aid, ok := dnToAccount[mdn]; ok {
					memberIDs = append(memberIDs, aid)
				}
			}
			_ = h.Teams.SyncExternalMembers(ctx, tid, memberIDs, actorID, now)
			groupsSynced++
		}
	}
	_ = h.Store.AppendSyncLog(ctx, api.SyncLog{
		Source:    "ldap",
		Action:    "directory_sync",
		Target:    p.Name,
		Status:    "ok",
		Message:   fmt.Sprintf("synced %d users and %d groups", usersSynced, groupsSynced),
		CreatedAt: now,
	})
	_ = audit.Emit(ctx, h.Audit, audit.Event{
		Action:  auditLDAPSync,
		Actor:   audit.Ref("actor", actorID),
		Object:  audit.Ref("provider", p.ProviderID),
		Outcome: audit.Succeeded,
	})
	return usersSynced, groupsSynced, nil
}

func (h Handlers) RunLDAPSyncAll(ctx context.Context) error {
	if h.Store == nil {
		return nil
	}
	cfg := h.cfg(ctx)
	if !cfg.SSOEnabled {
		return nil
	}
	providers, err := h.Store.ListProviders(ctx, true)
	if err != nil {
		return err
	}
	for _, p := range providers {
		if p.Kind == api.KindLDAP {
			_, _, _ = h.SyncSingleLDAPProvider(ctx, p, "system:ldap-scheduler")
		}
	}
	return nil
}

func (h Handlers) adminListSyncLogs(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	logs, err := h.Store.ListSyncLogs(r.Context(), limit)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(logs))
	for _, l := range logs {
		items = append(items, map[string]any{
			"logId":     l.LogID,
			"source":    l.Source,
			"action":    l.Action,
			"target":    l.Target,
			"status":    l.Status,
			"message":   l.Message,
			"createdAt": l.CreatedAt,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}
