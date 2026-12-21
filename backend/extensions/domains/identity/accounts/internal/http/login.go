package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

type RegistrationAction = api.Registration

type Sessions interface {
	Login(context.Context, signin.Input) signin.Result
	IssueElevatedBearer(context.Context, access.Principal, string, api.SessionMeta) session.ElevatedBearerOutcome
	EmailExists(context.Context, string) security.SessionResult
	Logout(context.Context, access.Principal) security.SessionResult
	ListSessions(context.Context, string) ([]api.SessionInfo, error)
	RevokeOwnedSession(context.Context, access.Principal, string) (bool, error)
	LogoutAll(context.Context, access.Principal, bool) error
	SetRestriction(context.Context, access.Principal, int64, string, *int64, string) (api.RestrictedAccount, error)
	ClearRestriction(context.Context, access.Principal, int64) (api.RestrictedAccount, error)
}

type ElevatedBearerWith2FA interface {
	IssueElevatedBearerWithCode(context.Context, access.Principal, string, string, api.SessionMeta) session.ElevatedBearerOutcome
}

type AccountUnlocker interface {
	UnlockAccount(context.Context, access.Principal, int64) (string, error)
}

type AdminSessionController interface {
	AdminListSessions(context.Context, int64) (string, []api.SessionInfo, error)
	AdminLogoutAll(context.Context, access.Principal, int64) (string, int, error)
}

type AdminPasswordResetter interface {
	AdminResetPassword(context.Context, access.Principal, int64, string, *bool) (string, bool, security.Change)
}

type AdminPasswordResetterWithOptions interface {
	AdminResetPasswordWithOptions(context.Context, access.Principal, int64, string, *bool, *bool) (string, bool, bool, security.Change)
}

type AdminEmailChanger interface {
	AdminChangeEmail(context.Context, access.Principal, int64, string, *bool) (string, string, bool, security.Change)
}

type ForcedPasswordChanger interface {
	CompleteForcedPasswordChange(context.Context, string, string) security.Change
}

type Changes interface {
	ChangeEmail(context.Context, string, security.EmailChange) security.Change
	ChangePassword(context.Context, string, string, security.PasswordChange) security.Change
	RecoverPassword(context.Context, security.PasswordRecovery) security.Change
}

type PermChecker interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Actions struct {
	RegistrationAction
	Sessions
	Changes
	PermCheck     PermChecker
	PeerExtractor geoip.PeerExtractor
	GeoIP         geoip.Lookup
}

type endpoints struct {
	actions   Actions
	guard     Guard
	cookies   CookiePolicy
	responder transport.Responder
}

