package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/locales"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

var (
	auditAuthApprove  = audit.Define("sync.auth.approve")
	auditAuthDeny     = audit.Define("sync.auth.deny")
	auditAuthExchange = audit.Define("sync.auth.exchange")
)

var defaultDesktopAuthScopes = []string{
	"sync:pull",
	"sync:push",
	"spaces:read",
	"files:preview",
	"files:download",
	"history:restore",
	"profile:read",
}

var allowedDesktopAuthScopes = []string{
	"sync:pull",
	"sync:push",
	"spaces:read",
	"files:download",
	"files:preview",
	"files:write",
	"files:delete",
	"history:restore",
	"profile:read",
}

type createAuthSessionReq struct {
	DeviceName          string   `json:"deviceName"`
	Platform            string   `json:"platform,omitempty"`
	OSVersion           string   `json:"osVersion,omitempty"`
	Arch                string   `json:"arch,omitempty"`
	AppVersion          string   `json:"appVersion,omitempty"`
	RedirectURI         string   `json:"redirectUri,omitempty"`
	State               string   `json:"state,omitempty"`
	CodeChallenge       string   `json:"codeChallenge"`
	CodeChallengeMethod string   `json:"codeChallengeMethod"`
	Scopes              []string `json:"scopes,omitempty"`
}

type exchangeAuthReq struct {
	SessionID    string `json:"sessionId"`
	Code         string `json:"code"`
	CodeVerifier string `json:"codeVerifier"`
}

func (h Handlers) authStore() (api.AuthSessionStore, bool) {
	st, ok := h.Store.(api.AuthSessionStore)
	return st, ok && st != nil
}

func (h Handlers) admitAuthPublic(w http.ResponseWriter, r *http.Request) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Login, admission.Subject{})
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "desktop.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func validateLoopbackRedirectURI(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	if u.Path != "/callback" {
		return "", false
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		return "", false
	}
	if host != "127.0.0.1" && host != "::1" {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1024 || port > 65535 {
		return "", false
	}
	return u.String(), true
}

func isValidBase64URLToken(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~'
		if !ok {
			return false
		}
	}
	return true
}

func computeS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func hashAuthCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func generateAuthCode(rng io.Reader) (string, error) {
	if rng == nil {
		rng = rand.Reader
	}
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rng, buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (h Handlers) createAuthSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitAuthPublic(w, r)
	if !ok {
		return
	}
	defer release()

	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.DesktopSyncEnabled {
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
		return
	}
	if !cfg.AllowBrowserAuth {
		h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
		return
	}
	authSt, ok := h.authStore()
	if !ok || h.PATIssuer == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}

	var req createAuthSessionReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, req.AppVersion) {
		return
	}
	deviceName := strings.TrimSpace(req.DeviceName)
	if deviceName == "" || utf8.RuneCountInString(deviceName) > 120 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	redirectURI, validURI := validateLoopbackRedirectURI(req.RedirectURI)
	if !validURI {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	state := strings.TrimSpace(req.State)
	if redirectURI != "" && !isValidBase64URLToken(state, 16, 128) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.CodeChallengeMethod))
	challenge := strings.TrimSpace(req.CodeChallenge)
	if method != "S256" || !isValidBase64URLToken(challenge, 43, 128) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	scopes := req.Scopes
	if len(scopes) == 0 {
		scopes = defaultDesktopAuthScopes
	}
	normalizedScopes := make([]string, 0, len(scopes))
	for _, raw := range scopes {
		sc := strings.TrimSpace(raw)
		if sc == "" || !slices.Contains(allowedDesktopAuthScopes, sc) {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
			return
		}
		if !slices.Contains(normalizedScopes, sc) {
			normalizedScopes = append(normalizedScopes, sc)
		}
	}
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	if platform == "" {
		platform = "windows"
	}
	now := h.nowMs()
	exp := now + int64(cfg.AuthSessionTTLSeconds)*1000
	sess, err := authSt.CreateAuthSession(r.Context(), api.AuthSession{
		DeviceName:          deviceName,
		Platform:            platform,
		OSVersion:           strings.TrimSpace(req.OSVersion),
		Arch:                strings.TrimSpace(req.Arch),
		AppVersion:          strings.TrimSpace(req.AppVersion),
		RedirectURI:         redirectURI,
		State:               state,
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		Scopes:              normalizedScopes,
		Status:              api.AuthSessionPending,
		CreatedAt:           now,
		ExpiresAt:           exp,
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"sessionId":     sess.SessionID,
		"authorizePath": "/auth/desktop?session=" + url.QueryEscape(sess.SessionID),
		"scopes":        sess.Scopes,
		"expiresAt":     sess.ExpiresAt,
	})
}

