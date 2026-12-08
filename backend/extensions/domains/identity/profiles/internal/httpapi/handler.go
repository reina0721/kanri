package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/profile"
)

var auditAdminProfileUpdate = audit.Define("profiles.admin.update")

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Store     api.Store
	Names     api.Names
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/me", Handle: h.Guard.RequireSession(h.getMe)},
		{Method: http.MethodPatch, Path: "/api/v1/me/profile", Handle: h.Guard.RequireActiveSession(h.patchMyProfile)},
		{Method: http.MethodGet, Path: "/api/v1/me/settings", Handle: h.Guard.RequireSession(h.getMySettings)},
		{Method: http.MethodPatch, Path: "/api/v1/me/settings", Handle: h.Guard.RequireActiveSession(h.patchMySettings)},
		{Method: http.MethodGet, Path: "/api/v1/users/{uid}", Handle: h.Guard.RequireSession(h.getUserProfile)},
		{Method: http.MethodGet, Path: "/api/v1/users/availability", Handle: h.Guard.Optional(h.usernameAvailability)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users", Permission: "admin.users.read", Handle: h.Guard.RequirePermission("admin.users.read", h.adminListUsers)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/users/{uid}/profile", Permission: "admin.users.write", Handle: h.Guard.RequirePermission("admin.users.write", h.adminPatchProfile)},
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

type profileDTO struct {
	AccountID         string   `json:"accountId"`
	UID               int64    `json:"uid"`
	Email             string   `json:"email,omitempty"`
	Roles             []string `json:"roles,omitempty"`
	Username          string   `json:"username"`
	Nickname          string   `json:"nickname,omitempty"`
	Avatar            string   `json:"avatar,omitempty"`
	JobTitle          string   `json:"jobTitle,omitempty"`
	Department        string   `json:"department,omitempty"`
	Signature         string   `json:"signature,omitempty"`
	RestrictionState  string   `json:"restrictionState,omitempty"`
	MutedUntil        string   `json:"mutedUntil,omitempty"`
	BannedUntil       string   `json:"bannedUntil,omitempty"`
	RestrictionReason string   `json:"restrictionReason,omitempty"`
	LockedUntil       string   `json:"lockedUntil,omitempty"`
	FailedLoginCount  int      `json:"failedLoginCount,omitempty"`
	LifecycleState    string   `json:"lifecycleState,omitempty"`
	CreatedAt         string   `json:"createdAt,omitempty"`
	UpdatedAt         string   `json:"updatedAt,omitempty"`
}

type settingsDTO struct {
	Locale          string `json:"locale"`
	Timezone        string `json:"timezone"`
	ThemeType       string `json:"themeType"`
	AccentColor     string `json:"accentColor,omitempty"`
	ReducedMotion   bool   `json:"reducedMotion"`
	DefaultViewMode string `json:"defaultViewMode"`
	EditorMode      string `json:"editorMode"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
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
	Locale          *string `json:"locale,omitempty"`
	Timezone        *string `json:"timezone,omitempty"`
	ThemeType       *string `json:"themeType,omitempty"`
	AccentColor     *string `json:"accentColor,omitempty"`
	ReducedMotion   *bool   `json:"reducedMotion,omitempty"`
	DefaultViewMode *string `json:"defaultViewMode,omitempty"`
	EditorMode      *string `json:"editorMode,omitempty"`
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
	}
	return dto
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

func (h Handlers) getMe(w http.ResponseWriter, r *http.Request, p access.Principal) {
	prof, set, err := h.Store.GetMe(r.Context(), p.AccountID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "profiles.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	h.Responder.OK(w, r, meResponse{
		Profile:  toProfileDTO(prof, true),
		Settings: toSettingsDTO(set),
	})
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

func (h Handlers) adminListUsers(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"uid"}, "uid", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "profiles.invalid_input", nil, fieldErrs...)
		return
	}
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	switch statusFilter {
	case "", "active", "banned", "muted", "locked":
	default:
		h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
		return
	}
	q := api.AdminUsersQuery{
		Page:     pq.Page,
		PageSize: pq.PageSize,
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
		Status:   statusFilter,
	}
	if rawUID := strings.TrimSpace(r.URL.Query().Get("uid")); rawUID != "" {
		parsed, err := strconv.ParseInt(rawUID, 10, 64)
		if err != nil || parsed <= 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "profiles.invalid_input")
			return
		}
		q.UID = &parsed
	}
	items, total, err := h.Store.AdminListUsers(r.Context(), q)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "profiles.unavailable")
		return
	}
	out := make([]profileDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toProfileDTO(it, true))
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