func Register(routes transport.Routes, s Actions, guard Guard, cookies CookiePolicy, responder transport.Responder) error {
	e := endpoints{actions: s, guard: guard, cookies: cookies, responder: responder}
	requireBearerOrPerm := func(perm string, fn func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc {
		if bg, ok := guard.(bearerOnlyGuard); ok {
			return bg.RequireBearerOnly(perm, fn)
		}
		return guard.RequirePermission(perm, fn)
	}
	for _, r := range []struct {
		method, path, permission string
		handle                   stdhttp.HandlerFunc
	}{
		{"GET", "/api/v1/auth/bootstrap/status", "", e.bootstrapStatus()},
		{"POST", "/api/v1/auth/bootstrap", "", e.bootstrapAdmin()},
		{"POST", "/api/v1/auth/register", "", e.register()},
		{"POST", "/api/v1/auth/login", "", e.login()},
		{"POST", "/api/v1/auth/elevated-bearer", "", guard.RequireSession(e.issueElevatedBearer)},
		{"POST", "/api/v1/auth/logout", "", guard.RequireSession(e.logout)},
		{"POST", "/api/v1/auth/logout-all", "", guard.RequireSession(e.logoutAll)},
		{"GET", "/api/v1/auth/session", "", guard.Optional(e.sessionStatus)},
		{"GET", "/api/v1/me/sessions", "", guard.RequireSession(e.listSessions)},
		{"DELETE", "/api/v1/me/sessions/{sessionId}", "", guard.RequireSession(e.revokeSession)},
		{"GET", "/api/v1/accounts/availability", "", e.availability()},
		{"PATCH", "/api/v1/me/email", "", guard.RequireSession(e.changeEmail)},
		{"PATCH", "/api/v1/me/password", "", guard.RequireSession(e.changePassword)},
		{"POST", "/api/v1/auth/password-reset", "", e.passwordReset()},
		{"POST", "/api/v1/auth/password-change-required", "", e.forcedPasswordChange()},
		{"POST", "/api/v1/admin/users", "admin.users.create", guard.RequirePermission("admin.users.create", e.adminCreateUser)},
		{"POST", "/api/v1/admin/users/bulk-restriction", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.bulkRestriction)},
		{"POST", "/api/v1/admin/users/bulk-unlock", "admin.users.write", guard.RequirePermission("admin.users.write", e.bulkUnlock)},
		{"GET", "/api/v1/admin/users/export", "admin.users.read", requireBearerOrPerm("admin.users.read", e.exportUsersCSV)},
		{"POST", "/api/v1/admin/users/{uid}/unlock", "admin.users.write", guard.RequirePermission("admin.users.write", e.unlockUser)},
		{"POST", "/api/v1/admin/users/{uid}/password-reset", "admin.users.write", guard.RequirePermission("admin.users.write", e.adminResetPassword)},
		{"PATCH", "/api/v1/admin/users/{uid}/email", "admin.users.write", requireBearerOrPerm("admin.users.write", e.adminChangeEmail)},
		{"GET", "/api/v1/admin/users/{uid}/sessions", "admin.users.read", guard.RequirePermission("admin.users.read", e.adminListSessions)},
		{"POST", "/api/v1/admin/users/{uid}/logout-all", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.adminLogoutAll)},
		{"PUT", "/api/v1/admin/users/{uid}/restriction", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.setRestriction)},
		{"DELETE", "/api/v1/admin/users/{uid}/restriction", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.clearRestriction)},
	} {
		id := r.method + " " + r.path
		if err := routes.AddRoute(transport.Route{
			ID:             id,
			Method:         r.method,
			Path:           r.path,
			Permission:     r.permission,
			OperationOwner: "accounts",
			OperationName:  id,
			Handle:         r.handle,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e endpoints) login() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var in LoginRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, in.DeviceFingerprint)
		res := e.actions.Login(r.Context(), signin.Input{
			Email:              in.Email,
			Identifier:         in.Identifier,
			Password:           in.Password,
			OTP:                in.TOTPCode,
			Code:               in.VerificationCode,
			UserAgent:          r.UserAgent(),
			DeviceFingerprint:  in.DeviceFingerprint,
			CancelDeactivation: in.CancelDeactivation,
			Locale:             preferredLocale(r),
			SessionMeta:        meta,
		})
		e.writeSignInResult(w, r, res)
	}
}

func sessionCookieTTL(expiresAt int64) time.Duration {
	if expiresAt > 0 {
		if ttl := time.Until(time.UnixMilli(expiresAt)); ttl > 0 {
			return ttl
		}
	}
	return session.DefaultSessionTTL
}

