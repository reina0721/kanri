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
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

type stubCookieRecorder struct {
	lastTTL time.Duration
}

func (c *stubCookieRecorder) SetSessionForRequest(_ stdhttp.ResponseWriter, _ *stdhttp.Request, _ string, ttl time.Duration) {
	c.lastTTL = ttl
}
func (c *stubCookieRecorder) ClearSessionForRequest(_ stdhttp.ResponseWriter, _ *stdhttp.Request) {}

type stubChanges struct {
	res security.Change
}

func (s stubChanges) ChangeEmail(context.Context, string, security.EmailChange) security.Change {
	return s.res
}
func (s stubChanges) ChangePassword(context.Context, string, string, security.PasswordChange) security.Change {
	return s.res
}
func (s stubChanges) RecoverPassword(context.Context, security.PasswordRecovery) security.Change {
	return s.res
}

type fb0002Responder struct {
	lastStatus int
	lastCode   string
}

func (r *fb0002Responder) OK(w stdhttp.ResponseWriter, _ *stdhttp.Request, data any, _ ...*transport.Meta) {
	r.lastStatus = stdhttp.StatusOK
	w.WriteHeader(stdhttp.StatusOK)
	_ = json.NewEncoder(w).Encode(data)
}
func (r *fb0002Responder) Created(w stdhttp.ResponseWriter, _ *stdhttp.Request, data any, _ ...*transport.Meta) {
	r.lastStatus = stdhttp.StatusCreated
	w.WriteHeader(stdhttp.StatusCreated)
	_ = json.NewEncoder(w).Encode(data)
}
func (r *fb0002Responder) NoContent(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	r.lastStatus = stdhttp.StatusNoContent
	w.WriteHeader(stdhttp.StatusNoContent)
}
func (r *fb0002Responder) Error(w stdhttp.ResponseWriter, _ *stdhttp.Request, spec transport.ErrorSpec) {
	r.lastStatus = spec.Status
	r.lastCode = spec.Code
	w.WriteHeader(spec.Status)
}
func (r *fb0002Responder) Decode(_ stdhttp.ResponseWriter, req *stdhttp.Request, dst any) bool {
	return json.NewDecoder(req.Body).Decode(dst) == nil
}

func TestFB0002ChangePasswordErrorMappingAndCookieTTL(t *testing.T) {
	for _, tc := range []struct {
		code     security.ChangeCode
		wantCode string
	}{
		{security.PasswordTotpCodeRequired, "accounts.totp_code_required"},
		{security.PasswordVerificationCodeRequired, "accounts.verification_code_required"},
	} {
		resp := &fb0002Responder{}
		e := endpoints{actions: Actions{Changes: stubChanges{res: security.Change{Code: tc.code}}}, responder: resp}
		req := httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/me/password", strings.NewReader(`{"oldPassword":"OldPassword1!","newPassword":"NewPassword2!"}`))
		e.changePassword(httptest.NewRecorder(), req, access.Principal{AccountID: "u1", SessionID: "s1"})
		if resp.lastStatus != stdhttp.StatusUnprocessableEntity || resp.lastCode != tc.wantCode {
			t.Fatalf("code=%v: expected 422 %s, got %d %s", tc.code, tc.wantCode, resp.lastStatus, resp.lastCode)
		}
	}

	cookies := &stubCookieRecorder{}
	resp := &fb0002Responder{}
	e := endpoints{cookies: cookies, responder: resp}
	uid := int64(1)
	expires := time.Now().Add(2 * time.Hour).UnixMilli()
	e.writeSignInResult(httptest.NewRecorder(), httptest.NewRequest(stdhttp.MethodPost, "/api/v1/auth/login", nil), signin.Result{
		Decision:  signin.Authenticated,
		AccountID: "u1",
		UID:       &uid,
		SessionID: "s1",
		Token:     "tok",
		ExpiresAt: expires,
	})
	if cookies.lastTTL < 110*time.Minute || cookies.lastTTL > 130*time.Minute {
		t.Fatalf("expected cookie TTL derived from ExpiresAt (~2h), got %v", cookies.lastTTL)
	}
	_ = api.AccountRegistered
}
