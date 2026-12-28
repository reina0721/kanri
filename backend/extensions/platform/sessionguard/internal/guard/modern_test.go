package guard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/cookie"
)

func TestRequireBearerOnlyRejectsCookiesAndPreservesCORS(t *testing.T) {
	resolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "valid-admin" {
			return access.Principal{AccountID: "0194f000-0000-7000-8000-000000000001", UID: 1, SessionID: "s1"}, true, nil
		}
		if tok == "valid-user" {
			return access.Principal{AccountID: "0194f000-0000-7000-8000-000000000002", UID: 2, SessionID: "s2"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	perms := access.PermissionCheck(func(_ context.Context, p access.Principal, perm string) (bool, error) {
		return p.UID == 1 && perm == "admin.secrets.read", nil
	})
	auth := NewModernAuth(resolver, perms, nil, nil, nil)

	var called bool
	h := auth.RequireBearerOnly("admin.secrets.read", func(w http.ResponseWriter, _ *http.Request, p access.Principal) {
		called = true
		if p.AuthMethod != access.AuthBearer || p.UID != 1 {
			t.Errorf("unexpected principal %+v", p)
		}
		w.WriteHeader(http.StatusOK)
	})

	// 1. Cookie-only request must return 401 auth.bearer_required and preserve CORS headers!
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/staging", nil)
	req.AddCookie(&http.Cookie{Name: cookie.SessionCookieName, Value: "valid-admin"})
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans", "en"}))
	w := httptest.NewRecorder()
	w.Header().Set("Access-Control-Allow-Origin", "https://console.example.com")
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || w.Header().Get("Access-Control-Allow-Origin") != "https://console.example.com" || w.Header().Get("Content-Language") != "zh-Hans" {
		t.Fatalf("cookie rejection: code=%d cors=%q lang=%q", w.Code, w.Header().Get("Access-Control-Allow-Origin"), w.Header().Get("Content-Language"))
	}
	var env transport.ErrorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Error.Code != "auth.bearer_required" {
		t.Fatalf("expected auth.bearer_required, got %+v (%v)", env, err)
	}

	// 2. Bearer without permission must return 403 auth.forbidden and preserve CORS headers!
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/staging", nil)
	req2.Header.Set("Authorization", "Bearer valid-user")
	w2 := httptest.NewRecorder()
	w2.Header().Set("Access-Control-Allow-Origin", "https://console.example.com")
	h.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden || w2.Header().Get("Access-Control-Allow-Origin") != "https://console.example.com" {
		t.Fatalf("forbidden: code=%d cors=%q", w2.Code, w2.Header().Get("Access-Control-Allow-Origin"))
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &env); err != nil || env.Error.Code != "auth.forbidden" {
		t.Fatalf("expected auth.forbidden, got %+v (%v)", env, err)
	}

	// 3. Valid Bearer + permission succeeds.
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/staging", nil)
	req3.Header.Set("Authorization", "Bearer valid-admin")
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)
	if !called || w3.Code != http.StatusOK {
		t.Fatalf("expected 200 and handler invocation, got called=%t code=%d", called, w3.Code)
	}
}

type denyOriginPolicy struct{}

func (denyOriginPolicy) Begin(context.Context, admission.Class, admission.Subject) (func(), bool) {
	return func() {}, true
}
func (denyOriginPolicy) AllowOrigin(context.Context, admission.Class) bool { return false }

type auditSink struct{ events []audit.Event }

func (a *auditSink) Record(_ context.Context, e audit.Event) error {
	a.events = append(a.events, e)
	return nil
}

func TestCookieMutationOriginEnforcementAndBearerExemption(t *testing.T) {
	resolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "valid" {
			return access.Principal{AccountID: "acct-1", UID: 7, SessionID: "s1"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	sink := &auditSink{}
	auth := NewModernAuth(resolver, nil, sink, denyOriginPolicy{}, nil)
	h := auth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusNoContent)
	})

	// Cookie POST with denied origin -> 403 auth.origin_forbidden + audit event
	req := httptest.NewRequest(http.MethodPost, "/api/v1/me/profile", nil)
	req.AddCookie(&http.Cookie{Name: cookie.SessionCookieName, Value: "valid"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || len(sink.events) != 1 {
		t.Fatalf("expected 403 and 1 audit event, got code=%d events=%d", w.Code, len(sink.events))
	}

	// Bearer POST is exempt from browser cookie origin checks -> 204
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/me/profile", nil)
	req2.Header.Set("Authorization", "Bearer valid")
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	if w2.Code != http.StatusNoContent {
		t.Fatalf("expected Bearer POST to succeed with 204, got %d", w2.Code)
	}
}

func TestMutedAndBannedRestrictionsAndBearerOnlyDirectBypass(t *testing.T) {
	future := int64(2000000000000)
	var cachedCalls, directCalls, directPermCalls int
	cachedResolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		cachedCalls++
		switch tok {
		case "muted":
			return access.Principal{AccountID: "acct-m", UID: 10, SessionID: "sm", MutedUntil: &future}, true, nil
		case "banned":
			return access.Principal{AccountID: "acct-b", UID: 11, SessionID: "sb", BannedUntil: &future}, true, nil
		case "admin":
			return access.Principal{AccountID: "acct-a", UID: 1, SessionID: "sa"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	directResolver := access.DirectSessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		directCalls++
		if tok == "admin" {
			return access.Principal{AccountID: "acct-a", UID: 1, SessionID: "sa"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	cachedPerm := access.PermissionCheck(func(_ context.Context, _ access.Principal, _ string) (bool, error) {
		return true, nil
	})
	directPerm := access.DirectPermissionCheck(func(_ context.Context, p access.Principal, perm string) (bool, error) {
		directPermCalls++
		return p.UID == 1 && perm == "admin.secrets.read", nil
	})
	auth := NewModernAuthWithOptions(Options{
		Resolver:       cachedResolver,
		DirectResolver: directResolver,
		PermCheck:      cachedPerm,
		DirectPerm:     directPerm,
	})

	// 1. Muted user: RequireSession succeeds (logout/browse/password), RequireActiveSession fails 403 auth.account_muted_until.
	reqMuted := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	reqMuted.Header.Set("Authorization", "Bearer muted")
	w := httptest.NewRecorder()
	auth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) { w.WriteHeader(http.StatusNoContent) }).ServeHTTP(w, reqMuted)
	if w.Code != http.StatusNoContent {
		t.Fatalf("muted RequireSession = %d, want 204", w.Code)
	}

	w2 := httptest.NewRecorder()
	auth.RequireActiveSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) { w.WriteHeader(http.StatusCreated) }).ServeHTTP(w2, reqMuted)
	var env transport.ErrorEnvelope
	if w2.Code != http.StatusForbidden || json.Unmarshal(w2.Body.Bytes(), &env) != nil || env.Error.Code != "auth.account_muted_until" {
		t.Fatalf("muted RequireActiveSession = %d %+v", w2.Code, env)
	}

	// 2. Banned user: RequireSession fails 403 auth.account_banned_until; Optional degrades to guest (nil principal).
	reqBanned := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	reqBanned.Header.Set("Authorization", "Bearer banned")
	w3 := httptest.NewRecorder()
	auth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) { w.WriteHeader(http.StatusOK) }).ServeHTTP(w3, reqBanned)
	if w3.Code != http.StatusForbidden || json.Unmarshal(w3.Body.Bytes(), &env) != nil || env.Error.Code != "auth.account_banned_until" {
		t.Fatalf("banned RequireSession = %d %+v", w3.Code, env)
	}

	var optPrincipal *access.Principal
	w4 := httptest.NewRecorder()
	auth.Optional(func(w http.ResponseWriter, _ *http.Request, p *access.Principal) {
		optPrincipal = p
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w4, reqBanned)
	if w4.Code != http.StatusOK || optPrincipal != nil {
		t.Fatalf("banned Optional should degrade to guest nil principal, got code=%d p=%+v", w4.Code, optPrincipal)
	}

	// 3. RequireBearerOnly MUST call directResolver + directPerm (never cachedResolver).
	beforeCached := cachedCalls
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/v1/admin/secrets/db", nil)
	reqAdmin.Header.Set("Authorization", "Bearer admin")
	w5 := httptest.NewRecorder()
	auth.RequireBearerOnly("admin.secrets.read", func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w5, reqAdmin)
	if w5.Code != http.StatusOK || cachedCalls != beforeCached || directCalls != 1 || directPermCalls != 1 {
		t.Fatalf("RequireBearerOnly direct bypass failed: code=%d cachedDelta=%d direct=%d directPerm=%d", w5.Code, cachedCalls-beforeCached, directCalls, directPermCalls)
	}
}

func TestUnregisteredGuardsPassThrough(t *testing.T) {
	resolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "sess-tok" {
			return access.Principal{AccountID: "acct-1", UID: 1}, true, nil
		}
		return access.Principal{}, false, nil
	})
	auth := NewModernAuthWithOptions(Options{Resolver: resolver})

	p := access.Principal{AccountID: "acct-1", UID: 1, AuthMethod: access.AuthBearer}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil)
	w := httptest.NewRecorder()
	if !auth.RequireScope(w, req, p, "videos:write") {
		t.Fatal("Bearer session must pass RequireScope")
	}
	if !auth.RequireCapability(w, req, p, "danmaku") {
		t.Fatal("nil CapabilityGuard must pass through")
	}
	if !auth.RequireCaptcha(w, req, "register", "192.0.2.1", "acct-1") {
		t.Fatal("nil CaptchaGuard must pass through")
	}
	if !auth.RequireLevel(w, req, p, "comment.post") {
		t.Fatal("nil LevelGuard must pass through")
	}

	// PAT prefix without registered PATResolver falls through to SessionResolver (401).
	reqPAT := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	reqPAT.Header.Set("Authorization", "Bearer kr_pat_unknown")
	wPAT := httptest.NewRecorder()
	auth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wPAT, reqPAT)
	if wPAT.Code != http.StatusUnauthorized {
		t.Fatalf("PAT without resolver = %d, want 401", wPAT.Code)
	}
}

