package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
)

type stubBootstrapStatus struct {
	ok  bool
	err error
}

func (s stubBootstrapStatus) BootstrapStatus(context.Context) (bool, error) { return s.ok, s.err }

type stubOptionalGuard struct{ p *access.Principal }

func (g stubOptionalGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}

type stubMeProvider struct {
	val any
	err error
}

func (m stubMeProvider) BuildMePayload(context.Context, string) (any, error) { return m.val, m.err }

type stubPermsProvider struct {
	val any
	err error
}

func (p stubPermsProvider) BuildMyPermissions(context.Context, string) (any, error) {
	return p.val, p.err
}

func TestBootstrapFailSafeAndTransientErrors(t *testing.T) {
	coord := setupport.NewRunningCoordinator()

	// 1. Configured + nil BootstrapStatus fails safe to bootstrapped=true.
	hNil := New(Dependencies{
		Coordinator: coord,
		ConfigStore: &fakeInfraStore{},
		Responder:   fakeResponder{},
	})
	rec := httptest.NewRecorder()
	hNil.Bootstrap()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			Bootstrapped bool `json:"bootstrapped"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Data.Bootstrapped {
		t.Fatalf("expected bootstrapped=true when configured and BootstrapStatus is nil")
	}

	// 2. DB error in BootstrapStatus returns 503 instead of silently reporting bootstrapped=false.
	hBootErr := New(Dependencies{
		Coordinator:     coord,
		ConfigStore:     &fakeInfraStore{},
		Responder:       fakeResponder{},
		BootstrapStatus: stubBootstrapStatus{err: errors.New("db unavailable")},
	})
	rec = httptest.NewRecorder()
	hBootErr.Bootstrap()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on BootstrapStatus error, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Authenticated principal with transient ProfilesMe error returns 503 (never 200 with me=null).
	p := access.Principal{AccountID: "acc-1", UID: 1}
	hMeErr := New(Dependencies{
		Coordinator: coord,
		ConfigStore: &fakeInfraStore{},
		Responder:   fakeResponder{},
		Guard:       stubOptionalGuard{p: &p},
		ProfilesMe:  stubMeProvider{err: errors.New("db blip")},
		Permissions: stubPermsProvider{val: map[string]any{"permissions": []string{"*"}}},
	})
	rec = httptest.NewRecorder()
	hMeErr.Bootstrap()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on BuildMePayload error, got %d: %s", rec.Code, rec.Body.String())
	}
}
