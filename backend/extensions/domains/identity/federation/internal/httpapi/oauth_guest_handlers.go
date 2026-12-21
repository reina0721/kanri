package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/store"
)

// --- Controlled External Guests ---

func emailDomain(email string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(email)), "@")
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

func isAllowedGuestDomain(domain string, allowlist []string) bool {
	if domain == "" {
		return false
	}
	if len(allowlist) == 0 {
		return true
	}
	for _, allowed := range allowlist {
		if strings.EqualFold(domain, strings.TrimSpace(allowed)) {
			return true
		}
	}
	return false
}

func guestToView(g api.GuestAccount) map[string]any {
	return map[string]any{
		"guestId":    g.GuestID,
		"accountId":  g.AccountID,
		"uid":        g.UID,
		"email":      g.Email,
		"domain":     g.Domain,
		"nickname":   g.Nickname,
		"invitedBy":  g.InvitedBy,
		"spaceIds":   g.SpaceIDs,
		"requireMfa": g.RequireMFA,
		"status":     g.Status,
		"expiresAt":  g.ExpiresAt,
		"createdAt":  g.CreatedAt,
		"updatedAt":  g.UpdatedAt,
	}
}

func (h Handlers) adminListGuests(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	list, err := h.Store.ListGuests(r.Context())
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(list))
	for _, g := range list {
		items = append(items, guestToView(g))
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func normalizeGuestSpaceIDs(raw []string) ([]string, bool) {
	if len(raw) > 100 {
		return nil, false
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || len(trimmed) > 128 || strings.ContainsAny(trimmed, " \t\r\n") {
			return nil, false
		}
		if _, dup := seen[trimmed]; !dup {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out, true
}

func (h Handlers) adminCreateGuest(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.GuestsEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.guest_disabled")
		return
	}
	var req struct {
		Email      string   `json:"email"`
		Nickname   string   `json:"nickname"`
		SpaceIDs   []string `json:"spaceIds"`
		ExpiryDays int      `json:"expiryDays"`
		RequireMFA *bool    `json:"requireMfa"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	dom := emailDomain(email)
	if email == "" || dom == "" {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	spaceIDs, okSpaces := normalizeGuestSpaceIDs(req.SpaceIDs)
	if !okSpaces {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	if !isAllowedGuestDomain(dom, cfg.GuestAllowedDomains) {
		h.writeErr(w, r, http.StatusForbidden, "federation.guest_domain_denied")
		return
	}
	days := req.ExpiryDays
	if days <= 0 || days > cfg.GuestMaxExpiryDays {
		days = cfg.GuestMaxExpiryDays
	}
	requireMFA := cfg.GuestRequireMFA
	if req.RequireMFA != nil {
		requireMFA = *req.RequireMFA || cfg.GuestRequireMFA
	}
	if h.Accounts == nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	acc, err := h.Accounts.EnsureFederatedAccount(r.Context(), api.FederatedProvisionInput{
		Email:       email,
		Nickname:    strings.TrimSpace(req.Nickname),
		Roles:       []string{"user"},
		ActorID:     principal.AccountID,
		AllowCreate: true,
	})
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	now := h.now()
	guest, err := h.Store.CreateGuest(r.Context(), api.GuestAccount{
		AccountID:  acc.AccountID,
		UID:        acc.UID,
		Email:      email,
		Domain:     dom,
		Nickname:   strings.TrimSpace(req.Nickname),
		InvitedBy:  principal.AccountID,
		SpaceIDs:   spaceIDs,
		RequireMFA: requireMFA,
		Status:     api.GuestStatusActive,
		ExpiresAt:  now.Add(time.Duration(days) * 24 * time.Hour).UnixMilli(),
		CreatedAt:  now.UnixMilli(),
		UpdatedAt:  now.UnixMilli(),
	})
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditGuestCreate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("guest", guest.GuestID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, guestToView(guest))
}

func (h Handlers) adminUpdateGuest(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	guestID := strings.TrimSpace(r.PathValue("guestId"))
	guest, err := h.Store.GetGuest(r.Context(), guestID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.guest_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	var req struct {
		SpaceIDs   []string `json:"spaceIds"`
		ExtendDays int      `json:"extendDays"`
		RequireMFA *bool    `json:"requireMfa"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	cfg := h.cfg(r.Context())
	now := h.now()
	if guest.Status == api.GuestStatusRevoked {
		h.writeErr(w, r, http.StatusConflict, "federation.invalid_input")
		return
	}
	if req.SpaceIDs != nil {
		spaceIDs, okSpaces := normalizeGuestSpaceIDs(req.SpaceIDs)
		if !okSpaces {
			h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
			return
		}
		guest.SpaceIDs = spaceIDs
	}
	if req.ExtendDays > 0 {
		days := req.ExtendDays
		if days > cfg.GuestMaxExpiryDays {
			days = cfg.GuestMaxExpiryDays
		}
		guest.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour).UnixMilli()
		if guest.Status == api.GuestStatusExpired && h.Accounts != nil {
			// Best-effort account reactivation when extending an expired guest window.
			_ = h.Accounts.ReactivateAccount(r.Context(), guest.AccountID, principal.AccountID)
			guest.Status = api.GuestStatusActive
		}
	}
	if req.RequireMFA != nil {
		guest.RequireMFA = *req.RequireMFA || cfg.GuestRequireMFA
	} else if cfg.GuestRequireMFA {
		guest.RequireMFA = true
	}
	guest.UpdatedAt = now.UnixMilli()
	updated, err := h.Store.UpdateGuest(r.Context(), guest)
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	h.Responder.OK(w, r, guestToView(updated))
}

func (h Handlers) adminRevokeGuest(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	guestID := strings.TrimSpace(r.PathValue("guestId"))
	guest, err := h.Store.GetGuest(r.Context(), guestID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.guest_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	guest.Status = api.GuestStatusRevoked
	guest.UpdatedAt = h.now().UnixMilli()
	if _, err := h.Store.UpdateGuest(r.Context(), guest); err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = h.offboardAccountAtomic(r.Context(), guest.AccountID, "guest_revoked", principal.AccountID)
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditGuestRevoke,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("guest", guestID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) RunGuestExpirySweep(ctx context.Context) (int, error) {
	if h.Store == nil {
		return 0, nil
	}
	now := h.now().UnixMilli()
	expired, err := h.Store.ListExpiredActiveGuests(ctx, now)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, g := range expired {
		g.Status = api.GuestStatusExpired
		g.UpdatedAt = now
		if _, err := h.Store.UpdateGuest(ctx, g); err == nil {
			_ = h.offboardAccountAtomic(ctx, g.AccountID, "guest_expired", "system:guest-expiry")
			count++
		}
	}
	return count, nil
}

// --- OAuth 2.0 Service Accounts (Client Credentials Grant) ---

func serviceAccountToView(sa api.ServiceAccount) map[string]any {
	return map[string]any{
		"serviceAccountId": sa.ServiceAccountID,
		"name":             sa.Name,
		"description":      sa.Description,
		"clientId":         sa.ClientID,
		"secretPrefix":     sa.SecretPrefix,
		"scopes":           sa.Scopes,
		"enabled":          sa.Enabled,
		"createdBy":        sa.CreatedBy,
		"lastUsedAt":       sa.LastUsedAt,
		"createdAt":        sa.CreatedAt,
		"revokedAt":        sa.RevokedAt,
	}
}

func (h Handlers) adminListServiceAccounts(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	list, err := h.Store.ListServiceAccounts(r.Context())
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(list))
	for _, sa := range list {
		items = append(items, serviceAccountToView(sa))
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) adminCreateServiceAccount(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	cfg := h.cfg(r.Context())
	if !cfg.ServiceAccountsEnabled {
		h.writeErr(w, r, http.StatusForbidden, "federation.sa_disabled")
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Scopes      []string `json:"scopes"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" || len(req.Scopes) == 0 {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	clientID := "sa_" + h.randHex(12)
	clientSecret := "kr_sec_" + h.randHex(24)
	created, err := h.Store.CreateServiceAccount(r.Context(), api.ServiceAccount{
		Name:         strings.TrimSpace(req.Name),
		Description:  strings.TrimSpace(req.Description),
		ClientID:     clientID,
		SecretHash:   store.HashToken(clientSecret),
		SecretPrefix: clientSecret[:12],
		Scopes:       req.Scopes,
		Enabled:      true,
		CreatedBy:    principal.AccountID,
		CreatedAt:    h.now().UnixMilli(),
	})
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSACreate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("service_account", created.ServiceAccountID),
		Outcome: audit.Succeeded,
	})
	view := serviceAccountToView(created)
	view["clientSecret"] = clientSecret // returned once
	h.Responder.Created(w, r, view)
}

func (h Handlers) adminRotateServiceAccountSecret(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	saID := strings.TrimSpace(r.PathValue("saId"))
	newSecret := "kr_sec_" + h.randHex(24)
	if err := h.Store.RotateServiceAccountSecret(r.Context(), saID, store.HashToken(newSecret), newSecret[:12], h.now().UnixMilli()); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.sa_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSARotate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("service_account", saID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"serviceAccountId": saID,
		"secretPrefix":     newSecret[:12],
		"clientSecret":     newSecret,
	})
}

func (h Handlers) adminRevokeServiceAccount(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	saID := strings.TrimSpace(r.PathValue("saId"))
	if err := h.Store.RevokeServiceAccount(r.Context(), saID, h.now().UnixMilli()); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.sa_not_found")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSARevoke,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("service_account", saID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) oauthToken(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg(r.Context())
	if !cfg.ServiceAccountsEnabled {
		writeOAuthErr(w, http.StatusForbidden, "access_denied", "OAuth 2.0 service accounts are disabled")
		return
	}
	var grantType, clientID, clientSecret, requestedScope string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var body struct {
			GrantType    string `json:"grant_type"`
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
			Scope        string `json:"scope"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeOAuthErr(w, http.StatusBadRequest, "invalid_request", "malformed JSON body")
			return
		}
		grantType, clientID, clientSecret, requestedScope = body.GrantType, body.ClientID, body.ClientSecret, body.Scope
	} else {
		_ = r.ParseForm()
		grantType = r.FormValue("grant_type")
		clientID = r.FormValue("client_id")
		clientSecret = r.FormValue("client_secret")
		requestedScope = r.FormValue("scope")
	}
	if basicID, basicSec, ok := r.BasicAuth(); ok && clientID == "" {
		clientID, clientSecret = basicID, basicSec
	}
	if grantType != "client_credentials" {
		writeOAuthErr(w, http.StatusBadRequest, "unsupported_grant_type", "only client_credentials is supported")
		return
	}
	sa, found, err := h.Store.FindServiceAccountByClientID(r.Context(), clientID)
	if err != nil || !found {
		writeOAuthErr(w, http.StatusUnauthorized, "invalid_client", "invalid client credentials")
		return
	}
	providedHash := store.HashToken(clientSecret)
	if subtle.ConstantTimeCompare([]byte(providedHash), []byte(sa.SecretHash)) != 1 {
		writeOAuthErr(w, http.StatusUnauthorized, "invalid_client", "invalid client credentials")
		return
	}

	grantedScopes := intersectScopes(sa.Scopes, requestedScope)
	if len(grantedScopes) == 0 {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_scope", "requested scopes exceed service account permissions")
		return
	}

	now := h.now()
	ttlSec := cfg.OAuthTokenTTLSeconds
	rawToken := api.ServiceTokenPrefix + h.randHex(28)
	if err := h.Store.SaveServiceToken(r.Context(), api.ServiceToken{
		ServiceAccountID: sa.ServiceAccountID,
		TokenHash:        store.HashToken(rawToken),
		Scopes:           grantedScopes,
		CreatedAt:        now.UnixMilli(),
		ExpiresAt:        now.Add(time.Duration(ttlSec) * time.Second).UnixMilli(),
	}); err != nil {
		writeOAuthErr(w, http.StatusInternalServerError, "server_error", "failed to persist token")
		return
	}
	_ = h.Store.TouchServiceAccount(r.Context(), sa.ServiceAccountID, now.UnixMilli())

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": rawToken,
		"token_type":   "Bearer",
		"expires_in":   ttlSec,
		"scope":        strings.Join(grantedScopes, " "),
	})
}

func writeOAuthErr(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":             code,
		"error_description": desc,
	})
}