func TestPATCapabilityCaptchaAndLevelGuardsAllowAndDeny(t *testing.T) {
	exp := int64(1900000000000)
	patResolver := access.PATResolver(func(_ context.Context, raw string) (access.Principal, bool, error) {
		switch raw {
		case "kr_pat_readonly":
			return access.Principal{AccountID: "acct-pat", UID: 42, TokenID: "pat-1", ScopeList: "videos:read profile:read"}, true, nil
		case "kr_pat_star":
			return access.Principal{AccountID: "acct-pat", UID: 42, TokenID: "pat-2", ScopeList: "*"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	capGuard := access.CapabilityGuard(func(_ context.Context, accountID, capability string) (access.CapabilityDecision, error) {
		if accountID == "acct-pat" && capability == "danmaku" {
			return access.CapabilityDecision{Allowed: false, Reason: "spam", ExpiresAt: &exp}, nil
		}
		return access.CapabilityDecision{Allowed: true}, nil
	})
	captchaGuard := access.CaptchaGuard(func(_ context.Context, action, remotePeer, accountID, token string) (bool, bool, error) {
		if action == "comment" {
			return token == "valid-captcha", true, nil
		}
		return true, false, nil
	})
	levelGuard := access.LevelGuard(func(_ context.Context, accountID, action string) (bool, int, int, error) {
		if action == "danmaku.advanced" {
			return false, 3, 1, nil
		}
		return true, 1, 1, nil
	})

	auth := NewModernAuthWithOptions(Options{
		Resolver: func(context.Context, string) (access.Principal, bool, error) {
			return access.Principal{}, false, nil
		},
		PATResolver:     patResolver,
		CapabilityGuard: capGuard,
		CaptchaGuard:    captchaGuard,
		LevelGuard:      levelGuard,
	})

	// 1. PAT authentication + RequireScope allow & deny (with zh-Hans localization).
	var resolved access.Principal
	req := httptest.NewRequest(http.MethodPost, "/api/v1/videos", nil)
	req.Header.Set("Authorization", "Bearer kr_pat_readonly")
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans", "en"}))
	w := httptest.NewRecorder()
	auth.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		resolved = p
		if !auth.RequireScope(w, r, p, "videos:read") {
			t.Error("expected videos:read scope to pass")
			return
		}
		if auth.RequireScope(w, r, p, "videos:write") {
			t.Error("expected videos:write scope to fail")
			return
		}
	}).ServeHTTP(w, req)
	var env transport.ErrorEnvelope
	if resolved.AuthMethod != access.AuthPAT || resolved.TokenID != "pat-1" {
		t.Fatalf("unexpected PAT principal: %+v", resolved)
	}
	if w.Code != http.StatusForbidden || json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Error.Code != "auth.scope_forbidden" || w.Header().Get("Content-Language") != "zh-Hans" {
		t.Fatalf("scope denial = code %d lang %q env %+v", w.Code, w.Header().Get("Content-Language"), env)
	}

	// Wildcard PAT passes any scope and works on Optional too.
	reqStar := httptest.NewRequest(http.MethodGet, "/api/v1/videos", nil)
	reqStar.Header.Set("Authorization", "Bearer kr_pat_star")
	wStar := httptest.NewRecorder()
	auth.Optional(func(w http.ResponseWriter, r *http.Request, p *access.Principal) {
		if p == nil || p.AuthMethod != access.AuthPAT || !auth.RequireScope(w, r, *p, "anything:write") {
			t.Fatalf("wildcard PAT failed: %+v", p)
		}
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wStar, reqStar)
	if wStar.Code != http.StatusOK {
		t.Fatalf("wildcard Optional = %d, want 200", wStar.Code)
	}

	// 2. CapabilityGuard allow & deny.
	wCapOK := httptest.NewRecorder()
	if !auth.RequireCapability(wCapOK, req, resolved, "comment") {
		t.Fatal("expected comment capability to pass")
	}
	wCapDeny := httptest.NewRecorder()
	if auth.RequireCapability(wCapDeny, req, resolved, "danmaku") {
		t.Fatal("expected danmaku capability to be denied")
	}
	if wCapDeny.Code != http.StatusForbidden || json.Unmarshal(wCapDeny.Body.Bytes(), &env) != nil || env.Error.Code != "auth.capability_restricted" {
		t.Fatalf("capability denial = %d %+v", wCapDeny.Code, env)
	}

	// 3. CaptchaGuard allow (not required), deny (missing/bad X-Captcha-Token), allow (valid header).
	wCapNotReq := httptest.NewRecorder()
	if !auth.RequireCaptcha(wCapNotReq, req, "browse", "192.0.2.1", resolved.AccountID) {
		t.Fatal("expected non-required captcha action to pass")
	}
	wCapMiss := httptest.NewRecorder()
	if auth.RequireCaptcha(wCapMiss, req, "comment", "192.0.2.1", resolved.AccountID) {
		t.Fatal("expected missing X-Captcha-Token to be rejected")
	}
	if wCapMiss.Code != http.StatusForbidden || json.Unmarshal(wCapMiss.Body.Bytes(), &env) != nil || env.Error.Code != "auth.captcha_required" {
		t.Fatalf("captcha denial = %d %+v", wCapMiss.Code, env)
	}
	reqWithCaptcha := httptest.NewRequest(http.MethodPost, "/api/v1/comments", nil)
	reqWithCaptcha.Header.Set("X-Captcha-Token", "valid-captcha")
	wCapPass := httptest.NewRecorder()
	if !auth.RequireCaptcha(wCapPass, reqWithCaptcha, "comment", "192.0.2.1", resolved.AccountID) {
		t.Fatal("expected valid X-Captcha-Token to pass")
	}

	// 4. LevelGuard allow & deny.
	wLvlOK := httptest.NewRecorder()
	if !auth.RequireLevel(wLvlOK, req, resolved, "comment.post") {
		t.Fatal("expected comment.post level check to pass")
	}
	wLvlDeny := httptest.NewRecorder()
	if auth.RequireLevel(wLvlDeny, req, resolved, "danmaku.advanced") {
		t.Fatal("expected danmaku.advanced level check to fail")
	}
	if wLvlDeny.Code != http.StatusForbidden || json.Unmarshal(wLvlDeny.Body.Bytes(), &env) != nil || env.Error.Code != "auth.level_insufficient" {
		t.Fatalf("level denial = %d %+v", wLvlDeny.Code, env)
	}
}

func TestGuardHonorsPlainHTTPCompatibilityCookiePolicy(t *testing.T) {
	resolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "plain-tok" {
			return access.Principal{AccountID: "acct-http", UID: 42, SessionID: "sess-http"}, true, nil
		}
		return access.Principal{}, false, nil
	})
	perms := access.PermissionCheck(func(context.Context, access.Principal, string) (bool, error) { return true, nil })

	// Default guard (zero-value CookiePolicy) rejects kanri_session_http.
	strictAuth := NewModernAuth(resolver, perms, nil, nil, nil)
	reqHTTP := httptest.NewRequest(http.MethodGet, "http://198.51.100.10:5174/api/v1/me", nil)
	reqHTTP.Header.Set("X-Forwarded-Proto", "http")
	reqHTTP.AddCookie(&http.Cookie{Name: cookie.InsecureSessionCookieName, Value: "plain-tok"})
	wStrict := httptest.NewRecorder()
	strictAuth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wStrict, reqHTTP)
	if wStrict.Code != http.StatusUnauthorized {
		t.Fatalf("strict guard must reject kanri_session_http, got %d", wStrict.Code)
	}

	// Compat guard accepts kanri_session_http on plain HTTP and rejects it on HTTPS.
	compatAuth := NewModernAuthWithOptions(Options{
		Resolver:  resolver,
		PermCheck: perms,
		Cookies:   cookie.WithSettings(cookie.Settings{AllowInsecureHTTP: true}, nil),
	})
	wOK := httptest.NewRecorder()
	compatAuth.RequireSession(func(w http.ResponseWriter, _ *http.Request, p access.Principal) {
		if p.AccountID != "acct-http" || p.AuthMethod != access.AuthCookie {
			t.Errorf("unexpected principal %+v", p)
		}
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wOK, reqHTTP)
	if wOK.Code != http.StatusOK {
		t.Fatalf("compat guard should accept kanri_session_http on plain HTTP, got %d", wOK.Code)
	}

	// RequireBearerOnly identifies plain-HTTP session cookie as auth.bearer_required.
	wBearer := httptest.NewRecorder()
	compatAuth.RequireBearerOnly("admin.test", func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wBearer, reqHTTP)
	var env transport.ErrorEnvelope
	if wBearer.Code != http.StatusUnauthorized || json.Unmarshal(wBearer.Body.Bytes(), &env) != nil || env.Error.Code != "auth.bearer_required" {
		t.Fatalf("expected auth.bearer_required for plain-HTTP session cookie, got %d %+v", wBearer.Code, env)
	}

	// HTTPS request carrying kanri_session_http must still be rejected with auth.unauthenticated.
	reqHTTPS := httptest.NewRequest(http.MethodGet, "https://console.example.test/api/v1/me", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	reqHTTPS.AddCookie(&http.Cookie{Name: cookie.InsecureSessionCookieName, Value: "plain-tok"})
	wHTTPS := httptest.NewRecorder()
	compatAuth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wHTTPS, reqHTTPS)
	if wHTTPS.Code != http.StatusUnauthorized {
		t.Fatalf("compat guard must reject kanri_session_http on HTTPS, got %d", wHTTPS.Code)
	}

	// Plain-HTTP request carrying BOTH a stale kanri_session cookie (e.g. shared across localhost ports/schemes)
	// and a fresh kanri_session_http cookie must prefer kanri_session_http rather than being shadowed.
	reqBoth := httptest.NewRequest(http.MethodGet, "http://localhost:5273/api/v1/me", nil)
	reqBoth.Header.Set("X-Forwarded-Proto", "http")
	reqBoth.AddCookie(&http.Cookie{Name: cookie.SessionCookieName, Value: "stale-expired-tok"})
	reqBoth.AddCookie(&http.Cookie{Name: cookie.InsecureSessionCookieName, Value: "plain-tok"})
	wBoth := httptest.NewRecorder()
	compatAuth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wBoth, reqBoth)
	if wBoth.Code != http.StatusOK {
		t.Fatalf("compat guard must prefer kanri_session_http over stale kanri_session on plain HTTP, got %d", wBoth.Code)
	}
}

