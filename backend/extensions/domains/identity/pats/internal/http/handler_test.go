package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/contributions"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/resolver"
)

type testClock struct {
	mu  sync.RWMutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.now
}

type testGuard struct {
	mu sync.RWMutex
	p  access.Principal
}

func (g *testGuard) Set(p access.Principal) {
	g.mu.Lock()
	g.p = p
	g.mu.Unlock()
}

func (g *testGuard) current() access.Principal {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.p
}

func (g *testGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := g.current()
		if p.AccountID == "" {
			next(w, r, nil)
			return
		}
		next(w, r, &p)
	}
}

func (g *testGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := g.current()
		if p.AccountID == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, p)
	}
}

func (g *testGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.current())
	}
}

func (g *testGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.current())
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}

func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}

func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type testAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *testAudit) Record(_ context.Context, ev audit.Event) error {
	a.mu.Lock()
	a.events = append(a.events, ev)
	a.mu.Unlock()
	return nil
}

type testInvalidator struct {
	mu     sync.Mutex
	hashes []string
}

func (i *testInvalidator) InvalidateHash(h string) {
	i.mu.Lock()
	i.hashes = append(i.hashes, h)
	i.mu.Unlock()
}

func (i *testInvalidator) Purge() {}

type memPATStore struct {
	mu      sync.Mutex
	seq     int
	records map[string]api.TokenRecord
}

func newMemPATStore() *memPATStore {
	return &memPATStore{records: make(map[string]api.TokenRecord)}
}

func (s *memPATStore) CreateToken(_ context.Context, in api.CreateTokenInput) (api.TokenRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := 0
	for _, r := range s.records {
		if r.AccountID == in.AccountID && r.RevokedAt == nil && r.ExpiresAt > in.Now {
			active++
		}
	}
	if in.MaxActive > 0 && active >= in.MaxActive {
		return api.TokenRecord{}, api.ErrLimitReached
	}
	s.seq++
	id := fmt.Sprintf("pat-%d", s.seq)
	rec := api.TokenRecord{
		TokenID:     id,
		AccountID:   in.AccountID,
		UID:         in.UID,
		Name:        in.Name,
		TokenPrefix: in.TokenPrefix,
		TokenHash:   in.TokenHash,
		Scopes:      slices.Clone(in.Scopes),
		ExpiresAt:   in.ExpiresAt,
		CreatedAt:   in.Now,
	}
	s.records[id] = rec
	return rec, nil
}

func (s *memPATStore) ListByAccount(_ context.Context, accountID string) ([]api.TokenRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []api.TokenRecord
	for _, r := range s.records {
		if r.AccountID == accountID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *memPATStore) FindByHash(_ context.Context, tokenHash string) (api.TokenRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		if r.TokenHash == tokenHash {
			return r, true, nil
		}
	}
	return api.TokenRecord{}, false, nil
}

func (s *memPATStore) RevokeToken(_ context.Context, accountID, tokenID string, now int64) (api.TokenRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[tokenID]
	if !ok || rec.AccountID != accountID {
		return api.TokenRecord{}, api.ErrNotFound
	}
	rec.RevokedAt = &now
	s.records[tokenID] = rec
	return rec, nil
}

func (s *memPATStore) BatchUpdateLastUsed(_ context.Context, _ map[string]int64) error { return nil }

func (s *memPATStore) ExportAccountData(ctx context.Context, accountID string) ([]api.TokenRecord, error) {
	return s.ListByAccount(ctx, accountID)
}

func (s *memPATStore) CleanupAccountData(_ context.Context, accountID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var hashes []string
	for id, r := range s.records {
		if r.AccountID == accountID {
			hashes = append(hashes, r.TokenHash)
			delete(s.records, id)
		}
	}
	return hashes, nil
}

type routeMux struct{ mux *http.ServeMux }

func (m routeMux) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestScopeDescriptionsFollowNegotiatedLanguage(t *testing.T) {
	mux := http.NewServeMux()
	h := Handlers{Guard: &testGuard{}, Responder: testResponder{}}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}
	for locale, want := range map[string]string{
		"en":      "Read your profile and account metadata.",
		"zh-Hans": "读取您的个人资料与账号基础信息。",
		"zh-Hant": "讀取您的個人資料與帳號基本資訊。",
		"ja":      "プロフィールおよびアカウント基本情報を読み取ります。",
		"ko":      "프로필 및 계정 기본 정보를 조회합니다.",
	} {
		t.Run(locale, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/pats/scopes", nil)
			req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{locale}))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			var response transport.Envelope[scopeListResponse]
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d response=%s err=%v", w.Code, w.Body, err)
			}
			for _, item := range response.Data.Scopes {
				if item.Scope == "profile:read" {
					if item.Description != want {
						t.Errorf("description=%q, want %q", item.Description, want)
					}
					return
				}
			}
			t.Fatal("profile:read missing")
		})
	}
}

