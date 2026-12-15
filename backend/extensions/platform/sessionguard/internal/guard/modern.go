package guard

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/cookie"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/locales"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

const (
	patTokenPrefix     = "kr_pat_"
	serviceTokenPrefix = "kr_sa_"
	captchaTokenHeader = "X-Captcha-Token"
)

var (
	sessionDecision    = audit.Define("guard.session")
	permissionDecision = audit.Define("guard.permission")
)

type Options struct {
	Resolver            access.SessionResolver
	DirectResolver      access.DirectSessionResolver
	PermCheck           access.PermissionCheck
	DirectPerm          access.DirectPermissionCheck
	ComplianceEvaluator access.ComplianceEvaluator
	PATResolver          access.PATResolver
	ServiceTokenResolver access.ServiceTokenResolver
	CapabilityGuard     access.CapabilityGuard
	CaptchaGuard        access.CaptchaGuard
	LevelGuard          access.LevelGuard
	Recorder            audit.Recorder
	Policy              admission.Policy
	Responder           transport.Responder
	Clock               clock.Source
	Cookies             cookie.CookiePolicy
}

type Auth struct {
	resolver            access.SessionResolver
	directResolver      access.DirectSessionResolver
	permCheck           access.PermissionCheck
	directPerm          access.DirectPermissionCheck
	complianceEvaluator access.ComplianceEvaluator
	patResolver          access.PATResolver
	serviceTokenResolver access.ServiceTokenResolver
	capabilityGuard     access.CapabilityGuard
	captchaGuard        access.CaptchaGuard
	levelGuard          access.LevelGuard
	recorder            audit.Recorder
	policy              admission.Policy
	responder           transport.Responder
	clock               clock.Source
	cookies             cookie.CookiePolicy
}

// NewModernAuth builds an Auth guard using SessionResolver + PermissionCheck + Responder.
func NewModernAuth(resolver access.SessionResolver, permCheck access.PermissionCheck, recorder audit.Recorder, policy admission.Policy, responder transport.Responder) *Auth {
	return NewModernAuthWithOptions(Options{
		Resolver:  resolver,
		PermCheck: permCheck,
		Recorder:  recorder,
		Policy:    policy,
		Responder: responder,
	})
}

// NewModernAuthWithOptions builds an Auth guard with optional bypass-cache direct primary
// resolvers (for RequireBearerOnly) and a controllable clock source.
func NewModernAuthWithOptions(opts Options) *Auth {
	return &Auth{
		resolver:            opts.Resolver,
		directResolver:      opts.DirectResolver,
		permCheck:           opts.PermCheck,
		directPerm:          opts.DirectPerm,
		complianceEvaluator: opts.ComplianceEvaluator,
		patResolver:          opts.PATResolver,
		serviceTokenResolver: opts.ServiceTokenResolver,
		capabilityGuard:     opts.CapabilityGuard,
		captchaGuard:        opts.CaptchaGuard,
		levelGuard:          opts.LevelGuard,
		recorder:            opts.Recorder,
		policy:              opts.Policy,
		responder:           opts.Responder,
		clock:               opts.Clock,
		cookies:             opts.Cookies,
	}
}

func (a *Auth) nowMillis() int64 {
	return clock.Now(a.clock).UnixMilli()
}

// Denied credentials establish no actor. Only the router may identify the object.
func (a *Auth) recordRejection(ctx context.Context, action audit.Action, outcome audit.Outcome) {
	if a.recorder == nil {
		return
	}
	var target audit.Reference
	if route, ok := transport.DispatchedOperation(ctx); ok && route.Owner != "" && route.Name != "" {
		target = audit.Ref("operation", route.Owner+"\x00"+route.Name)
	}
	audit.Emit(ctx, a.recorder, audit.Event{Action: action, Object: target, Outcome: outcome})
}

