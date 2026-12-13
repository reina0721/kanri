package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/service"
)

var (
	auditPasskeyRegister = audit.Define("identity.passkey.register")
	auditPasskeyDelete   = audit.Define("identity.passkey.delete")
	auditPasskeyLogin    = audit.Define("identity.passkey.login")
	auditPasskeyStepUp   = audit.Define("security.stepup.passkey")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type CookiePolicy interface {
	SetSessionForRequest(w http.ResponseWriter, r *http.Request, rawToken string, ttl time.Duration)
}

type Handlers struct {
	Store       api.Store
	Accounts    api.AccountsProvisioning
	StepUpGrant api.DLPStepUpGranter
	Guard       Guard
	Cookies     CookiePolicy
	Responder   transport.Responder
	Audit       audit.Recorder
	Clock       clock.Source
	Random      io.Reader
	RuntimeCfg  runtimecfg.Reader
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/me/passkeys/register/begin", Handle: h.Guard.RequireActiveSession(h.registerBegin)},
		{Method: http.MethodPost, Path: "/api/v1/me/passkeys/register/finish", Handle: h.Guard.RequireActiveSession(h.registerFinish)},
		{Method: http.MethodGet, Path: "/api/v1/me/passkeys", Handle: h.Guard.RequireSession(h.listMine)},
		{Method: http.MethodDelete, Path: "/api/v1/me/passkeys/{credentialId}", Handle: h.Guard.RequireActiveSession(h.deleteMine)},
		{Method: http.MethodPost, Path: "/api/v1/auth/passkey/login/begin", Handle: http.HandlerFunc(h.loginBegin)},
		{Method: http.MethodPost, Path: "/api/v1/auth/passkey/login/finish", Handle: http.HandlerFunc(h.loginFinish)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/passkey/begin", Handle: h.Guard.RequireActiveSession(h.stepUpBegin)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/passkey/finish", Handle: h.Guard.RequireActiveSession(h.stepUpFinish)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "passkeys"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) now() time.Time { return clock.Now(h.Clock) }

func (h Handlers) randID() string {
	src := h.Random
	if src == nil {
		src = rand.Reader
	}
	b := make([]byte, 20)
	_, _ = io.ReadFull(src, b)
	return hex.EncodeToString(b)
}

func (h Handlers) cfg(ctx context.Context) cfgpkg.Settings {
	return cfgpkg.Load(ctx, h.RuntimeCfg)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) GetPublicPasskeyInfo(ctx context.Context) (api.PublicPasskeyInfo, error) {
	cfg := h.cfg(ctx)
	return api.PublicPasskeyInfo{
		Enabled:          cfg.Enabled,
		UserVerification: cfg.UserVerification,
	}, nil
}

func buildWebAuthnFromRequest(cfg cfgpkg.Settings, r *http.Request) (*webauthn.WebAuthn, error) {
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	scheme := "https"
	if r.TLS == nil {
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fwd != "" {
			scheme = fwd
		} else {
			scheme = "http"
		}
	}
	return service.BuildWebAuthn(cfg, host, strings.TrimSpace(r.Header.Get("Origin")), scheme)
}

func (h Handlers) loadUser(ctx context.Context, accountID string) (service.WebAuthnUser, error) {
	creds, err := h.Store.ListCredentialsByAccount(ctx, accountID)
	if err != nil {
		return service.WebAuthnUser{}, err
	}
	email := accountID
	if h.Accounts != nil {
		if acc, ok, err := h.Accounts.LookupAccountByID(ctx, accountID); err == nil && ok && acc.Email != "" {
			email = acc.Email
		}
	}
	return service.WebAuthnUser{AccountID: accountID, Email: email, DisplayName: email, Creds: creds}, nil
}

func (h Handlers) registerBegin(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.disabled")
		return
	}
	user, err := h.loadUser(r.Context(), principal.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	if len(user.Creds) >= cfg.MaxCredentialsPerUser {
		h.writeErr(w, r, http.StatusConflict, "passkeys.limit_reached")
		return
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	opts, rawSession, err := service.BeginRegistration(wa, user)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	now := h.now()
	cid := h.randID()
	if err := h.Store.SaveChallenge(r.Context(), api.Challenge{
		ChallengeID: cid,
		Kind:        api.ChallengeRegister,
		AccountID:   principal.AccountID,
		SessionJSON: rawSession,
		CreatedAt:   now.UnixMilli(),
		ExpiresAt:   now.Add(5 * time.Minute).UnixMilli(),
	}); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"challengeId": cid,
		"options":     opts,
	})
}

func (h Handlers) registerFinish(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.disabled")
		return
	}
	var req struct {
		ChallengeID string          `json:"challengeId"`
		Name        string          `json:"name"`
		Credential  json.RawMessage `json:"credential"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	ch, err := h.Store.ConsumeChallenge(r.Context(), req.ChallengeID, h.now().UnixMilli())
	if err != nil || ch.Kind != api.ChallengeRegister || ch.AccountID != principal.AccountID {
		h.writeErr(w, r, http.StatusBadRequest, "passkeys.challenge_invalid")
		return
	}
	user, err := h.loadUser(r.Context(), principal.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	cred, err := service.FinishRegistration(wa, user, ch.SessionJSON, req.Credential, req.Name, h.now().UnixMilli())
	if err != nil {
		h.writeErr(w, r, http.StatusBadRequest, "passkeys.verify_failed")
		return
	}
	if err := h.Store.SaveCredential(r.Context(), cred); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPasskeyRegister,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("passkey", cred.CredentialID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, credView(cred))
}

func credView(c api.Credential) map[string]any {
	return map[string]any{
		"credentialId":   c.CredentialID,
		"name":           c.Name,
		"transports":     c.Transports,
		"backupEligible": c.BackupEligible,
		"backupState":    c.BackupState,
		"createdAt":      c.CreatedAt,
		"lastUsedAt":     c.LastUsedAt,
	}
}

func (h Handlers) listMine(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	creds, err := h.Store.ListCredentialsByAccount(r.Context(), principal.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(creds))
	for _, c := range creds {
		items = append(items, credView(c))
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) deleteMine(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	credID := strings.TrimSpace(r.PathValue("credentialId"))
	if err := h.Store.DeleteCredential(r.Context(), principal.AccountID, credID); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "passkeys.not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPasskeyDelete,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("passkey", credID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) loginBegin(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.disabled")
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var user *service.WebAuthnUser
	accountID := ""
	if email := strings.ToLower(strings.TrimSpace(req.Email)); email != "" && h.Accounts != nil {
		if acc, ok, err := h.Accounts.LookupAccountByEmail(r.Context(), email); err == nil && ok {
			if u, uerr := h.loadUser(r.Context(), acc.AccountID); uerr == nil && len(u.Creds) > 0 {
				user = &u
				accountID = acc.AccountID
			}
		}
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	opts, rawSession, err := service.BeginLogin(wa, user)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	now := h.now()
	cid := h.randID()
	if err := h.Store.SaveChallenge(r.Context(), api.Challenge{
		ChallengeID: cid,
		Kind:        api.ChallengeLogin,
		AccountID:   accountID,
		SessionJSON: rawSession,
		CreatedAt:   now.UnixMilli(),
		ExpiresAt:   now.Add(5 * time.Minute).UnixMilli(),
	}); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"challengeId": cid,
		"options":     opts,
	})
}

func (h Handlers) loginFinish(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.disabled")
		return
	}
	var req struct {
		ChallengeID string          `json:"challengeId"`
		Credential  json.RawMessage `json:"credential"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	ch, err := h.Store.ConsumeChallenge(r.Context(), req.ChallengeID, h.now().UnixMilli())
	if err != nil || ch.Kind != api.ChallengeLogin {
		h.writeErr(w, r, http.StatusBadRequest, "passkeys.challenge_invalid")
		return
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	var user *service.WebAuthnUser
	if ch.AccountID != "" {
		u, uerr := h.loadUser(r.Context(), ch.AccountID)
		if uerr == nil {
			user = &u
		}
	}
	discover := func(_, userHandle []byte) (webauthn.User, error) {
		u, uerr := h.loadUser(r.Context(), string(userHandle))
		if uerr != nil {
			return nil, uerr
		}
		return u, nil
	}
	accountID, credID, signCount, err := service.FinishLogin(wa, ch.SessionJSON, req.Credential, user, discover)
	if err != nil {
		h.writeErr(w, r, http.StatusUnauthorized, "passkeys.verify_failed")
		return
	}
	if h.Accounts == nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	acc, found, err := h.Accounts.LookupAccountByID(r.Context(), accountID)
	if err != nil || !found {
		h.writeErr(w, r, http.StatusUnauthorized, "passkeys.verify_failed")
		return
	}
	if acc.Banned {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.account_banned")
		return
	}
	_ = h.Store.UpdateCredentialUsage(r.Context(), credID, signCount, h.now().UnixMilli())

	sess, err := h.Accounts.IssueInteractiveSession(r.Context(), acc.AccountID, r.UserAgent())
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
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
		Action:  auditPasskeyLogin,
		Actor:   audit.UUID(acc.AccountID),
		Object:  audit.Ref("passkey", credID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"accountId": sess.AccountID,
		"uid":       sess.UID,
		"sessionId": sess.SessionID,
		"factor":    "passkey",
		"expiresAt": time.UnixMilli(sess.ExpiresAt).UTC().Format(time.RFC3339),
	})
}

func (h Handlers) stepUpBegin(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled || !cfg.AllowStepUp {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.stepup_disabled")
		return
	}
	user, err := h.loadUser(r.Context(), principal.AccountID)
	if err != nil || len(user.Creds) == 0 {
		h.writeErr(w, r, http.StatusNotFound, "passkeys.not_found")
		return
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	opts, rawSession, err := service.BeginLogin(wa, &user)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	now := h.now()
	cid := h.randID()
	if err := h.Store.SaveChallenge(r.Context(), api.Challenge{
		ChallengeID: cid,
		Kind:        api.ChallengeStepUp,
		AccountID:   principal.AccountID,
		SessionJSON: rawSession,
		CreatedAt:   now.UnixMilli(),
		ExpiresAt:   now.Add(5 * time.Minute).UnixMilli(),
	}); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"challengeId": cid,
		"options":     opts,
	})
}