func TestPATLifecycleHandlersExportAndCleanup(t *testing.T) {
	baseTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	clk := &testClock{now: baseTime}
	st := newMemPATStore()
	inv := &testInvalidator{}
	aud := &testAudit{}
	guard := &testGuard{}
	guard.Set(access.Principal{AccountID: "acct-1", UID: 1001, AuthMethod: access.AuthCookie, SessionID: "sess-1"})

	mux := http.NewServeMux()
	h := Handlers{
		Store:       st,
		Invalidator: inv,
		Guard:       guard,
		Responder:   testResponder{},
		Audit:       aud,
		Clock:       clk,
	}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 1. List scopes
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/pats/scopes", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "spaces:read") {
		t.Fatalf("GET /api/v1/pats/scopes: status=%d body=%s", w.Code, w.Body.String())
	}

	// 2. Reject invalid scope
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/me/tokens", bytes.NewBufferString(`{"name":"bad","scopes":["admin:god"]}`)))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "pats.invalid_scope") {
		t.Fatalf("expected invalid_scope 422, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. Reject expiry exceeding maxExpiryDays (365)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/me/tokens", bytes.NewBufferString(`{"name":"too-long","scopes":["spaces:read"],"expiresInDays":999}`)))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "pats.invalid_expiry") {
		t.Fatalf("expected invalid_expiry 422, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 4. Create valid PAT -> returns plaintext token ONCE
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/me/tokens", bytes.NewBufferString(`{"name":"Desktop Sync","scopes":["spaces:read","sync:pull","sync:push"],"expiresInDays":30}`)))
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/me/tokens: status=%d body=%s", w.Code, w.Body.String())
	}
	var createEnv struct {
		Data createTokenResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createEnv); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	rawToken := createEnv.Data.Token
	tokenID := createEnv.Data.TokenItem.ID
	if !strings.HasPrefix(rawToken, api.TokenPrefix) || tokenID == "" {
		t.Fatalf("unexpected create response: %+v", createEnv.Data)
	}
	expectedHash := resolver.HashToken(rawToken)

	// 5. List PATs -> NEVER returns plaintext token or hash
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/me/tokens", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/me/tokens: status=%d body=%s", w.Code, w.Body.String())
	}
	listBody := w.Body.String()
	if strings.Contains(listBody, rawToken) || strings.Contains(listBody, expectedHash) {
		t.Fatalf("list leaked secret or hash: %s", listBody)
	}
	if !strings.Contains(listBody, createEnv.Data.TokenItem.TokenPrefix) {
		t.Fatalf("list missing tokenPrefix: %s", listBody)
	}

	// 6. Export MUST NOT contain hash or raw token
	expSrc := contributions.NewExportSource(st)
	exported, err := expSrc.Export(t.Context(), "acct-1")
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if strings.Contains(string(exported), rawToken) || strings.Contains(string(exported), expectedHash) {
		t.Fatalf("export leaked secret or hash: %s", string(exported))
	}

	// 7. Reject creating another PAT using AuthPAT
	guard.Set(access.Principal{AccountID: "acct-1", UID: 1001, AuthMethod: access.AuthPAT, TokenID: tokenID, ScopeList: "spaces:read"})
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/me/tokens", bytes.NewBufferString(`{"name":"nested","scopes":["spaces:read"]}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "pats.pat_cannot_create_pat") {
		t.Fatalf("expected pat_cannot_create_pat 403, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 8. Revoke PAT via cookie session -> 204 + invalidates hash + audit event
	guard.Set(access.Principal{AccountID: "acct-1", UID: 1001, AuthMethod: access.AuthCookie, SessionID: "sess-1"})
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/me/tokens/"+tokenID, nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/me/tokens/%s: status=%d body=%s", tokenID, w.Code, w.Body.String())
	}
	if !slices.Contains(inv.hashes, expectedHash) {
		t.Fatalf("expected cache invalidation for hash %s, got %v", expectedHash, inv.hashes)
	}
	if len(aud.events) != 2 {
		t.Fatalf("expected 2 audit events (create+revoke), got %d", len(aud.events))
	}

	// 9. Account cleanup deletes tokens and invalidates hashes
	cleanup := contributions.NewCleanupHook(st, inv)
	if err := cleanup.AnonymizeAccount(t.Context(), "acct-1"); err != nil {
		t.Fatalf("AnonymizeAccount: %v", err)
	}
	remaining, _ := st.ListByAccount(t.Context(), "acct-1")
	if len(remaining) != 0 {
		t.Fatalf("expected 0 remaining tokens after cleanup, got %d", len(remaining))
	}
}