func (h Handlers) getAuthSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if p.AuthMethod == access.AuthPAT {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.DesktopSyncEnabled {
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
		return
	}
	if !cfg.AllowBrowserAuth {
		h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
		return
	}
	authSt, ok := h.authStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	sess, err := authSt.GetAuthSession(r.Context(), sessionID, h.nowMs())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"sessionId":   sess.SessionID,
		"deviceName":  sess.DeviceName,
		"platform":    sess.Platform,
		"osVersion":   sess.OSVersion,
		"arch":        sess.Arch,
		"appVersion":  sess.AppVersion,
		"scopes":      sess.Scopes,
		"status":      sess.Status,
		"hasCallback": sess.RedirectURI != "",
		"expiresAt":   sess.ExpiresAt,
	})
}

func (h Handlers) approveAuthSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if p.AuthMethod == access.AuthPAT {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.DesktopSyncEnabled {
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
		return
	}
	if !cfg.AllowBrowserAuth {
		h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
		return
	}
	authSt, ok := h.authStore()
	if !ok || h.PATIssuer == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}

	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	code, err := generateAuthCode(h.Random)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}
	sess, err := authSt.ApproveAuthSession(r.Context(), sessionID, p.AccountID, p.UID, hashAuthCode(code), h.nowMs())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}

	redirectURL := ""
	if sess.RedirectURI != "" {
		q := url.Values{}
		q.Set("code", code)
		q.Set("state", sess.State)
		q.Set("session", sess.SessionID)
		redirectURL = sess.RedirectURI + "?" + q.Encode()
	}

	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAuthApprove,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_auth_session", sess.SessionID),
		Outcome: audit.Succeeded,
	})

	h.Responder.OK(w, r, map[string]any{
		"sessionId":   sess.SessionID,
		"status":      sess.Status,
		"redirectUrl": redirectURL,
		"manualCode":  code,
		"expiresAt":   sess.ExpiresAt,
	})
}

func (h Handlers) denyAuthSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if p.AuthMethod == access.AuthPAT {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	authSt, ok := h.authStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if err := authSt.DenyAuthSession(r.Context(), sessionID, p.AccountID, h.nowMs()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAuthDeny,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_auth_session", sessionID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"sessionId": sessionID,
		"status":    api.AuthSessionDenied,
	})
}

func (h Handlers) exchangeAuthSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitAuthPublic(w, r)
	if !ok {
		return
	}
	defer release()

	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.DesktopSyncEnabled {
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
		return
	}
	if !cfg.AllowBrowserAuth {
		h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
		return
	}
	authSt, ok := h.authStore()
	if !ok || h.PATIssuer == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		return
	}

	var req exchangeAuthReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	sessionID := strings.TrimSpace(req.SessionID)
	code := strings.TrimSpace(req.Code)
	verifier := strings.TrimSpace(req.CodeVerifier)
	if sessionID == "" || code == "" || !isValidBase64URLToken(verifier, 43, 128) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}

	now := h.nowMs()
	// Verify PKCE S256 challenge before atomically consuming the one-time code.
	sess, err := authSt.GetAuthSession(r.Context(), sessionID, now)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	if sess.Status != api.AuthSessionApproved {
		h.writeErr(w, r, http.StatusUnauthorized, "desktop.auth_code_invalid", nil)
		return
	}
	expectedChallenge := computeS256Challenge(verifier)
	if subtle.ConstantTimeCompare([]byte(expectedChallenge), []byte(sess.CodeChallenge)) != 1 {
		h.writeErr(w, r, http.StatusUnauthorized, "desktop.auth_code_invalid", nil)
		return
	}

	consumed, err := authSt.ConsumeAuthSession(r.Context(), sessionID, hashAuthCode(code), now)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}

	tokenName := "Kanri Desktop (" + consumed.DeviceName + ")"
	if utf8.RuneCountInString(tokenName) > 80 {
		runes := []rune(tokenName)
		tokenName = string(runes[:80])
	}
	issued, err := h.PATIssuer.IssueForAccount(r.Context(), api.PATIssueInput{
		AccountID:     consumed.AccountID,
		UID:           consumed.UID,
		Name:          tokenName,
		Scopes:        consumed.Scopes,
		ExpiresInDays: cfg.DesktopTokenExpiryDays,
		Now:           now,
	})
	if err != nil {
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "disabled"):
			h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
		case strings.Contains(msg, "limit"):
			h.writeErr(w, r, http.StatusConflict, "desktop.limit_reached", nil)
		case strings.Contains(msg, "scope") || strings.Contains(msg, "invalid"):
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		default:
			h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
		}
		return
	}

	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAuthExchange,
		Actor:   audit.UUID(consumed.AccountID),
		Object:  audit.Ref("sync_auth_session", consumed.SessionID),
		Outcome: audit.Succeeded,
	})

	h.Responder.OK(w, r, map[string]any{
		"token":       issued.RawToken,
		"tokenId":     issued.TokenID,
		"tokenPrefix": issued.TokenPrefix,
		"scopes":      issued.Scopes,
		"expiresAt":   issued.ExpiresAt,
		"accountId":   consumed.AccountID,
		"uid":         consumed.UID,
	})
}
