package acceptance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/testdata/memds"
)

type muxRoutes struct{ mux *http.ServeMux }

func (m muxRoutes) AddRoute(r transport.Route) error {
	m.mux.Handle(r.Method+" "+r.Path, r.Handle)
	return nil
}

type jsonResponder struct{}

func (jsonResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": m})
}
func (jsonResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (jsonResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (jsonResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message, "details": spec.Details}})
}
func (jsonResponder) Decode(_ http.ResponseWriter, r *http.Request, dst any) bool {
	return json.NewDecoder(r.Body).Decode(dst) == nil
}

type sessionGuard struct {
	validToken string
	principal  access.Principal
}

func (g sessionGuard) auth(w http.ResponseWriter, r *http.Request, next func(http.ResponseWriter, *http.Request, access.Principal)) {
	c, err := r.Cookie("kanri_session")
	if err != nil || c.Value != g.validToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	next(w, r, g.principal)
}
func (g sessionGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { g.auth(w, r, next) }
}
func (g sessionGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { g.auth(w, r, next) }
}
func (g sessionGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { g.auth(w, r, next) }
}

type testIssuer struct {
	mu       sync.Mutex
	created  int64
	restored int
}

func (i *testIssuer) LockIssuer(_ context.Context, _ int64, _ string) (string, int64, func() error, error) {
	i.mu.Lock()
	created := i.created
	i.mu.Unlock()
	return "0194a1b2-0000-7000-8000-000000000009", created, func() error {
		i.mu.Lock()
		i.restored++
		i.mu.Unlock()
		return nil
	}, nil
}

func TestInvitationHTTPDatastore(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("inv")
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	// Test split-store mode explicitly (invitations store != accounts store)
	router := &memds.Router{
		Default: memds.NewStore("accounts"),
		ByOwner: map[string]*memds.Store{store.OwnerID: st},
	}
	issuer := &testIssuer{created: time.Now().UnixMilli()}
	repo, err := invitations.BindRepository(invitations.RepositoryInputs{Router: router, Issuer: issuer})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	const rawToken = "inv-test-session-token"
	if err := invitations.BindSources(invitations.HTTPInputs{
		Routes:     muxRoutes{mux: mux},
		Repository: repo,
		Decisions:  sessionGuard{validToken: rawToken, principal: access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000009", UID: 9}},
		Responder:  jsonResponder{},
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	send := func(method, path string) (*http.Response, []byte) {
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "kanri_session", Value: rawToken})
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var raw json.RawMessage
		_ = json.NewDecoder(res.Body).Decode(&raw)
		return res, raw
	}

	res, body := send(http.MethodPost, "/api/v1/me/invitations")
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("new account cooldown expected 429, got %d body=%s", res.StatusCode, body)
	}

	issuer.mu.Lock()
	issuer.created = time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	issuer.mu.Unlock()

	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Go(func() {
			r, _ := send(http.MethodPost, "/api/v1/me/invitations")
			codes <- r.StatusCode
		})
	}
	wg.Wait()
	close(codes)
	created, throttled := 0, 0
	for code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
			throttled++
		default:
			t.Fatalf("unexpected concurrent status %d", code)
		}
	}
	if created != 1 || throttled != 1 {
		t.Fatalf("expected 1 created and 1 throttled, got %d / %d", created, throttled)
	}

	listRes, listBody := send(http.MethodGet, "/api/v1/me/invitations")
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if listRes.StatusCode != http.StatusOK || json.Unmarshal(listBody, &envelope) != nil || len(envelope.Data) != 1 {
		t.Fatalf("unexpected list response: %d %s", listRes.StatusCode, listBody)
	}
}

type originPolicy struct{ allowed string }

func (p originPolicy) AllowOrigin(ctx context.Context, _ admission.Class) bool {
	origin, _ := ctx.Value(originCtxKey{}).(string)
	return origin == p.allowed
}
func (originPolicy) Begin(context.Context, admission.Class, admission.Subject) (func(), bool) {
	return func() {}, true
}

type originCtxKey struct{}
