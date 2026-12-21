package factorhttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

type scopedGuard struct{ p access.Principal }

func (g scopedGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}
func (g scopedGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, &g.p) }
}
func (g scopedGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}

type scopedResponder struct {
	status int
	code   string
}

func (r *scopedResponder) OK(http.ResponseWriter, *http.Request, any, ...*transport.Meta)      {}
func (r *scopedResponder) Created(http.ResponseWriter, *http.Request, any, ...*transport.Meta) {}
func (r *scopedResponder) NoContent(http.ResponseWriter, *http.Request)                        {}
func (r *scopedResponder) Decode(http.ResponseWriter, *http.Request, any) bool                 { return true }
func (r *scopedResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	r.status = spec.Status
	r.code = spec.Code
	w.WriteHeader(spec.Status)
}

func TestEnrollmentHandlerRejectsServiceAccountScopedTokens(t *testing.T) {
	resp := &scopedResponder{}
	called := false
	h := enrollmentHandler(scopedGuard{p: access.Principal{
		AccountID:  "sa:bot-1",
		AuthMethod: access.AuthServiceAccount,
	}}, resp, func(http.ResponseWriter, *http.Request, action.Input) {
		called = true
	})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/api/v1/me/2fa/totp", nil))
	if called {
		t.Fatal("expected scoped service account to be blocked from enrollment handler")
	}
	if resp.status != http.StatusForbidden || resp.code != "verification.interactive_required" {
		t.Fatalf("expected 403 verification.interactive_required, got %d %s", resp.status, resp.code)
	}
}