func TestGuardRejectsSoftDeletedAccount(t *testing.T) {
	resolver := access.SessionResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "deleted-tok" {
			return access.Principal{
				AccountID:      "acct-deleted",
				UID:            99,
				SessionID:      "sess-del",
				LifecycleState: access.LifecycleSoftDeleted,
			}, true, nil
		}
		return access.Principal{}, false, nil
	})
	perms := access.PermissionCheck(func(context.Context, access.Principal, string) (bool, error) { return true, nil })
	auth := NewModernAuth(resolver, perms, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer deleted-tok")
	w := httptest.NewRecorder()
	auth.RequireSession(func(w http.ResponseWriter, _ *http.Request, _ access.Principal) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w, req)

	var env transport.ErrorEnvelope
	if w.Code != http.StatusForbidden || json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Error.Code != "auth.account_deleted" {
		t.Fatalf("soft deleted RequireSession = %d %+v, want 403 auth.account_deleted", w.Code, env)
	}

	// Optional treats soft-deleted principal as unauthenticated (nil).
	wOpt := httptest.NewRecorder()
	auth.Optional(func(w http.ResponseWriter, _ *http.Request, p *access.Principal) {
		if p != nil {
			t.Errorf("expected nil principal for soft_deleted in Optional, got %+v", p)
		}
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(wOpt, req)
	if wOpt.Code != http.StatusOK {
		t.Fatalf("Optional = %d, want 200", wOpt.Code)
	}
}