func (h Handlers) stepUpFinish(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.Enabled || !cfg.AllowStepUp {
		h.writeErr(w, r, http.StatusForbidden, "passkeys.stepup_disabled")
		return
	}
	var req struct {
		ChallengeID string          `json:"challengeId"`
		Credential  json.RawMessage `json:"credential"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	ch, err := h.Store.ConsumeChallenge(r.Context(), req.ChallengeID, h.now().UnixMilli())
	if err != nil || ch.Kind != api.ChallengeStepUp || ch.AccountID != principal.AccountID {
		h.writeErr(w, r, http.StatusBadRequest, "passkeys.challenge_invalid")
		return
	}
	user, err := h.loadUser(r.Context(), principal.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	wa, err := buildWebAuthnFromRequest(cfg, r)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "passkeys.internal_error")
		return
	}
	_, credID, signCount, err := service.FinishLogin(wa, ch.SessionJSON, req.Credential, &user, nil)
	if err != nil {
		h.writeErr(w, r, http.StatusUnauthorized, "passkeys.verify_failed")
		return
	}
	_ = h.Store.UpdateCredentialUsage(r.Context(), credID, signCount, h.now().UnixMilli())

	expiresAt := h.now().Add(15 * time.Minute).UnixMilli()
	if h.StepUpGrant != nil {
		if res, gerr := h.StepUpGrant.IssueStepUpGrant(r.Context(), principal.AccountID, "passkey"); gerr == nil && res.Granted {
			expiresAt = res.ExpiresAt
		}
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPasskeyStepUp,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("passkey", credID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"verified":  true,
		"method":    "passkey",
		"expiresAt": expiresAt,
	})
}