// Optional resolves the caller if Bearer (including PAT) or session cookie is present, passing nil when anonymous.
// Banned credentials degrade to guest read-only access on Optional public endpoints.
func (a *Auth) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, method, ok := a.extractAnyCredential(r)
		if !ok {
			next(w, r, nil)
			return
		}
		var (
			principal access.Principal
			valid     bool
			err       error
		)
		if method == access.AuthBearer && strings.HasPrefix(raw, patTokenPrefix) && a.patResolver != nil {
			principal, valid, err = a.patResolver(r.Context(), raw)
			method = access.AuthPAT
		} else if method == access.AuthBearer && strings.HasPrefix(raw, serviceTokenPrefix) && a.serviceTokenResolver != nil {
			principal, valid, err = a.serviceTokenResolver(r.Context(), raw)
			method = access.AuthServiceAccount
		} else {
			if a.resolver == nil {
				next(w, r, nil)
				return
			}
			principal, valid, err = a.resolver(r.Context(), raw)
		}
		if err != nil {
			a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
			return
		}
		if !valid || principal.IsBanned(a.nowMillis()) || principal.IsFrozen() {
			next(w, r, nil)
			return
		}
		principal.AuthMethod = method
		next(w, r, &principal)
	}
}

// RequireSession enforces Stages 1 (Authenticate + not banned) and 2 (Cookie-mutation CSRF/Origin check).
// Muted accounts are permitted here so they can browse, log out, manage sessions, change passwords,
// or delete their own history/content.
func (a *Auth) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, release, ok := a.authenticateAny(w, r)
		if !ok {
			return
		}
		if release != nil {
			defer release()
		}
		if !a.checkCookieOrigin(w, r, principal) {
			return
		}
		next(w, r, principal)
	}
}

// RequireActiveSession enforces Stages 1 (Authenticate + not banned + not muted) and 2 (Cookie-mutation Origin).
// Use on community UGC write endpoints (videos, comments, danmaku, votes, follows, tags, profiles, uploads, etc.).
func (a *Auth) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, release, ok := a.authenticateAny(w, r)
		if !ok {
			return
		}
		if release != nil {
			defer release()
		}
		if !a.checkCookieOrigin(w, r, principal) {
			return
		}
		if principal.IsMuted(a.nowMillis()) {
			a.recordRejection(r.Context(), sessionDecision, audit.Denied)
			a.writeRestrictionError(w, r, "auth.account_muted", "auth.account_muted_until", principal.MutedUntil)
			return
		}
		next(w, r, principal)
	}
}

// RequirePermission enforces Stages 1 (Authenticate + not banned), 2 (Cookie-mutation Origin), and 3 (RBAC permission code).
func (a *Auth) RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, release, ok := a.authenticateAny(w, r)
		if !ok {
			return
		}
		if release != nil {
			defer release()
		}
		if !a.checkCookieOrigin(w, r, principal) {
			return
		}
		if !a.authorizePermission(w, r, principal, permission, false) {
			return
		}
		next(w, r, principal)
	}
}

// RequireBearerOnly enforces non-cookie Authorization: Bearer authentication + RBAC permission.
// Explicitly routes through bypass-cache primary resolvers when wired.
// Cookie-only requests are explicitly rejected with 401 auth.bearer_required.
func (a *Auth) RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, hasBearer := cookie.ReadBearer(r)
		if !hasBearer {
			a.recordRejection(r.Context(), sessionDecision, audit.Denied)
			if a.cookies.ReadSession(r) != "" {
				a.writeModernError(w, r, http.StatusUnauthorized, "auth.bearer_required", nil)
				return
			}
			a.writeModernError(w, r, http.StatusUnauthorized, "auth.unauthenticated", nil)
			return
		}
		var (
			principal access.Principal
			valid     bool
			err       error
		)
		switch {
		case a.directResolver != nil:
			principal, valid, err = a.directResolver(r.Context(), token)
		case a.resolver != nil:
			principal, valid, err = a.resolver(r.Context(), token)
		default:
			a.recordRejection(r.Context(), sessionDecision, audit.Failed)
			a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
			return
		}
		if err != nil {
			a.recordRejection(r.Context(), sessionDecision, audit.Failed)
			a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
			return
		}
		if !valid {
			a.recordRejection(r.Context(), sessionDecision, audit.Denied)
			a.writeModernError(w, r, http.StatusUnauthorized, "auth.unauthenticated", nil)
			return
		}
		if principal.IsBanned(a.nowMillis()) {
			a.recordRejection(r.Context(), sessionDecision, audit.Denied)
			a.writeRestrictionError(w, r, "auth.account_banned", "auth.account_banned_until", principal.BannedUntil)
			return
		}
		if !a.checkLifecycleState(w, r, principal) {
			return
		}
		principal.AuthMethod = access.AuthBearer
		if permission != "" && !a.authorizePermission(w, r, principal, permission, true) {
			return
		}
		next(w, r, principal)
	}
}

