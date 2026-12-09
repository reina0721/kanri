package factorhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error {
	f[r.Method+" "+r.Path] = r.Handle
	return nil
}

type fakeGuard struct{ principal *access.Principal }

func (g fakeGuard) RequireBearerOnly(_ string, n func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(n)
}
func (g *fakeServices) ResetEmployee(context.Context, access.Principal, int64, string) error {
	return nil
}
func (g fakeGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.principal == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *g.principal)
	}
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeServices struct {
	state       api.FactorState
	factor      action.Factor
	delivery    action.Delivery
	lastLocales []string
}

func (f *fakeServices) StateByEmail(context.Context, string) api.FactorState { return f.state }
func (f *fakeServices) StateBySession(context.Context, string, string) api.FactorState {
	return f.state
}
func (f *fakeServices) ConfirmEmail(context.Context, action.Input) action.Factor { return f.factor }
func (f *fakeServices) PrepareTOTP(context.Context, action.Input) action.Factor {
	return f.factor
}
func (f *fakeServices) ConfirmTOTP(context.Context, action.Input) action.Factor { return f.factor }
func (f *fakeServices) DeleteFactor(context.Context, action.Input, bool) action.Factor {
	return f.factor
}
func (f *fakeServices) PrepareEnrollment(context.Context, action.Input) action.Delivery {
	return f.delivery
}
func (f *fakeServices) SendCode(_ context.Context, in action.Input, _ bool) action.Delivery {
	f.lastLocales = in.Locales
	return f.delivery
}

func TestVerificationModernRoutesI18nAndCooldown(t *testing.T) {
	svc := &fakeServices{
		state: api.FactorState{Condition: api.FactorEmailEnabled},
		factor: action.Factor{
			Code: action.Created,
			Data: &action.MethodData{OTPAuth: "otpauth://totp/Kanri:a@example.test?secret=ABC"},
		},
		delivery: action.Delivery{Code: action.Cooldown, CooldownSeconds: 60},
	}
	routes := fakeRoutes{}
	p := access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000020", UID: 5}
	if err := Add(routes, fakeGuard{principal: &p}, stubResponder{}, svc, svc, svc); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 12 {
		t.Fatalf("expected 12 verification routes, got %d", len(routes))
	}

	// 1. GET /api/v1/me/2fa -> 200 OK
	rec := httptest.NewRecorder()
	routes["GET /api/v1/me/2fa"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/2fa", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"method":"email"`) {
		t.Fatalf("unexpected 2fa status: %d %s", rec.Code, rec.Body.String())
	}

	// 2. POST /api/v1/me/2fa/totp -> 201 Created
	rec = httptest.NewRecorder()
	routes["POST /api/v1/me/2fa/totp"].ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/me/2fa/totp", nil))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"otpAuth"`) {
		t.Fatalf("unexpected totp provision: %d %s", rec.Code, rec.Body.String())
	}

	// 3. POST /api/v1/verification/email-codes cooldown -> 429 + Retry-After + zh-Hans + forwards negotiated locales
	req := httptest.NewRequest(http.MethodPost, "/api/v1/verification/email-codes", strings.NewReader(`{"email":"u@example.test","purpose":"registration"}`))
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans", "en"}))
	rec = httptest.NewRecorder()
	routes["POST /api/v1/verification/email-codes"].ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" || rec.Header().Get("Content-Language") != "zh-Hans" {
		t.Fatalf("unexpected cooldown: code=%d retry=%q lang=%q body=%s", rec.Code, rec.Header().Get("Retry-After"), rec.Header().Get("Content-Language"), rec.Body.String())
	}
	if len(svc.lastLocales) != 2 || svc.lastLocales[0] != "zh-Hans" {
		t.Fatalf("negotiated locales not passed to mail sender: %v", svc.lastLocales)
	}
}
