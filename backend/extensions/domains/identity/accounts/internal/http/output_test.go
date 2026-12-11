package http

import (
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

type fakeRoutes map[string]stdhttp.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error {
	f[r.Method+" "+r.Path] = r.Handle
	return nil
}

type fakeGuard struct {
	principal *access.Principal
}

func (g fakeGuard) Optional(next func(stdhttp.ResponseWriter, *stdhttp.Request, *access.Principal)) stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		next(w, r, g.principal)
	}
}

func (g fakeGuard) RequireSession(next func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if g.principal == nil {
			w.WriteHeader(stdhttp.StatusUnauthorized)
			return
		}
		next(w, r, *g.principal)
	}
}

func (g fakeGuard) RequirePermission(_ string, next func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc {
	return g.RequireSession(next)
}

type fakeCookies struct {
	setToken string
	cleared  bool
}

func (c *fakeCookies) SetSessionForRequest(_ stdhttp.ResponseWriter, _ *stdhttp.Request, rawToken string, _ time.Duration) {
	c.setToken = rawToken
}
func (c *fakeCookies) ClearSessionForRequest(_ stdhttp.ResponseWriter, _ *stdhttp.Request) {
	c.cleared = true
}

type stubResponder struct{}

func (stubResponder) OK(w stdhttp.ResponseWriter, _ *stdhttp.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(stdhttp.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) Created(w stdhttp.ResponseWriter, _ *stdhttp.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(stdhttp.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) NoContent(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	w.WriteHeader(stdhttp.StatusNoContent)
}
func (stubResponder) Error(w stdhttp.ResponseWriter, _ *stdhttp.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message, Params: spec.Params}})
}
func (stubResponder) Decode(w stdhttp.ResponseWriter, r *stdhttp.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(stdhttp.StatusBadRequest)
		return false
	}
	return true
}

type fakeActions struct {
	regResult    api.RegistrationResult
	loginResult  signin.Result
	existsResult security.SessionResult
	logoutResult security.SessionResult
	changeResult security.Change
}

func (f fakeActions) Register(context.Context, api.RegistrationInput) api.RegistrationResult {
	return f.regResult
}
func (f fakeActions) Login(context.Context, signin.Input) signin.Result { return f.loginResult }
func (f fakeActions) IssueElevatedBearer(_ context.Context, _ access.Principal, pw string, _ api.SessionMeta) session.ElevatedBearerOutcome {
	if pw != "correct-pw" {
		return session.ElevatedBearerOutcome{Status: session.ElevatedBearerPasswordInvalid}
	}
	return session.ElevatedBearerOutcome{
		Status:    session.ElevatedBearerIssued,
		SessionID: "elev-sess-1",
		Token:     "elev-raw-token",
		ExpiresAt: time.Date(2026, 12, 31, 0, 15, 0, 0, time.UTC).UnixMilli(),
	}
}
func (f fakeActions) EmailExists(context.Context, string) security.SessionResult {
	return f.existsResult
}
func (f fakeActions) Logout(context.Context, access.Principal) security.SessionResult {
	return f.logoutResult
}
func (f fakeActions) ChangeEmail(context.Context, string, security.EmailChange) security.Change {
	return f.changeResult
}
func (f fakeActions) ChangePassword(context.Context, string, string, security.PasswordChange) security.Change {
	return f.changeResult
}
func (f fakeActions) RecoverPassword(context.Context, security.PasswordRecovery) security.Change {
	return f.changeResult
}
func (f fakeActions) ListSessions(context.Context, string) ([]api.SessionInfo, error) {
	return []api.SessionInfo{{SessionID: "sess-1", UserAgent: "test", CreatedAt: 1000, LastSeenAt: 2000, ExpiresAt: 999999}}, nil
}
func (f fakeActions) RevokeOwnedSession(context.Context, access.Principal, string) (bool, error) {
	return true, nil
}
func (f fakeActions) LogoutAll(context.Context, access.Principal, bool) error { return nil }
func (f fakeActions) SetRestriction(_ context.Context, _ access.Principal, uid int64, state string, until *int64, reason string) (api.RestrictedAccount, error) {
	return api.RestrictedAccount{AccountID: "acct-1", UID: uid, RestrictionState: state, MutedUntil: until, RestrictionReason: reason}, nil
}
func (f fakeActions) ClearRestriction(_ context.Context, _ access.Principal, uid int64) (api.RestrictedAccount, error) {
	return api.RestrictedAccount{AccountID: "acct-1", UID: uid, RestrictionState: "active"}, nil
}