func (a *Auth) authenticateAny(w http.ResponseWriter, r *http.Request) (access.Principal, func(), bool) {
	raw, method, ok := a.extractAnyCredential(r)
	if !ok {
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusUnauthorized, "auth.unauthenticated", nil)
		return access.Principal{}, nil, false
	}
	var (
		principal access.Principal
		valid     bool
		err       error
	)
	if method == access.AuthBearer && strings.HasPrefix(raw, patTokenPrefix) && a.patResolver != nil {
		principal, valid, err = a.patResolver(r.Context(), raw)
		method = access.AuthPAT
	} else if method == access.AuthBearer && strings.HasPrefix(raw, serviceTokenPrefix) && a.serviceTokenResolver != nil {
		principal, valid, err = a.serviceTokenResolver(r.Context(), raw)
		method = access.AuthServiceAccount
	} else {
		if a.resolver == nil {
			a.recordRejection(r.Context(), sessionDecision, audit.Failed)
			a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
			return access.Principal{}, nil, false
		}
		principal, valid, err = a.resolver(r.Context(), raw)
	}
	if err != nil {
		a.recordRejection(r.Context(), sessionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return access.Principal{}, nil, false
	}
	if !valid {
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusUnauthorized, "auth.unauthenticated", nil)
		return access.Principal{}, nil, false
	}
	if principal.IsBanned(a.nowMillis()) {
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeRestrictionError(w, r, "auth.account_banned", "auth.account_banned_until", principal.BannedUntil)
		return access.Principal{}, nil, false
	}
	if !a.checkLifecycleState(w, r, principal) {
		return access.Principal{}, nil, false
	}
	var release func()
	if (method == access.AuthPAT || method == access.AuthServiceAccount) && a.policy != nil {
		rel, allowed, retryAfter := admission.BeginWithRetry(r.Context(), a.policy, admission.OpenAPI, admission.VerifiedUUID(principal.AccountID))
		if !allowed {
			if rel != nil {
				rel()
			}
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			a.recordRejection(r.Context(), sessionDecision, audit.Denied)
			a.writeModernError(w, r, http.StatusTooManyRequests, "auth.openapi_rate_limited", map[string]any{"retryAfter": retryAfter})
			return access.Principal{}, nil, false
		}
		release = rel
	}
	principal.AuthMethod = method
	return principal, release, true
}

func (a *Auth) checkLifecycleState(w http.ResponseWriter, r *http.Request, principal access.Principal) bool {
	switch principal.LifecycleState {
	case access.LifecycleMemorialized:
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusForbidden, "auth.account_memorialized", nil)
		return false
	case access.LifecycleDeactivating:
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusForbidden, "auth.account_deactivating", nil)
		return false
	case access.LifecycleSoftDeleted:
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusForbidden, "auth.account_deleted", nil)
		return false
	case access.LifecycleAnonymized:
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusUnauthorized, "auth.unauthenticated", nil)
		return false
	default:
		return true
	}
}

