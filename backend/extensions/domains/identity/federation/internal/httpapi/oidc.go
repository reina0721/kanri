package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	"golang.org/x/oauth2"
)

type SafeHTTPClient interface {
	Do(*http.Request) (*http.Response, error)
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type presetTemplateDTO struct {
	Preset        string   `json:"preset"`
	Label         string   `json:"label"`
	Kind          string   `json:"kind"`
	DefaultIssuer string   `json:"defaultIssuer,omitempty"`
	Scopes        []string `json:"scopes,omitempty"`
	EmailClaim    string   `json:"emailClaim"`
	NameClaim     string   `json:"nameClaim"`
	GroupsClaim   string   `json:"groupsClaim"`
}

func oidcPresets() []presetTemplateDTO {
	return []presetTemplateDTO{
		{Preset: "feishu", Label: "Feishu / Lark", Kind: api.KindOIDC, DefaultIssuer: "https://open.feishu.cn", Scopes: []string{"openid", "email", "profile"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "dingtalk", Label: "DingTalk", Kind: api.KindOIDC, DefaultIssuer: "https://login.dingtalk.com", Scopes: []string{"openid", "email", "profile"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "wecom", Label: "WeCom (Enterprise WeChat)", Kind: api.KindOIDC, DefaultIssuer: "https://qyapi.weixin.qq.com", Scopes: []string{"openid", "email", "profile"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "okta", Label: "Okta", Kind: api.KindOIDC, DefaultIssuer: "https://{domain}.okta.com/oauth2/default", Scopes: []string{"openid", "email", "profile", "groups"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "entra_id", Label: "Microsoft Entra ID (Azure AD)", Kind: api.KindOIDC, DefaultIssuer: "https://login.microsoftonline.com/{tenantId}/v2.0", Scopes: []string{"openid", "email", "profile"}, EmailClaim: "preferred_username", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "keycloak", Label: "Keycloak", Kind: api.KindOIDC, DefaultIssuer: "https://{host}/realms/{realm}", Scopes: []string{"openid", "email", "profile", "roles"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "google", Label: "Google Workspace", Kind: api.KindOIDC, DefaultIssuer: "https://accounts.google.com", Scopes: []string{"openid", "email", "profile"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
		{Preset: "custom", Label: "Custom OIDC / SAML 2.0 / LDAP", Kind: api.KindOIDC, Scopes: []string{"openid", "email", "profile"}, EmailClaim: "email", NameClaim: "name", GroupsClaim: "groups"},
	}
}

type safeRoundTripper struct {
	safe         SafeHTTPClient
	allowedCIDRs []string
}

func (rt safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.safe == nil {
		return nil, errors.New("outbound safe HTTP client unavailable")
	}
	if len(rt.allowedCIDRs) > 0 {
		return rt.safe.DoWithPolicy(req, rt.allowedCIDRs, false)
	}
	return rt.safe.Do(req)
}

func oidcClientContext(ctx context.Context, safe SafeHTTPClient, allowedCIDRs []string) (context.Context, error) {
	if safe == nil {
		return nil, errors.New("outbound safe HTTP client unavailable for OIDC")
	}
	c := &http.Client{
		Transport: safeRoundTripper{safe: safe, allowedCIDRs: allowedCIDRs},
		Timeout:   15 * time.Second,
	}
	return gooidc.ClientContext(ctx, c), nil
}

type oidcClaims struct {
	Subject    string
	Email      string
	Name       string
	Groups     []string
	Department string
	Raw        map[string]any
}

func oidcBuildAuthURL(ctx context.Context, safe SafeHTTPClient, p api.Provider, redirectURL, state, nonce string) (string, error) {
	if strings.TrimSpace(p.IssuerURL) == "" || strings.TrimSpace(p.ClientID) == "" {
		return "", fmt.Errorf("%w: oidc issuerUrl and clientId are required", api.ErrInvalidInput)
	}
	octx, err := oidcClientContext(ctx, safe, p.AllowedCIDRs)
	if err != nil {
		return "", err
	}
	provider, err := gooidc.NewProvider(octx, strings.TrimSpace(p.IssuerURL))
	if err != nil {
		return "", fmt.Errorf("oidc discovery failed: %w", err)
	}
	scopes := p.Scopes
	if len(scopes) == 0 {
		scopes = []string{gooidc.ScopeOpenID, "email", "profile"}
	}
	cfg := oauth2.Config{
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		RedirectURL:  redirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}
	return cfg.AuthCodeURL(state, gooidc.Nonce(nonce)), nil
}

func oidcExchangeAndVerify(ctx context.Context, safe SafeHTTPClient, p api.Provider, redirectURL, code, expectedNonce string) (oidcClaims, error) {
	octx, err := oidcClientContext(ctx, safe, p.AllowedCIDRs)
	if err != nil {
		return oidcClaims{}, err
	}
	provider, err := gooidc.NewProvider(octx, strings.TrimSpace(p.IssuerURL))
	if err != nil {
		return oidcClaims{}, fmt.Errorf("oidc discovery failed: %w", err)
	}
	scopes := p.Scopes
	if len(scopes) == 0 {
		scopes = []string{gooidc.ScopeOpenID, "email", "profile"}
	}
	cfg := oauth2.Config{
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		RedirectURL:  redirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}
	tok, err := cfg.Exchange(octx, code)
	if err != nil {
		return oidcClaims{}, fmt.Errorf("%w: token exchange failed: %v", api.ErrUnauthorized, err)
	}
	rawIDToken, ok := tok.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawIDToken) == "" {
		return oidcClaims{}, fmt.Errorf("%w: missing id_token", api.ErrUnauthorized)
	}
	verifier := provider.Verifier(&gooidc.Config{ClientID: p.ClientID})
	idToken, err := verifier.Verify(octx, rawIDToken)
	if err != nil {
		return oidcClaims{}, fmt.Errorf("%w: id_token verification failed: %v", api.ErrUnauthorized, err)
	}
	if expectedNonce != "" && idToken.Nonce != "" && idToken.Nonce != expectedNonce {
		return oidcClaims{}, fmt.Errorf("%w: oidc nonce mismatch", api.ErrUnauthorized)
	}
	raw := map[string]any{}
	if err := idToken.Claims(&raw); err != nil {
		return oidcClaims{}, fmt.Errorf("%w: parse claims failed: %v", api.ErrUnauthorized, err)
	}
	return extractOIDCClaims(p, idToken.Subject, raw), nil
}

func extractOIDCClaims(p api.Provider, subject string, raw map[string]any) oidcClaims {
	emailKey := strings.TrimSpace(p.EmailClaim)
	if emailKey == "" {
		emailKey = "email"
	}
	nameKey := strings.TrimSpace(p.NameClaim)
	if nameKey == "" {
		nameKey = "name"
	}
	groupsKey := strings.TrimSpace(p.GroupsClaim)
	if groupsKey == "" {
		groupsKey = "groups"
	}
	deptKey := strings.TrimSpace(p.DepartmentClaim)
	if deptKey == "" {
		deptKey = "department"
	}
	email := oidcStringClaim(raw, emailKey)
	if email == "" {
		email = oidcStringClaim(raw, "preferred_username")
	}
	name := oidcStringClaim(raw, nameKey)
	if name == "" {
		name = oidcStringClaim(raw, "nickname")
	}
	return oidcClaims{
		Subject:    subject,
		Email:      strings.ToLower(strings.TrimSpace(email)),
		Name:       strings.TrimSpace(name),
		Groups:     oidcStringSliceClaim(raw, groupsKey),
		Department: strings.TrimSpace(oidcStringClaim(raw, deptKey)),
		Raw:        raw,
	}
}

func oidcStringClaim(m map[string]any, key string) string {
	if m == nil || key == "" {
		return ""
	}
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func oidcStringSliceClaim(m map[string]any, key string) []string {
	if m == nil || key == "" {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch typed := v.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		if strings.TrimSpace(typed) != "" {
			return []string{strings.TrimSpace(typed)}
		}
	}
	return nil
}
