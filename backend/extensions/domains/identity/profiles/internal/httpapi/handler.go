package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/disintegration/imaging"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/profile"
)

const (
	avatarOwnerID    = "domains.profiles"
	maxResolveBatch  = 100
	avatarTargetSize = 256
)

var auditAdminProfileUpdate = audit.Define("profiles.admin.update")

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type OnlineAccountPresence = struct {
	AccountID      string
	Connections    int
	Surfaces       []string
	ConnectedAt    int64
	LastActivityAt int64
}

type PresenceReader interface {
	OnlineAccounts() []OnlineAccountPresence
	BatchAccountPresence(accountIDs []string) map[string]OnlineAccountPresence
}

type Handlers struct {
	Store      api.Store
	Names      api.Names
	Cards      api.Cards
	BlobRouter objectstore.Router
	RuntimeCfg runtimecfg.Reader
	Guard      Guard
	PermCheck  PlatformPermCheck
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	Clock      clock.Source
	Presence   PresenceReader
}

type PermissionScope = struct {
	Global            bool
	AllowedTeamIDs    []string
	AllowedAccountIDs []string
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type permissionScopeResolver interface {
	ResolvePermissionScope(ctx context.Context, principal access.Principal, permission string) (PermissionScope, error)
}

func (h Handlers) resolveScope(ctx context.Context, p access.Principal, perm string) PermissionScope {
	if h.PermCheck == nil {
		return PermissionScope{Global: true}
	}
	sr, ok := h.PermCheck.(permissionScopeResolver)
	if !ok {
		return PermissionScope{Global: true}
	}
	sc, err := sr.ResolvePermissionScope(ctx, p, perm)
	if err != nil {
		return PermissionScope{Global: false}
	}
	return sc
}

func profileInScope(prof api.Profile, sc PermissionScope) bool {
	if sc.Global {
		return true
	}
	for _, id := range sc.AllowedAccountIDs {
		if id == prof.AccountID {
			return true
		}
	}
	if len(sc.AllowedTeamIDs) > 0 {
		for _, tm := range prof.Teams {
			for _, tid := range sc.AllowedTeamIDs {
				if tm.TeamID == tid {
					return true
				}
			}
		}
	}
	return false
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/me", Handle: h.Guard.RequireSession(h.getMe)},
		{Method: http.MethodPatch, Path: "/api/v1/me/profile", Handle: h.Guard.RequireActiveSession(h.patchMyProfile)},
		{Method: http.MethodPost, Path: "/api/v1/me/avatar", Streaming: true, Handle: h.Guard.RequireActiveSession(h.uploadMyAvatar)},
		{Method: http.MethodGet, Path: "/api/v1/avatars/{accountId}/{file}", Streaming: true, Handle: http.HandlerFunc(h.serveAvatar)},
		{Method: http.MethodGet, Path: "/api/v1/me/settings", Handle: h.Guard.RequireSession(h.getMySettings)},
		{Method: http.MethodPatch, Path: "/api/v1/me/settings", Handle: h.Guard.RequireActiveSession(h.patchMySettings)},
		{Method: http.MethodGet, Path: "/api/v1/users/directory", Handle: h.Guard.RequireSession(h.searchDirectory)},
		{Method: http.MethodPost, Path: "/api/v1/users/resolve", Handle: h.Guard.RequireSession(h.resolveUsers)},
		{Method: http.MethodGet, Path: "/api/v1/users/{uid}", Handle: h.Guard.RequireSession(h.getUserProfile)},
		{Method: http.MethodGet, Path: "/api/v1/users/availability", Handle: h.Guard.Optional(h.usernameAvailability)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users", Permission: "admin.users.read", Handle: h.Guard.RequirePermission("admin.users.read", h.adminListUsers)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{uid}", Permission: "admin.users.read", Handle: h.Guard.RequirePermission("admin.users.read", h.adminGetUser)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/users/{uid}/profile", Permission: "admin.users.write", Handle: h.Guard.RequirePermission("admin.users.write", h.adminPatchProfile)},
		{Method: http.MethodGet, Path: "/api/v1/admin/presence/online", Permission: "admin.users.read", Handle: h.Guard.RequirePermission("admin.users.read", h.adminListOnlinePresence)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "profiles"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type teamBadgeDTO struct {
	TeamID string `json:"teamId"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

type profileDTO struct {
	AccountID         string         `json:"accountId"`
	UID               int64          `json:"uid"`
	Email              string         `json:"email,omitempty"`
	Roles              []string       `json:"roles,omitempty"`
	InheritedRoles     []string       `json:"inheritedRoles,omitempty"`
	EffectiveRoles     []string       `json:"effectiveRoles,omitempty"`
	ManagerAccountID   string         `json:"managerAccountId,omitempty"`
	PrimaryTeamID      string         `json:"primaryTeamId,omitempty"`
	Username           string         `json:"username"`
	Nickname          string         `json:"nickname,omitempty"`
	Avatar            string         `json:"avatar,omitempty"`
	JobTitle          string         `json:"jobTitle,omitempty"`
	Department        string         `json:"department,omitempty"`
	Signature         string         `json:"signature,omitempty"`
	RestrictionState  string         `json:"restrictionState,omitempty"`
	MutedUntil        string         `json:"mutedUntil,omitempty"`
	BannedUntil       string         `json:"bannedUntil,omitempty"`
	RestrictionReason string         `json:"restrictionReason,omitempty"`
	LockedUntil       string         `json:"lockedUntil,omitempty"`
	FailedLoginCount  int            `json:"failedLoginCount,omitempty"`
	LifecycleState    string         `json:"lifecycleState,omitempty"`
	DeletedAt         string         `json:"deletedAt,omitempty"`
	DeletedBy         string         `json:"deletedBy,omitempty"`
	DeleteReason      string         `json:"deleteReason,omitempty"`
	ScheduledPurgeAt  string         `json:"scheduledPurgeAt,omitempty"`
	AuthenticatorType  string         `json:"authenticatorType,omitempty"`
	MFAEnabled         *bool          `json:"mfaEnabled,omitempty"`
	MustChangePassword bool           `json:"mustChangePassword,omitempty"`
	LastLoginAt        string         `json:"lastLoginAt,omitempty"`
	LastLoginIP        string         `json:"lastLoginIp,omitempty"`
	ActiveSessionCount int            `json:"activeSessionCount,omitempty"`
	IsOnline           bool           `json:"isOnline"`
	OnlineConnections  int            `json:"onlineConnections,omitempty"`
	OnlineSurfaces     []string       `json:"onlineSurfaces,omitempty"`
	LastActivityAt     string         `json:"lastActivityAt,omitempty"`
	Teams              []teamBadgeDTO `json:"teams,omitempty"`
	CreatedAt         string         `json:"createdAt,omitempty"`
	UpdatedAt         string         `json:"updatedAt,omitempty"`
}

type uploadIgnoreDTO struct {
	EnabledPresets        []string          `json:"enabledPresets,omitempty"`
	GlobalPatterns        string            `json:"globalPatterns,omitempty"`
	SpacePatterns         map[string]string `json:"spacePatterns,omitempty"`
	RespectLocalGitignore *bool             `json:"respectLocalGitignore,omitempty"`
	RespectSpaceIgnore    *bool             `json:"respectSpaceIgnore,omitempty"`
	PreflightMode         string            `json:"preflightMode,omitempty"`
}

type settingsDTO struct {
	Locale          string           `json:"locale"`
	Timezone        string           `json:"timezone"`
	ThemeType       string           `json:"themeType"`
	AccentColor     string           `json:"accentColor,omitempty"`
	ReducedMotion   bool             `json:"reducedMotion"`
	DefaultViewMode string           `json:"defaultViewMode"`
	EditorMode      string           `json:"editorMode"`
	UploadIgnore    *uploadIgnoreDTO `json:"uploadIgnore,omitempty"`
	UpdatedAt       string           `json:"updatedAt,omitempty"`
}

type meResponse struct {
	Profile  profileDTO  `json:"profile"`
	Settings settingsDTO `json:"settings"`
}

type patchProfileRequest struct {
	Username   *string `json:"username,omitempty"`
	Nickname   *string `json:"nickname,omitempty"`
	Avatar     *string `json:"avatar,omitempty"`
	JobTitle   *string `json:"jobTitle,omitempty"`
	Department *string `json:"department,omitempty"`
	Signature  *string `json:"signature,omitempty"`
}

type patchSettingsRequest struct {
	Locale          *string          `json:"locale,omitempty"`
	Timezone        *string          `json:"timezone,omitempty"`
	ThemeType       *string          `json:"themeType,omitempty"`
	AccentColor     *string          `json:"accentColor,omitempty"`
	ReducedMotion   *bool            `json:"reducedMotion,omitempty"`
	DefaultViewMode *string          `json:"defaultViewMode,omitempty"`
	EditorMode      *string          `json:"editorMode,omitempty"`
	UploadIgnore    *uploadIgnoreDTO `json:"uploadIgnore,omitempty"`
}

func formatMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func toProfileDTO(p api.Profile, includePrivate bool) profileDTO {
	dto := profileDTO{
		AccountID:  p.AccountID,
		UID:        p.UID,
		Username:   p.Username,
		Nickname:   p.Nickname,
		Avatar:     p.Avatar,
		JobTitle:   p.JobTitle,
		Department: p.Department,
		Signature:  p.Signature,
		CreatedAt:  formatMillis(p.CreatedAt),
		UpdatedAt:  formatMillis(p.UpdatedAt),
	}
	if includePrivate {
		dto.Email = p.Email
		dto.Roles = p.Roles
		dto.InheritedRoles = p.InheritedRoles
		dto.EffectiveRoles = p.EffectiveRoles
		dto.ManagerAccountID = p.ManagerAccountID
		dto.PrimaryTeamID = p.PrimaryTeamID
		dto.RestrictionState = p.RestrictionState
		if p.MutedUntil != nil {
			dto.MutedUntil = formatMillis(*p.MutedUntil)
		}
		if p.BannedUntil != nil {
			dto.BannedUntil = formatMillis(*p.BannedUntil)
		}
		dto.RestrictionReason = p.RestrictionReason
		if p.LockedUntil != nil {
			dto.LockedUntil = formatMillis(*p.LockedUntil)
		}
		dto.FailedLoginCount = p.FailedLoginCount
		dto.LifecycleState = p.LifecycleState
		if p.DeletedAt != nil {
			dto.DeletedAt = formatMillis(*p.DeletedAt)
		}
		dto.DeletedBy = p.DeletedBy
		dto.DeleteReason = p.DeleteReason
		if p.ScheduledPurgeAt != nil {
			dto.ScheduledPurgeAt = formatMillis(*p.ScheduledPurgeAt)
		}
		dto.MustChangePassword = p.MustChangePassword
		if p.LastLoginAt != nil {
			dto.LastLoginAt = formatMillis(*p.LastLoginAt)
		}
		dto.LastLoginIP = p.LastLoginIP
		dto.ActiveSessionCount = p.ActiveSessionCount
		if p.AuthenticatorType != "" {
			dto.AuthenticatorType = p.AuthenticatorType
			enabled := p.AuthenticatorType == "totp" || p.AuthenticatorType == "email"
			dto.MFAEnabled = &enabled
		}
		if len(p.Teams) > 0 {
			badges := make([]teamBadgeDTO, 0, len(p.Teams))
			for _, tm := range p.Teams {
				badges = append(badges, teamBadgeDTO{
					TeamID: tm.TeamID,
					Slug:   tm.Slug,
					Name:   tm.Name,
					Kind:   tm.Kind,
				})
			}
			dto.Teams = badges
		}
	}
	return dto
}

func toUploadIgnoreDTO(cfg *api.UploadIgnoreConfig) *uploadIgnoreDTO {
	if cfg == nil {
		return nil
	}
	dto := &uploadIgnoreDTO{
		EnabledPresets: slices.Clone(cfg.EnabledPresets),
		GlobalPatterns: cfg.GlobalPatterns,
		PreflightMode:  cfg.PreflightMode,
	}
	if len(cfg.SpacePatterns) > 0 {
		dto.SpacePatterns = make(map[string]string, len(cfg.SpacePatterns))
		for k, v := range cfg.SpacePatterns {
			dto.SpacePatterns[k] = v
		}
	}
	if cfg.RespectLocalGitignore != nil {
		v := *cfg.RespectLocalGitignore
		dto.RespectLocalGitignore = &v
	}
	if cfg.RespectSpaceIgnore != nil {
		v := *cfg.RespectSpaceIgnore
		dto.RespectSpaceIgnore = &v
	}
	return dto
}

func validateUploadIgnorePatterns(raw string) (string, bool) {
	if len(raw) > 65536 || !utf8.ValidString(raw) {
		return "", false
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 1000 {
		return "", false
	}
	for _, ln := range lines {
		if len(ln) > 512 {
			return "", false
		}
	}
	return normalized, true
}

func sanitizeUploadIgnoreDTO(in *uploadIgnoreDTO) (map[string]any, bool) {
	if in == nil {
		return nil, true
	}
	allowedPresets := map[string]struct{}{
		"secrets":    {},
		"os_junk":    {},
		"vcs_build":  {},
		"ide_meta":   {},
		"media_temp": {},
	}
	presets := make([]string, 0, len(in.EnabledPresets))
	for _, raw := range in.EnabledPresets {
		p := strings.TrimSpace(raw)
		if _, ok := allowedPresets[p]; !ok {
			return nil, false
		}
		if !slices.Contains(presets, p) {
			presets = append(presets, p)
		}
	}
	globalPatterns, ok := validateUploadIgnorePatterns(in.GlobalPatterns)
	if !ok {
		return nil, false
	}
	if len(in.SpacePatterns) > 200 {
		return nil, false
	}
	spacePatterns := make(map[string]string, len(in.SpacePatterns))
	for rawSpaceID, rawRules := range in.SpacePatterns {
		sid := strings.TrimSpace(rawSpaceID)
		if sid == "" || len(sid) > 128 {
			return nil, false
		}
		cleanRules, valid := validateUploadIgnorePatterns(rawRules)
		if !valid {
			return nil, false
		}
		if strings.TrimSpace(cleanRules) != "" {
			spacePatterns[sid] = cleanRules
		}
	}
	mode := strings.TrimSpace(in.PreflightMode)
	switch mode {
	case "", "smart", "always", "silent":
	default:
		return nil, false
	}
	out := map[string]any{
		"enabledPresets": presets,
		"globalPatterns": globalPatterns,
		"spacePatterns":  spacePatterns,
		"preflightMode":  mode,
	}
	if in.RespectLocalGitignore != nil {
		out["respectLocalGitignore"] = *in.RespectLocalGitignore
	}
	if in.RespectSpaceIgnore != nil {
		out["respectSpaceIgnore"] = *in.RespectSpaceIgnore
	}
	return out, true
}

func toSettingsDTO(s api.Settings) settingsDTO {
	return settingsDTO{
		Locale:          s.Locale,
		Timezone:        s.Timezone,
		ThemeType:       s.ThemeType,
		AccentColor:     s.AccentColor,
		ReducedMotion:   s.ReducedMotion,
		DefaultViewMode: s.DefaultViewMode,
		EditorMode:      s.EditorMode,
		UploadIgnore:    toUploadIgnoreDTO(s.UploadIgnore),
		UpdatedAt:       formatMillis(s.UpdatedAt),
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(accountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "profiles.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) BuildMePayload(ctx context.Context, accountID string) (any, error) {
	prof, set, err := h.Store.GetMe(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return meResponse{
		Profile:  toProfileDTO(prof, true),
		Settings: toSettingsDTO(set),
	}, nil
}

func (h Handlers) getMe(w http.ResponseWriter, r *http.Request, p access.Principal) {
	payload, err := h.BuildMePayload(r.Context(), p.AccountID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, payload)
}

func validateProfilePatch(req patchProfileRequest, now int64) (api.ProfilePatch, bool) {
	patch := api.ProfilePatch{EditedAt: now}
	if req.Username != nil {
		n := profile.NormalizeUsername(*req.Username)
		if !profile.ValidUsername(n) {
			return patch, false
		}
		patch.Username = &n
	}
	if req.Nickname != nil {
		v := strings.TrimSpace(*req.Nickname)
		if utf8.RuneCountInString(v) > 64 {
			return patch, false
		}
		patch.Nickname = &v
	}
	if req.Avatar != nil {
		v := strings.TrimSpace(*req.Avatar)
		if len(v) > 512 {
			return patch, false
		}
		patch.Avatar = &v
	}
	if req.JobTitle != nil {
		v := strings.TrimSpace(*req.JobTitle)
		if utf8.RuneCountInString(v) > 64 {
			return patch, false
		}
		patch.JobTitle = &v
	}
	if req.Department != nil {
		v := strings.TrimSpace(*req.Department)
		if utf8.RuneCountInString(v) > 64 {
			return patch, false
		}
		patch.Department = &v
	}
	if req.Signature != nil {
		v := strings.TrimSpace(*req.Signature)
		if utf8.RuneCountInString(v) > 200 {
			return patch, false
		}
		patch.Signature = &v
	}
	return patch, true
}

func (h Handlers) patchMyProfile(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req patchProfileRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	patch, valid := validateProfilePatch(req, clock.Now(h.Clock).UnixMilli())
	if !valid {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	updated, err := h.Store.UpdateProfile(r.Context(), p.AccountID, p.UID, patch)
	if err != nil {
		switch {
		case errors.Is(err, api.ErrUsernameTaken):
			h.writeErr(w, r, http.StatusConflict, "profiles.username_taken")
		case errors.Is(err, api.ErrNotFound):
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
		default:
			h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		}
		return
	}
	h.Responder.OK(w, r, toProfileDTO(updated, true))
}

type portalProfilePolicy struct {
	AvatarMaxSizeMB        int      `json:"avatarMaxSizeMb"`
	AvatarAllowedMIMETypes []string `json:"avatarAllowedMimeTypes"`
	DirectorySearchEnabled bool     `json:"directorySearchEnabled"`
	DirectoryShowEmail     bool     `json:"directoryShowEmail"`
}

func (h Handlers) loadPortalPolicy(r *http.Request) portalProfilePolicy {
	def := portalProfilePolicy{
		AvatarMaxSizeMB:        5,
		AvatarAllowedMIMETypes: []string{"image/jpeg", "image/png", "image/webp", "image/gif"},
		DirectorySearchEnabled: true,
		DirectoryShowEmail:     true,
	}
	if h.RuntimeCfg == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(r.Context(), h.RuntimeCfg, "site.portal", def)
	if err != nil {
		return def
	}
	if loaded.AvatarMaxSizeMB < 1 {
		loaded.AvatarMaxSizeMB = def.AvatarMaxSizeMB
	}
	if len(loaded.AvatarAllowedMIMETypes) == 0 {
		loaded.AvatarAllowedMIMETypes = def.AvatarAllowedMIMETypes
	}
	return loaded
}

type directoryCardDTO struct {
	AccountID  string `json:"accountId"`
	UID        int64  `json:"uid"`
	Username   string `json:"username"`
	Nickname   string `json:"nickname,omitempty"`
	Avatar     string `json:"avatar,omitempty"`
	JobTitle   string `json:"jobTitle,omitempty"`
	Department string `json:"department,omitempty"`
	Email      string `json:"email,omitempty"`
}

func (h Handlers) searchDirectory(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	policy := h.loadPortalPolicy(r)
	if !policy.DirectorySearchEnabled {
		h.writeErr(w, r, http.StatusForbidden, "profiles.directory_disabled")
		return
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 50, []string{"uid"}, "uid", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "profiles.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := h.Store.SearchDirectory(r.Context(), api.DirectoryQuery{
		Page:         pq.Page,
		PageSize:     pq.PageSize,
		Query:        strings.TrimSpace(r.URL.Query().Get("q")),
		IncludeEmail: policy.DirectoryShowEmail,
	})
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	out := make([]directoryCardDTO, 0, len(items))
	for _, it := range items {
		card := directoryCardDTO{
			AccountID:  it.AccountID,
			UID:        it.UID,
			Username:   it.Username,
			Nickname:   it.Nickname,
			Avatar:     it.Avatar,
			JobTitle:   it.JobTitle,
			Department: it.Department,
		}
		if policy.DirectoryShowEmail {
			card.Email = it.Email
		}
		out = append(out, card)
	}
	h.Responder.OK(w, r, out, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pq.Page,
			PageSize: pq.PageSize,
			Total:    total,
			HasMore:  int64(pq.Page*pq.PageSize) < total,
		},
	})
}

type resolveUsersRequest struct {
	AccountIDs []string `json:"accountIds"`
}

func (h Handlers) resolveUsers(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	var req resolveUsersRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if len(req.AccountIDs) > maxResolveBatch {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	ids := make([]string, 0, len(req.AccountIDs))
	for _, raw := range req.AccountIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	resolved := make(map[string]directoryCardDTO, len(ids))
	if len(ids) > 0 && h.Cards != nil {
		cards, err := h.Cards.BatchByAccountIDs(r.Context(), ids)
		if err != nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
			return
		}
		for id, c := range cards {
			resolved[id] = directoryCardDTO{
				AccountID:  c.AccountID,
				UID:        c.UID,
				Username:   c.Username,
				Nickname:   c.Nickname,
				Avatar:     c.Avatar,
				JobTitle:   c.JobTitle,
				Department: c.Department,
			}
		}
	}
	h.Responder.OK(w, r, map[string]any{"users": resolved})
}

func isValidAvatarSegment(seg string) bool {
	if len(seg) == 0 || len(seg) > 64 {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func isValidAvatarFile(name string) (string, bool) {
	var ext, mime string
	switch {
	case strings.HasSuffix(name, ".png"):
		ext = ".png"
		mime = "image/png"
	case strings.HasSuffix(name, ".webp"):
		ext = ".webp"
		mime = "image/webp"
	default:
		return "", false
	}
	stem := strings.TrimSuffix(name, ext)
	if len(stem) != 16 {
		return "", false
	}
	for i := 0; i < len(stem); i++ {
		c := stem[i]
		if !((c >= 'a' && c <= 'f') || (c >= '0' && c <= '9')) {
			return "", false
		}
	}
	return mime, true
}

func isWebPHeader(raw []byte) bool {
	return len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP"))
}

func (h Handlers) uploadMyAvatar(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	if h.BlobRouter == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	objStore, err := h.BlobRouter.For(avatarOwnerID)
	if err != nil || objStore == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	policy := h.loadPortalPolicy(r)
	maxBytes := int64(policy.AvatarMaxSizeMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	if err := r.ParseMultipartForm(min(maxBytes, 8<<20)); err != nil {
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "profiles.avatar_too_large")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	if int64(len(raw)) == 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	if int64(len(raw)) > maxBytes {
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "profiles.avatar_too_large")
		return
	}

	detected := http.DetectContentType(raw)
	if !slices.Contains(policy.AvatarAllowedMIMETypes, detected) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.avatar_invalid_type")
		return
	}

	var encoded []byte
	var ext, contentType string
	if detected == "image/webp" {
		if !isWebPHeader(raw) {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.avatar_invalid_type")
			return
		}
		encoded = raw
		ext = ".webp"
		contentType = "image/webp"
	} else {
		img, _, decErr := image.Decode(bytes.NewReader(raw))
		if decErr != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.avatar_invalid_type")
			return
		}
		normalized := imaging.Fill(img, avatarTargetSize, avatarTargetSize, imaging.Center, imaging.Lanczos)
		var outBuf bytes.Buffer
		if encErr := png.Encode(&outBuf, normalized); encErr != nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
			return
		}
		encoded = outBuf.Bytes()
		ext = ".png"
		contentType = "image/png"
	}

	sum := sha256.Sum256(encoded)
	filename := hex.EncodeToString(sum[:8]) + ext
	objectKey := "avatars/" + p.AccountID + "/" + filename
	if _, err := objStore.PutObject(r.Context(), objectstore.PutInput{
		Key:         objectKey,
		Body:        bytes.NewReader(encoded),
		Size:        int64(len(encoded)),
		ContentType: contentType,
	}); err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}

	avatarURL := "/api/v1/avatars/" + p.AccountID + "/" + filename
	updated, err := h.Store.UpdateProfile(r.Context(), p.AccountID, p.UID, api.ProfilePatch{
		Avatar:   &avatarURL,
		EditedAt: clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, toProfileDTO(updated, true))
}

func (h Handlers) serveAvatar(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	file := strings.TrimSpace(r.PathValue("file"))
	contentType, validFile := isValidAvatarFile(file)
	if !isValidAvatarSegment(accountID) || !validFile {
		h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
		return
	}
	if h.BlobRouter == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	objStore, err := h.BlobRouter.For(avatarOwnerID)
	if err != nil || objStore == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	obj, err := objStore.GetObject(r.Context(), objectstore.GetInput{
		Key: "avatars/" + accountID + "/" + file,
	})
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	defer obj.Body.Close()

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	if obj.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(obj.ContentLength, 10))
	}
	w.WriteHeader(http.StatusOK)
	// Response copy errors after headers are written cannot be converted into an error envelope.
	_, _ = io.Copy(w, obj.Body)
}

func (h Handlers) getMySettings(w http.ResponseWriter, r *http.Request, p access.Principal) {
	set, err := h.Store.GetSettings(r.Context(), p.AccountID)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, toSettingsDTO(set))
}

func (h Handlers) patchMySettings(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req patchSettingsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	fields := map[string]any{}
	if req.Locale != nil {
		v := strings.TrimSpace(*req.Locale)
		switch v {
		case "en", "zh-Hans", "zh-Hant", "ja", "ko":
			fields["locale"] = v
		default:
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
	}
	if req.Timezone != nil {
		v := strings.TrimSpace(*req.Timezone)
		if v == "" || len(v) > 64 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		fields["timezone"] = v
	}
	if req.ThemeType != nil {
		switch *req.ThemeType {
		case "light", "dark", "system":
			fields["themeType"] = *req.ThemeType
		default:
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
	}
	if req.AccentColor != nil {
		v := strings.TrimSpace(*req.AccentColor)
		if len(v) > 32 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		fields["accentColor"] = v
	}
	if req.ReducedMotion != nil {
		fields["reducedMotion"] = *req.ReducedMotion
	}
	if req.DefaultViewMode != nil {
		switch *req.DefaultViewMode {
		case "list", "grid":
			fields["defaultViewMode"] = *req.DefaultViewMode
		default:
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
	}
	if req.EditorMode != nil {
		switch *req.EditorMode {
		case "wysiwyg", "markdown", "split":
			fields["editorMode"] = *req.EditorMode
		default:
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
	}
	if req.UploadIgnore != nil {
		sanitized, valid := sanitizeUploadIgnoreDTO(req.UploadIgnore)
		if !valid {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		fields["uploadIgnore"] = sanitized
	}
	updated, err := h.Store.UpdateSettings(r.Context(), p.AccountID, p.UID, fields, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, toSettingsDTO(updated))
}

func (h Handlers) getUserProfile(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	prof, err := h.Store.GetPublicProfile(r.Context(), uid)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, toProfileDTO(prof, false))
}

func (h Handlers) usernameAvailability(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	raw := strings.TrimSpace(r.URL.Query().Get("username"))
	if raw == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	var exclude string
	if p != nil {
		exclude = p.AccountID
	}
	avail, err := h.Names.NameAvailable(r.Context(), raw, exclude)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"username":  profile.NormalizeUsername(raw),
		"available": avail,
	})
}

type adminUserReader interface {
	AdminGetUser(ctx context.Context, uid int64) (api.Profile, error)
}

func (h Handlers) adminGetUser(w http.ResponseWriter, r *http.Request, p access.Principal) {
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	reader, ok := h.Store.(adminUserReader)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	prof, err := reader.AdminGetUser(r.Context(), uid)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	if sc := h.resolveScope(r.Context(), p, "admin.users.read"); !profileInScope(prof, sc) {
		h.writeErr(w, r, http.StatusForbidden, "profiles.forbidden")
		return
	}
	dto := toProfileDTO(prof, true)
	if h.Presence != nil {
		if pm := h.Presence.BatchAccountPresence([]string{prof.AccountID}); len(pm) > 0 {
			if pr, ok := pm[prof.AccountID]; ok && pr.Connections > 0 {
				dto.IsOnline = true
				dto.OnlineConnections = pr.Connections
				dto.OnlineSurfaces = pr.Surfaces
				dto.LastActivityAt = formatMillis(pr.LastActivityAt)
			}
		}
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) adminListUsers(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"uid", "createdAt", "username", "deletedAt", "scheduledPurgeAt"}, "uid", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "profiles.invalid_input", nil, fieldErrs...)
		return
	}
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	switch statusFilter {
	case "", "all", "active", "banned", "muted", "locked", "mfa_enabled", "mfa_disabled", "memorialized", "deactivating", "soft_deleted", "anonymized":
	default:
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	includeSubteams := true
	if rawSub := strings.TrimSpace(r.URL.Query().Get("includeSubteams")); rawSub != "" {
		includeSubteams = !strings.EqualFold(rawSub, "false") && rawSub != "0"
	}
	q := api.AdminUsersQuery{
		Page:            pq.Page,
		PageSize:        pq.PageSize,
		Query:           strings.TrimSpace(r.URL.Query().Get("q")),
		Status:          statusFilter,
		TeamID:          strings.TrimSpace(r.URL.Query().Get("teamId")),
		IncludeSubteams: includeSubteams,
		Role:            strings.TrimSpace(r.URL.Query().Get("role")),
		Department:      strings.TrimSpace(r.URL.Query().Get("department")),
		SortBy:          pq.SortBy,
		SortOrder:       pq.SortOrder,
	}
	if rawUID := strings.TrimSpace(r.URL.Query().Get("uid")); rawUID != "" {
		parsed, err := strconv.ParseInt(rawUID, 10, 64)
		if err != nil || parsed <= 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		q.UID = &parsed
	}
	if rawAfter := strings.TrimSpace(r.URL.Query().Get("createdAfter")); rawAfter != "" {
		ts, err := time.Parse(time.RFC3339, rawAfter)
		if err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		ms := ts.UTC().UnixMilli()
		q.CreatedAfter = &ms
	}
	if rawBefore := strings.TrimSpace(r.URL.Query().Get("createdBefore")); rawBefore != "" {
		ts, err := time.Parse(time.RFC3339, rawBefore)
		if err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		ms := ts.UTC().UnixMilli()
		q.CreatedBefore = &ms
	}
	if sc := h.resolveScope(r.Context(), p, "admin.users.read"); !sc.Global {
		q.ScopeRestricted = true
		q.AllowedTeamIDs = sc.AllowedTeamIDs
		q.AllowedAccountIDs = sc.AllowedAccountIDs
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("online")), "true") || strings.TrimSpace(r.URL.Query().Get("online")) == "1" {
		var onlineIDs []string
		if h.Presence != nil {
			for _, pr := range h.Presence.OnlineAccounts() {
				if pr.Connections > 0 && pr.AccountID != "" {
					onlineIDs = append(onlineIDs, pr.AccountID)
				}
			}
		}
		if len(onlineIDs) == 0 {
			h.Responder.OK(w, r, []profileDTO{}, &transport.Meta{
				Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: 0, HasMore: false},
			})
			return
		}
		if q.ScopeRestricted {
			allowedSet := make(map[string]struct{}, len(q.AllowedAccountIDs))
			for _, id := range q.AllowedAccountIDs {
				allowedSet[id] = struct{}{}
			}
			var intersected []string
			for _, id := range onlineIDs {
				if _, ok := allowedSet[id]; ok {
					intersected = append(intersected, id)
				}
			}
			q.AllowedAccountIDs = intersected
		} else {
			q.ScopeRestricted = true
			q.AllowedAccountIDs = onlineIDs
		}
	}
	items, total, err := h.Store.AdminListUsers(r.Context(), q)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	var presenceMap map[string]OnlineAccountPresence
	if h.Presence != nil && len(items) > 0 {
		ids := make([]string, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.AccountID)
		}
		presenceMap = h.Presence.BatchAccountPresence(ids)
	}
	out := make([]profileDTO, 0, len(items))
	for _, it := range items {
		dto := toProfileDTO(it, true)
		if pr, ok := presenceMap[it.AccountID]; ok && pr.Connections > 0 {
			dto.IsOnline = true
			dto.OnlineConnections = pr.Connections
			dto.OnlineSurfaces = pr.Surfaces
			dto.LastActivityAt = formatMillis(pr.LastActivityAt)
		}
		out = append(out, dto)
	}
	hasMore := int64(pq.Page*pq.PageSize) < total
	h.Responder.OK(w, r, out, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pq.Page,
			PageSize: pq.PageSize,
			Total:    total,
			HasMore:  hasMore,
		},
	})
}

type onlinePresenceItemDTO struct {
	AccountID      string   `json:"accountId"`
	UID            int64    `json:"uid,omitempty"`
	Username       string   `json:"username,omitempty"`
	Nickname       string   `json:"nickname,omitempty"`
	Avatar         string   `json:"avatar,omitempty"`
	Department     string   `json:"department,omitempty"`
	Connections    int      `json:"connections"`
	Surfaces       []string `json:"surfaces,omitempty"`
	ConnectedAt    string   `json:"connectedAt,omitempty"`
	LastActivityAt string   `json:"lastActivityAt,omitempty"`
}

func (h Handlers) adminListOnlinePresence(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if h.Presence == nil {
		h.Responder.OK(w, r, map[string]any{
			"totalOnlineUsers":       0,
			"totalActiveConnections": 0,
			"items":                  []onlinePresenceItemDTO{},
		})
		return
	}
	raw := h.Presence.OnlineAccounts()
	sc := h.resolveScope(r.Context(), p, "admin.users.read")
	allowedSet := make(map[string]struct{}, len(sc.AllowedAccountIDs))
	for _, id := range sc.AllowedAccountIDs {
		allowedSet[id] = struct{}{}
	}
	ids := make([]string, 0, len(raw))
	for _, pr := range raw {
		if !sc.Global {
			if _, ok := allowedSet[pr.AccountID]; !ok {
				continue
			}
		}
		ids = append(ids, pr.AccountID)
	}
	var cards map[string]api.ProfileCard
	if h.Cards != nil && len(ids) > 0 {
		cards, _ = h.Cards.BatchByAccountIDs(r.Context(), ids)
	}
	totalConns := 0
	items := make([]onlinePresenceItemDTO, 0, len(ids))
	for _, pr := range raw {
		if !sc.Global {
			if _, ok := allowedSet[pr.AccountID]; !ok {
				continue
			}
		}
		totalConns += pr.Connections
		item := onlinePresenceItemDTO{
			AccountID:      pr.AccountID,
			Connections:    pr.Connections,
			Surfaces:       pr.Surfaces,
			ConnectedAt:    formatMillis(pr.ConnectedAt),
			LastActivityAt: formatMillis(pr.LastActivityAt),
		}
		if card, ok := cards[pr.AccountID]; ok {
			item.UID = card.UID
			item.Username = card.Username
			item.Nickname = card.Nickname
			item.Avatar = card.Avatar
			item.Department = card.Department
		}
		items = append(items, item)
	}
	h.Responder.OK(w, r, map[string]any{
		"totalOnlineUsers":       len(items),
		"totalActiveConnections": totalConns,
		"items":                  items,
	})
}

func (h Handlers) adminPatchProfile(w http.ResponseWriter, r *http.Request, p access.Principal) {
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	var req patchProfileRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	patch, valid := validateProfilePatch(req, clock.Now(h.Clock).UnixMilli())
	if !valid {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	if sc := h.resolveScope(r.Context(), p, "admin.users.write"); !sc.Global {
		if reader, ok := h.Store.(adminUserReader); ok {
			target, lookupErr := reader.AdminGetUser(r.Context(), uid)
			if lookupErr == nil && !profileInScope(target, sc) {
				h.writeErr(w, r, http.StatusForbidden, "profiles.forbidden")
				return
			}
		}
	}
	updated, err := h.Store.AdminUpdateProfile(r.Context(), uid, patch)
	if err != nil {
		switch {
		case errors.Is(err, api.ErrUsernameTaken):
			h.writeErr(w, r, http.StatusConflict, "profiles.username_taken")
		case errors.Is(err, api.ErrNotFound):
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
		default:
			h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		}
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAdminProfileUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", updated.AccountID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toProfileDTO(updated, true))
}