// EvaluateCompliance checks age-rating and youth-mode access rules without writing an HTTP response.
func (a *Auth) EvaluateCompliance(ctx context.Context, principal *access.Principal, contentRating string, youthApproved bool) (access.ComplianceDecision, error) {
	if a.complianceEvaluator != nil {
		return a.complianceEvaluator(ctx, principal, contentRating, youthApproved)
	}
	if contentRating == access.RatingAdult && (principal == nil || !principal.AgeVerified || principal.IsMinor) {
		return access.ComplianceDecision{Allowed: false, Code: "age_restricted"}, nil
	}
	if principal != nil && principal.YouthMode && !youthApproved {
		return access.ComplianceDecision{Allowed: false, Code: "youth_pool_only", YouthOnly: true}, nil
	}
	return access.ComplianceDecision{Allowed: true, YouthOnly: principal != nil && principal.YouthMode}, nil
}

// CheckCompliance evaluates compliance policy and writes a localized 403/503 error response on denial.
func (a *Auth) CheckCompliance(w http.ResponseWriter, r *http.Request, principal *access.Principal, contentRating string, youthApproved bool) (access.ComplianceDecision, bool) {
	decision, err := a.EvaluateCompliance(r.Context(), principal, contentRating, youthApproved)
	if err != nil {
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return access.ComplianceDecision{}, false
	}
	if decision.Allowed {
		return decision, true
	}
	switch decision.Code {
	case "youth_curfew":
		a.writeModernError(w, r, http.StatusForbidden, "auth.youth_curfew", nil)
	case "youth_quota_exceeded":
		a.writeModernError(w, r, http.StatusForbidden, "auth.youth_quota_exceeded", nil)
	case "youth_pool_only":
		a.writeModernError(w, r, http.StatusForbidden, "auth.youth_pool_only", nil)
	default:
		a.writeModernError(w, r, http.StatusForbidden, "auth.age_restricted", nil)
	}
	return decision, false
}

// RequireScope verifies that a PAT principal holds the required OAuth/API scope.
// Interactive Cookie and Bearer session principals always pass.
func (a *Auth) RequireScope(w http.ResponseWriter, r *http.Request, p access.Principal, scope string) bool {
	if p.HasScope(scope) {
		return true
	}
	a.recordRejection(r.Context(), permissionDecision, audit.Denied)
	a.writeModernError(w, r, http.StatusForbidden, "auth.scope_forbidden", map[string]any{"scope": scope})
	return false
}