func TestAccountsModernHTTPEnvelopesAndI18n(t *testing.T) {
	uid := int64(42)
	cookies := &fakeCookies{}
	acts := fakeActions{
		regResult: api.RegistrationResult{
			State:     api.AccountRegistered,
			AccountID: "0194a1b2-0000-7000-8000-000000000010",
			UID:       &uid,
			SessionID: "0194a1b2-0000-7000-8000-000000000011",
			Token:     "raw-reg-token",
			ExpiresAt: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC).UnixMilli(),
		},
		loginResult: signin.Result{
			Decision: signin.PasswordTooLong,
		},
		existsResult: security.SessionResult{State: security.EmailAbsent},
		logoutResult: security.SessionResult{State: security.LoggedOut},
		changeResult: security.Change{Code: security.EmailChanged},
	}
	routes := fakeRoutes{}
	p := access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000010", UID: 42, SessionID: "sess-1", AuthMethod: access.AuthCookie}
	if err := Register(routes, Actions{RegistrationAction: acts, Sessions: acts, Changes: acts}, fakeGuard{principal: &p}, cookies, stubResponder{}); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 24 {
		t.Fatalf("expected 24 modern accounts routes, got %d", len(routes))
	}

	// 1. Register -> 201 Created, single cookie set, minimal data envelope (no raw token leak)
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"a@example.test","password":"secret","username":"alice","verificationCode":"123456","invitationCode":"INV-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	routes["POST /api/v1/auth/register"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated || cookies.setToken != "raw-reg-token" || strings.Contains(rec.Body.String(), "raw-reg-token") {
		t.Fatalf("unexpected register response: status=%d cookie=%q body=%s", rec.Code, cookies.setToken, rec.Body.String())
	}

	// 2. Login password too long in zh-Hans -> 422 localized dual-track error
	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@example.test","password":"secret"}`))
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans"}))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	routes["POST /api/v1/auth/login"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnprocessableEntity || rec.Header().Get("Content-Language") != "zh-Hans" {
		t.Fatalf("unexpected login error: status=%d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}
	var errEnv transport.ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &errEnv); err != nil || errEnv.Error.Code != "accounts.password_too_long" || !strings.Contains(errEnv.Error.Message, "1024") {
		t.Fatalf("unexpected error envelope: %+v err=%v", errEnv, err)
	}

	// 3. Logout -> 204 No Content & clears session cookie
	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/logout", nil)
	rec = httptest.NewRecorder()
	routes["POST /api/v1/auth/logout"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNoContent || !cookies.cleared {
		t.Fatalf("unexpected logout: status=%d cleared=%v", rec.Code, cookies.cleared)
	}

	// 4. Session status -> 200 OK
	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/auth/session", nil)
	rec = httptest.NewRecorder()
	routes["GET /api/v1/auth/session"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK || !strings.Contains(rec.Body.String(), `"authenticated":true`) {
		t.Fatalf("unexpected session status: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Availability -> 200 OK
	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/accounts/availability?email=a@example.test", nil)
	rec = httptest.NewRecorder()
	routes["GET /api/v1/accounts/availability"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK || !strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("unexpected availability: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 6. Elevated Bearer with wrong password -> 401 accounts.old_password_invalid
	cookies.setToken = ""
	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/elevated-bearer", strings.NewReader(`{"password":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	routes["POST /api/v1/auth/elevated-bearer"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"accounts.old_password_invalid"`) {
		t.Fatalf("expected 401 old_password_invalid, got status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 7. Elevated Bearer with valid password -> 201 Created, Cache-Control: no-store, returns raw token, does not mutate cookie
	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/elevated-bearer", strings.NewReader(`{"password":"correct-pw"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	routes["POST /api/v1/auth/elevated-bearer"].ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated || cookies.setToken != "" || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"elev-raw-token"`) {
		t.Fatalf("unexpected elevated-bearer response: status=%d cookie=%q cc=%q body=%s", rec.Code, cookies.setToken, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
}