func intersectScopes(allowed []string, requestedRaw string) []string {
	reqFields := strings.Fields(strings.TrimSpace(requestedRaw))
	if len(reqFields) == 0 {
		return append([]string(nil), allowed...)
	}
	allowSet := map[string]struct{}{}
	for _, a := range allowed {
		allowSet[a] = struct{}{}
	}
	var out []string
	for _, r := range reqFields {
		if _, ok := allowSet[r]; ok {
			out = append(out, r)
		} else if _, wild := allowSet["*"]; wild {
			out = append(out, r)
		}
	}
	return out
}

// ResolveServiceToken implements access.ServiceTokenResolver for sessionguard.service-token-resolver@1.
// Service account principals NEVER hold super_admin override and carry AuthServiceAccount + explicit ScopeList.
func (h Handlers) ResolveServiceToken(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	if h.Store == nil || !strings.HasPrefix(rawToken, api.ServiceTokenPrefix) {
		return access.Principal{}, false, nil
	}
	cfg := h.cfg(ctx)
	if !cfg.ServiceAccountsEnabled {
		return access.Principal{}, false, nil
	}
	tok, found, err := h.Store.FindServiceTokenByHash(ctx, store.HashToken(rawToken), h.now().UnixMilli())
	if err != nil || !found {
		return access.Principal{}, false, err
	}
	return access.Principal{
		AccountID:      "sa:" + tok.ServiceAccountID,
		UID:            0,
		SessionID:      tok.TokenID,
		TokenID:        tok.TokenID,
		AuthMethod:     access.AuthServiceAccount,
		LifecycleState: access.LifecycleActive,
		ScopeList:      strings.Join(tok.Scopes, " "),
	}, true, nil
}