func (e endpoints) writeSignInResult(w stdhttp.ResponseWriter, r *stdhttp.Request, res signin.Result) {
	switch res.Decision {
	case signin.Authenticated:
		w.Header().Set("Cache-Control", "no-store")
		if e.cookies != nil {
			e.cookies.SetSessionForRequest(w, r, res.Token, sessionCookieTTL(res.ExpiresAt))
		}
		var uid int64
		if res.UID != nil {
			uid = *res.UID
		}
		e.responder.OK(w, r, AuthSessionData{
			AccountID: res.AccountID,
			UID:       uid,
			SessionID: res.SessionID,
			Factor:    res.Factor,
			ExpiresAt: formatRFC3339Millis(res.ExpiresAt),
		})
	case signin.InvalidInput:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
	case signin.PasswordTooLong:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
	case signin.OriginDenied:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.origin_denied", nil)
	case signin.CapacityDenied:
		e.writeRateLimited(w, r, res.RetryAfterSeconds)
	case signin.AccountBanned:
		if res.BannedUntil != nil && *res.BannedUntil > 0 {
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_banned_until", map[string]any{"until": formatRFC3339Millis(*res.BannedUntil)})
		} else {
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_banned", nil)
		}
	case signin.AccountMemorialized:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_memorialized", nil)
	case signin.AccountDeleted:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_deleted", nil)
	case signin.AccountDeactivating:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_deactivating", nil)
	case signin.NotDeactivating:
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.not_deactivating", nil)
	case signin.MagicLinkInvalid:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.magic_link_invalid", nil)
	case signin.MagicLinkDisabled:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.magic_link_disabled", nil)
	case signin.AccountLocked:
		e.writeError(w, r, stdhttp.StatusLocked, "accounts.account_locked", nil)
	case signin.MFAEnrollmentRequired:
		var params map[string]any
		if res.Token != "" {
			params = map[string]any{"enrollmentToken": res.Token, "expiresAt": formatRFC3339Millis(res.ExpiresAt)}
		}
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.mfa_enrollment_required", params)
	case signin.PasswordChangeRequired:
		var params map[string]any
		if res.Token != "" {
			params = map[string]any{"changeToken": res.Token, "expiresAt": formatRFC3339Millis(res.ExpiresAt)}
		}
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.password_change_required", params)
	case signin.AccountMissing, signin.PasswordMismatch:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.invalid_credentials", nil)
	case signin.TOTPRequired:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.totp_required", nil)
	case signin.TOTPFailed:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.totp_invalid", nil)
	case signin.EmailCodeRequired:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.email_code_required", nil)
	case signin.EmailCodeMalformed, signin.EmailProofFailed:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.email_code_invalid", nil)
	default:
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
	}
}

func (e endpoints) availability() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		email := r.URL.Query().Get("email")
		res := e.actions.EmailExists(r.Context(), email)
		switch res.State {
		case security.EmailPresent:
			e.responder.OK(w, r, AvailabilityData{Email: email, Available: false})
		case security.EmailAbsent:
			e.responder.OK(w, r, AvailabilityData{Email: email, Available: true})
		case security.InvalidEmail:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case security.EmailLookupRateLimited:
			e.writeRateLimited(w, r, res.RetryAfterSeconds)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
	}
}

func (e endpoints) sessionStatus(w stdhttp.ResponseWriter, r *stdhttp.Request, principal *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if principal == nil {
		e.responder.OK(w, r, SessionStatusData{Authenticated: false})
		return
	}
	uid := principal.UID
	e.responder.OK(w, r, SessionStatusData{
		Authenticated: true,
		AccountID:     principal.AccountID,
		UID:           &uid,
		SessionID:     principal.SessionID,
		AuthMethod:    string(principal.AuthMethod),
	})
}

func (e endpoints) issueElevatedBearer(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var in ElevatedBearerRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, "")
	var out session.ElevatedBearerOutcome
	if withCode, ok := e.actions.Sessions.(ElevatedBearerWith2FA); ok {
		out = withCode.IssueElevatedBearerWithCode(r.Context(), principal, in.Password, in.VerificationCode, meta)
	} else {
		out = e.actions.IssueElevatedBearer(r.Context(), principal, in.Password, meta)
	}
	switch out.Status {
	case session.ElevatedBearerIssued:
		e.responder.Created(w, r, ElevatedBearerData{
			Token:     out.Token,
			SessionID: out.SessionID,
			ExpiresAt: formatRFC3339Millis(out.ExpiresAt),
		})
	case session.ElevatedBearerInvalidInput:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
	case session.ElevatedBearerSessionExpired:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.session_not_found", nil)
	case session.ElevatedBearerPasswordTooLong:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
	case session.ElevatedBearerPasswordInvalid:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.old_password_invalid", nil)
	case session.ElevatedBearer2FARequired:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.mfa_code_required", nil)
	case session.ElevatedBearer2FAInvalid:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.verification_failed", nil)
	case session.ElevatedBearerRateLimited:
		e.writeRateLimited(w, r, out.RetryAfterSeconds)
	default:
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
	}
}

