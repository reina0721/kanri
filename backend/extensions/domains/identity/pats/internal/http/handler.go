// Package httpapi implements HTTP endpoints for Personal Access Token lifecycle management.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/resolver"
)

const (
	maxTokenNameRunes   = 80
	maxRequestBodyBytes = 64 << 10
	defaultExpiryDays   = 90
	millisPerDay        = int64(24 * time.Hour / time.Millisecond)
)

var (
	auditTokenCreate          = audit.Define("pats.token.create")
	auditTokenRevoke          = audit.Define("pats.token.revoke")
	auditAdminTokenRevoke     = audit.Define("pats.admin.token.revoke")
	auditAdminTokenRevokeAll  = audit.Define("pats.admin.token.revoke_all")
)

// Guard structurally matches sessionguard.decisions@1.
type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type accountTokenBulkRevoker interface {
	RevokeAllForAccount(ctx context.Context, accountID string, now int64) ([]string, error)
}

// Handlers binds all HTTP routes owned by domains.pats.
type Handlers struct {
	Store       api.Store
	Invalidator api.CacheInvalidator
	RuntimeCfg  runtimecfg.Reader
	Guard       Guard
	Responder   transport.Responder
	Audit       audit.Recorder
	Admission   admission.Policy
	Clock       clock.Source
	Random      io.Reader
}

// Register contributes all HTTP routes owned by domains.pats.
func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/me/tokens", Handle: h.Guard.RequireSession(h.listMyTokens)},
		{Method: http.MethodPost, Path: "/api/v1/me/tokens", Handle: h.Guard.RequireActiveSession(h.createMyToken)},
		{Method: http.MethodDelete, Path: "/api/v1/me/tokens/{tokenId}", Handle: h.Guard.RequireSession(h.revokeMyToken)},
		{Method: http.MethodGet, Path: "/api/v1/pats/scopes", Handle: h.Guard.Optional(h.listScopes)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{accountId}/tokens", Permission: "admin.users.read", Handle: h.Guard.RequirePermission("admin.users.read", h.adminListUserTokens)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/users/{accountId}/tokens", Permission: "admin.users.write", Handle: h.Guard.RequirePermission("admin.users.write", h.adminRevokeAllUserTokens)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/users/{accountId}/tokens/{tokenId}", Permission: "admin.users.write", Handle: h.Guard.RequirePermission("admin.users.write", h.adminRevokeUserToken)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "pats"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) nowMillis() int64 {
	return clock.Now(h.Clock).UTC().UnixMilli()
}

func (h Handlers) settings(ctx context.Context) config.Settings {
	return config.Load(ctx, h.RuntimeCfg)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, details ...transport.FieldError) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil, details...)
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, subject string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(subject))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "pats.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) decodeRequiredJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		h.writeErr(w, r, http.StatusBadRequest, "pats.invalid_input")
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		h.writeErr(w, r, http.StatusBadRequest, "pats.invalid_input")
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		h.writeErr(w, r, http.StatusBadRequest, "pats.invalid_input")
		return false
	}
	return true
}

func (h Handlers) listMyTokens(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if h.Store == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	records, err := h.Store.ListByAccount(r.Context(), p.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	now := h.nowMillis()
	items := make([]tokenItemDTO, 0, len(records))
	for _, rec := range records {
		items = append(items, toTokenItemDTO(rec, now))
	}
	h.Responder.OK(w, r, tokenListResponse{Items: items})
}

func (h Handlers) createMyToken(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	if p.IsScopedToken() {
		h.writeErr(w, r, http.StatusForbidden, "pats.pat_cannot_create_pat")
		return
	}
	if h.Store == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}

	cfg := h.settings(r.Context())
	if !cfg.Enabled {
		h.writeErr(w, r, http.StatusForbidden, "pats.disabled")
		return
	}

	var req createTokenRequest
	if !h.decodeRequiredJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > maxTokenNameRunes {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_input")
		return
	}

	allowed := config.ParseAllowedScopes(cfg.AllowedScopes)
	normalizedScopes := make([]string, 0, len(req.Scopes))
	for _, rawScope := range req.Scopes {
		sc := strings.TrimSpace(rawScope)
		if sc == "" || !slices.Contains(allowed, sc) {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_scope")
			return
		}
		if !slices.Contains(normalizedScopes, sc) {
			normalizedScopes = append(normalizedScopes, sc)
		}
	}
	if len(normalizedScopes) == 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_scope")
		return
	}

	now := h.nowMillis()
	maxLifetimeMs := int64(cfg.MaxExpiryDays) * millisPerDay
	var expiresAt int64
	switch {
	case req.ExpiresAt != nil && req.ExpiresInDays != nil:
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_expiry")
		return
	case req.ExpiresAt != nil:
		expiresAt = *req.ExpiresAt
		if expiresAt <= now || expiresAt-now > maxLifetimeMs {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_expiry")
			return
		}
	case req.ExpiresInDays != nil:
		days := *req.ExpiresInDays
		if days < 1 || days > cfg.MaxExpiryDays {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_expiry")
			return
		}
		expiresAt = now + int64(days)*millisPerDay
	default:
		days := min(defaultExpiryDays, cfg.MaxExpiryDays)
		expiresAt = now + int64(days)*millisPerDay
	}

	rawToken, prefix, hash, err := resolver.GenerateToken(h.Random)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}

	var allowedSpaceIDs []string
	for _, sid := range req.AllowedSpaceIDs {
		sid = strings.TrimSpace(sid)
		if sid != "" && !slices.Contains(allowedSpaceIDs, sid) {
			allowedSpaceIDs = append(allowedSpaceIDs, sid)
		}
	}

	rec, err := h.Store.CreateToken(r.Context(), api.CreateTokenInput{
		AccountID:       p.AccountID,
		UID:             p.UID,
		Name:            name,
		TokenPrefix:     prefix,
		TokenHash:       hash,
		Scopes:          normalizedScopes,
		AllowedSpaceIDs: allowedSpaceIDs,
		ExpiresAt:       expiresAt,
		MaxActive:       cfg.MaxTokensPerUser,
		Now:             now,
	})
	if err != nil {
		if errors.Is(err, api.ErrLimitReached) {
			h.writeErr(w, r, http.StatusConflict, "pats.limit_reached")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}

	// Audit recorder handles its own durability alerts; do not discard a newly committed PAT.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTokenCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("pat", rec.TokenID),
		Outcome: audit.Succeeded,
	})

	h.Responder.Created(w, r, createTokenResponse{
		TokenItem: toTokenItemDTO(rec, now),
		Token:     rawToken,
	})
}