// RequireCapability verifies that the principal does not have an active restriction
// on the named fine-grained capability (passes through when no CapabilityGuard is registered).
func (a *Auth) RequireCapability(w http.ResponseWriter, r *http.Request, p access.Principal, capability string) bool {
	if a.capabilityGuard == nil || capability == "" {
		return true
	}
	decision, err := a.capabilityGuard(r.Context(), p.AccountID, capability)
	if err != nil {
		a.recordRejection(r.Context(), permissionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return false
	}
	if decision.Allowed {
		return true
	}
	a.recordRejection(r.Context(), permissionDecision, audit.Denied)
	params := map[string]any{"capability": capability}
	if decision.Reason != "" {
		params["reason"] = decision.Reason
	}
	if decision.ExpiresAt != nil && *decision.ExpiresAt > 0 {
		params["until"] = time.UnixMilli(*decision.ExpiresAt).UTC().Format(time.RFC3339)
	}
	a.writeModernError(w, r, http.StatusForbidden, "auth.capability_restricted", params)
	return false
}

// RequireCaptcha evaluates whether action requires human verification and checks
// the X-Captcha-Token request header (passes through when no CaptchaGuard is registered).
func (a *Auth) RequireCaptcha(w http.ResponseWriter, r *http.Request, action, remotePeer, accountID string) bool {
	if a.captchaGuard == nil || action == "" {
		return true
	}
	token := strings.TrimSpace(r.Header.Get(captchaTokenHeader))
	allowed, required, err := a.captchaGuard(r.Context(), action, remotePeer, accountID, token)
	if err != nil {
		a.recordRejection(r.Context(), sessionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return false
	}
	if allowed || !required {
		return true
	}
	a.recordRejection(r.Context(), sessionDecision, audit.Denied)
	a.writeModernError(w, r, http.StatusForbidden, "auth.captcha_required", map[string]any{"action": action})
	return false
}

// RequireLevel verifies that the principal meets the minimum community level
// threshold for action (passes through when no LevelGuard is registered).
func (a *Auth) RequireLevel(w http.ResponseWriter, r *http.Request, p access.Principal, action string) bool {
	if a.levelGuard == nil || action == "" {
		return true
	}
	allowed, requiredLevel, currentLevel, err := a.levelGuard(r.Context(), p.AccountID, action)
	if err != nil {
		a.recordRejection(r.Context(), permissionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return false
	}
	if allowed {
		return true
	}
	a.recordRejection(r.Context(), permissionDecision, audit.Denied)
	a.writeModernError(w, r, http.StatusForbidden, "auth.level_insufficient", map[string]any{
		"requiredLevel": requiredLevel,
		"currentLevel":  currentLevel,
	})
	return false
}

func (a *Auth) writeRestrictionError(w http.ResponseWriter, r *http.Request, permanentCode, timedCode string, until *int64) {
	if until != nil && *until > 0 {
		ts := time.UnixMilli(*until).UTC().Format(time.RFC3339)
		a.writeModernError(w, r, http.StatusForbidden, timedCode, map[string]any{"until": ts})
		return
	}
	a.writeModernError(w, r, http.StatusForbidden, permanentCode, nil)
}

func (a *Auth) checkCookieOrigin(w http.ResponseWriter, r *http.Request, principal access.Principal) bool {
	if principal.AuthMethod != access.AuthCookie {
		return true
	}
	mutating := transport.IsCookieMutation(r.Context())
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		mutating = true
	}
	if !mutating {
		return true
	}
	if !admission.AllowOrigin(r.Context(), a.policy, admission.Guarded) {
		a.recordRejection(r.Context(), sessionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusForbidden, "auth.origin_forbidden", nil)
		return false
	}
	return true
}

func (a *Auth) authorizePermission(w http.ResponseWriter, r *http.Request, principal access.Principal, permission string, direct bool) bool {
	if permission == "" {
		return true
	}
	var (
		allowed bool
		err     error
	)
	switch {
	case direct && a.directPerm != nil:
		allowed, err = a.directPerm(r.Context(), principal, permission)
	case a.permCheck != nil:
		allowed, err = a.permCheck(r.Context(), principal, permission)
	default:
		a.recordRejection(r.Context(), permissionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return false
	}
	if err != nil {
		a.recordRejection(r.Context(), permissionDecision, audit.Failed)
		a.writeModernError(w, r, http.StatusServiceUnavailable, "auth.unavailable", nil)
		return false
	}
	if !allowed {
		a.recordRejection(r.Context(), permissionDecision, audit.Denied)
		a.writeModernError(w, r, http.StatusForbidden, "auth.forbidden", nil)
		return false
	}
	return true
}

func (a *Auth) extractAnyCredential(r *http.Request) (string, access.AuthMethod, bool) {
	if token, ok := cookie.ReadBearer(r); ok {
		return token, access.AuthBearer, true
	}
	if token := a.cookies.ReadSession(r); token != "" {
		return token, access.AuthCookie, true
	}
	return "", "", false
}

// writeModernError emits a localized JSON ErrorEnvelope and NEVER strips CORS headers.
func (a *Auth) writeModernError(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any) {
	if a.responder != nil {
		transport.WriteError(a.responder, w, r, locales.Catalog(), status, code, params)
		return
	}
	loc, msg := locales.Catalog().Render(transport.AcceptedLocales(r.Context()), code, params)
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Language", loc)
	transport.MergeVary(h, "Accept-Language")
	var reqID string
	if info, ok := operation.From(r.Context()); ok {
		reqID = info.CorrelationID
	}
	if status >= 500 {
		transport.ReportResult(r.Context(), transport.DependencyFailure)
	} else {
		transport.ReportResult(r.Context(), transport.BusinessFailure)
	}
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:      code,
			Message:   msg,
			Params:    params,
			RequestID: reqID,
		},
	})
}