func (e endpoints) logout(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	res := e.actions.Logout(r.Context(), principal)
	if res.State != security.LoggedOut {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if e.cookies != nil {
		e.cookies.ClearSessionForRequest(w, r)
	}
	e.responder.NoContent(w, r)
}

func (e endpoints) logoutAll(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	keepCurrent := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("keepCurrent")), "true")
	if err := e.actions.LogoutAll(r.Context(), principal, keepCurrent); err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !keepCurrent && e.cookies != nil {
		e.cookies.ClearSessionForRequest(w, r)
	}
	e.responder.NoContent(w, r)
}

func (e endpoints) listSessions(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	rows, err := e.actions.ListSessions(r.Context(), principal.AccountID)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	out := make([]ActiveSessionData, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActiveSessionData{
			SessionID:  row.SessionID,
			UserAgent:  row.UserAgent,
			MaskedIP:   row.MaskedIP,
			GeoCountry: row.GeoCountry,
			GeoRegion:  row.GeoRegion,
			GeoCity:    row.GeoCity,
			Trusted:    row.Trusted,
			TrustedAt:  formatOptionalMillis(row.TrustedAt),
			CreatedAt:  formatRFC3339Millis(row.CreatedAt),
			LastSeenAt: formatRFC3339Millis(row.LastSeenAt),
			ExpiresAt:  formatRFC3339Millis(row.ExpiresAt),
			Current:    row.SessionID == principal.SessionID,
		})
	}
	e.responder.OK(w, r, out)
}

func (e endpoints) revokeSession(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	sid := strings.TrimSpace(r.PathValue("sessionId"))
	if sid == "" {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	ok, err := e.actions.RevokeOwnedSession(r.Context(), principal, sid)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	if !ok {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.session_not_found", nil)
		return
	}
	if sid == principal.SessionID && e.cookies != nil {
		e.cookies.ClearSessionForRequest(w, r)
	}
	e.responder.NoContent(w, r)
}

func (e endpoints) setRestriction(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in SetRestrictionRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	state := strings.ToLower(strings.TrimSpace(in.State))
	if state != "muted" && state != "banned" {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(in.Reason)) > 300 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var until *int64
	if in.Until != nil && strings.TrimSpace(*in.Until) != "" {
		ts, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(*in.Until))
		if parseErr != nil {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		ms := ts.UTC().UnixMilli()
		until = &ms
	} else if in.DurationSeconds != nil {
		if *in.DurationSeconds <= 0 {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		ms := time.Now().UTC().Add(time.Duration(*in.DurationSeconds) * time.Second).UnixMilli()
		until = &ms
	}
	res, err := e.actions.SetRestriction(r.Context(), actor, uid, state, until, in.Reason)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrCannotRestrictSelf):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.cannot_restrict_self", nil)
		case errors.Is(err, session.ErrCannotRestrictSuperAdmin):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.cannot_restrict_super_admin", nil)
		case errors.Is(err, session.ErrAccountFrozenForRestrict):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.account_deleted", nil)
		case api.IsMissing(err):
			e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	e.responder.OK(w, r, toRestrictionData(res))
}

func (e endpoints) clearRestriction(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	res, err := e.actions.ClearRestriction(r.Context(), actor, uid)
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toRestrictionData(res))
}

func (e endpoints) unlockUser(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	unlocker, ok := e.actions.Sessions.(AccountUnlocker)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	accountID, err := unlocker.UnlockAccount(r.Context(), actor, uid)
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, UnlockAccountData{
		AccountID: accountID,
		UID:       uid,
		Unlocked:  true,
	})
}