func (h Handlers) revokeMyToken(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	tokenID := strings.TrimSpace(r.PathValue("tokenId"))
	if tokenID == "" {
		h.writeErr(w, r, http.StatusBadRequest, "pats.invalid_input")
		return
	}
	if p.IsScopedToken() && p.TokenID != tokenID {
		h.writeErr(w, r, http.StatusForbidden, "pats.pat_cannot_revoke_other")
		return
	}
	if h.Store == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}

	now := h.nowMillis()
	rec, err := h.Store.RevokeToken(r.Context(), p.AccountID, tokenID, now)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "pats.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}

	if h.Invalidator != nil && rec.TokenHash != "" {
		h.Invalidator.InvalidateHash(rec.TokenHash)
	}

	// Audit recorder handles its own durability alerts; do not mask a committed PAT revocation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditTokenRevoke,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("pat", rec.TokenID),
		Outcome: audit.Succeeded,
	})

	h.Responder.NoContent(w, r)
}

func (h Handlers) listScopes(w http.ResponseWriter, r *http.Request, _ *access.Principal) {
	cfg := h.settings(r.Context())
	scopes := config.ParseAllowedScopes(cfg.AllowedScopes)
	accepted := transport.AcceptedLocales(r.Context())
	out := make([]scopeItemDTO, 0, len(scopes))
	for _, sc := range scopes {
		_, desc := locales.Catalog().Render(accepted, scopeDescriptionKey(sc), nil)
		out = append(out, scopeItemDTO{
			Scope:       sc,
			Description: desc,
		})
	}
	h.Responder.OK(w, r, scopeListResponse{Scopes: out})
}

func (h Handlers) adminListUserTokens(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_input")
		return
	}
	if h.Store == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	records, err := h.Store.ListByAccount(r.Context(), accountID)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	now := h.nowMillis()
	items := make([]tokenItemDTO, 0, len(records))
	for _, rec := range records {
		items = append(items, toTokenItemDTO(rec, now))
	}
	h.Responder.OK(w, r, tokenListResponse{Items: items})
}

func (h Handlers) adminRevokeUserToken(w http.ResponseWriter, r *http.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	tokenID := strings.TrimSpace(r.PathValue("tokenId"))
	if accountID == "" || tokenID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_input")
		return
	}
	if h.Store == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	rec, err := h.Store.RevokeToken(r.Context(), accountID, tokenID, h.nowMillis())
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "pats.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	if h.Invalidator != nil && rec.TokenHash != "" {
		h.Invalidator.InvalidateHash(rec.TokenHash)
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAdminTokenRevoke,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("pat", rec.TokenID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminRevokeAllUserTokens(w http.ResponseWriter, r *http.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	if accountID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "pats.invalid_input")
		return
	}
	revoker, ok := h.Store.(accountTokenBulkRevoker)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	hashes, err := revoker.RevokeAllForAccount(r.Context(), accountID, h.nowMillis())
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "pats.unavailable")
		return
	}
	if h.Invalidator != nil {
		for _, hash := range hashes {
			if hash != "" {
				h.Invalidator.InvalidateHash(hash)
			}
		}
		if ai, ok := h.Invalidator.(interface{ InvalidateAccount(string) }); ok {
			ai.InvalidateAccount(accountID)
		}
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAdminTokenRevokeAll,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"accountId":    accountID,
		"revokedCount": len(hashes),
	})
}

func scopeDescriptionKey(scope string) string {
	switch scope {
	case "profile:read":
		return "pats.scope_profile_read"
	case "spaces:read":
		return "pats.scope_spaces_read"
	case "files:preview":
		return "pats.scope_files_preview"
	case "files:download":
		return "pats.scope_files_download"
	case "files:write":
		return "pats.scope_files_write"
	case "files:delete":
		return "pats.scope_files_delete"
	case "history:restore":
		return "pats.scope_history_restore"
	case "sync:pull":
		return "pats.scope_sync_pull"
	case "sync:push":
		return "pats.scope_sync_push"
	case "acl:manage":
		return "pats.scope_acl_manage"
	default:
		return "pats.scope_custom"
	}
}