func (e endpoints) adminListSessions(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ctrl, ok := e.actions.Sessions.(AdminSessionController)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	_, rows, err := ctrl.AdminListSessions(r.Context(), uid)
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	out := make([]ActiveSessionData, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActiveSessionData{
			SessionID:  row.SessionID,
			UserAgent:  row.UserAgent,
			MaskedIP:   row.MaskedIP,
			GeoCountry: row.GeoCountry,
			GeoRegion:  row.GeoRegion,
			GeoCity:    row.GeoCity,
			Trusted:    row.Trusted,
			TrustedAt:  formatOptionalMillis(row.TrustedAt),
			CreatedAt:  formatRFC3339Millis(row.CreatedAt),
			LastSeenAt: formatRFC3339Millis(row.LastSeenAt),
			ExpiresAt:  formatRFC3339Millis(row.ExpiresAt),
			Current:    false,
		})
	}
	e.responder.OK(w, r, out)
}

func (e endpoints) adminLogoutAll(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ctrl, ok := e.actions.Sessions.(AdminSessionController)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	accountID, count, err := ctrl.AdminLogoutAll(r.Context(), actor, uid)
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, AdminLogoutAllData{
		AccountID:       accountID,
		UID:             uid,
		RevokedSessions: count,
	})
}

func (e endpoints) adminResetPassword(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in AdminPasswordResetRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	var (
		accountID       string
		sessionsRevoked bool
		mustChange      bool
		res             security.Change
	)
	if optResetter, ok := e.actions.Changes.(AdminPasswordResetterWithOptions); ok {
		accountID, sessionsRevoked, mustChange, res = optResetter.AdminResetPasswordWithOptions(r.Context(), actor, uid, in.NewPassword, in.RevokeSessions, in.MustChangePassword)
	} else if resetter, ok := e.actions.Changes.(AdminPasswordResetter); ok {
		accountID, sessionsRevoked, res = resetter.AdminResetPassword(r.Context(), actor, uid, in.NewPassword, in.RevokeSessions)
	} else {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	if res.Code == security.PasswordChanged {
		e.responder.OK(w, r, AdminPasswordResetData{
			AccountID:          accountID,
			UID:                uid,
			Reset:              true,
			SessionsRevoked:    sessionsRevoked,
			MustChangePassword: mustChange,
		})
		return
	}
	if res.Code == security.PasswordSessionUnavailable && api.IsMissing(res.Cause) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	e.writeChangeError(w, r, res)
}

func (e endpoints) adminChangeEmail(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	changer, ok := e.actions.Changes.(AdminEmailChanger)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in AdminChangeEmailRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	accountID, updatedEmail, revoked, res := changer.AdminChangeEmail(r.Context(), actor, uid, in.Email, in.RevokeSessions)
	if res.Code == security.EmailChanged {
		e.responder.OK(w, r, AdminChangeEmailData{
			AccountID:       accountID,
			UID:             uid,
			Email:           updatedEmail,
			SessionsRevoked: revoked,
		})
		return
	}
	if res.Code == security.EmailSessionUnavailable && api.IsMissing(res.Cause) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	e.writeChangeError(w, r, res)
}

func (e endpoints) forcedPasswordChange() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		changer, ok := e.actions.Changes.(ForcedPasswordChanger)
		if !ok {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		var in ForcedPasswordChangeRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		res := changer.CompleteForcedPasswordChange(r.Context(), in.ChangeToken, in.NewPassword)
		if res.Code == security.PasswordChanged {
			e.responder.OK(w, r, PasswordUpdatedData{Updated: true})
			return
		}
		e.writeChangeError(w, r, res)
	}
}

func toRestrictionData(r api.RestrictedAccount) RestrictionData {
	state := r.RestrictionState
	if state == "" {
		state = "active"
	}
	return RestrictionData{
		AccountID:         r.AccountID,
		UID:               r.UID,
		RestrictionState:  state,
		MutedUntil:        formatOptionalMillis(r.MutedUntil),
		BannedUntil:       formatOptionalMillis(r.BannedUntil),
		RestrictionReason: r.RestrictionReason,
		RestrictedAt:      formatOptionalMillis(r.RestrictedAt),
	}
}
