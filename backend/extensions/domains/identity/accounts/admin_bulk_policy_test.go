package accounts_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"go.yaml.in/yaml/v3"
)

type staticClock struct{ now time.Time }

func (c staticClock) Now() time.Time { return c.now }

type testRuntimeCfg struct {
	mu     sync.RWMutex
	values map[string][]byte
}

func (c *testRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	raw, ok := c.values[ns]
	return raw, 1, ok, nil
}

type bearerCheckingGuard struct {
	principal  *access.Principal
	bearerOnly bool
}

func (g *bearerCheckingGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g *bearerCheckingGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.principal == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *g.principal)
	}
}
func (g *bearerCheckingGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(next)
}
func (g *bearerCheckingGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.principal == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if g.bearerOnly && g.principal.AuthMethod != access.AuthBearer {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, *g.principal)
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}
func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message, Params: spec.Params, Details: spec.Details},
	})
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

type noopCookies struct{}

func (noopCookies) SetSessionForRequest(http.ResponseWriter, *http.Request, string, time.Duration) {}
func (noopCookies) ClearSessionForRequest(http.ResponseWriter, *http.Request)                      {}

type okProofs struct{}

func (okProofs) VerifyEmail(context.Context, string, string, string) error             { return nil }
func (okProofs) VerifyAccount(context.Context, string, string, string, string) error   { return nil }
func (okProofs) VerifyLoginTOTP(context.Context, string, string, string) error         { return nil }

type okInvites struct{}

func (okInvites) Available(context.Context, string) (bool, error)               { return true, nil }
func (okInvites) Claim(context.Context, string, int64, string, int64) (bool, error) { return true, nil }

type okProfiles struct{}

func (okProfiles) NormalizeUsername(s string) string { return strings.TrimSpace(s) }
func (okProfiles) Seed(context.Context, string, int64, string, *string, int64) error { return nil }

type stubProfileCards struct {
	cards map[string]session.ProfileCard
}

func (s stubProfileCards) BatchByAccountIDs(_ context.Context, ids []string) (map[string]session.ProfileCard, error) {
	out := make(map[string]session.ProfileCard, len(ids))
	for _, id := range ids {
		if c, ok := s.cards[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

type captureComplianceSink struct {
	items []compliance.SectionContributor
}

func (s *captureComplianceSink) AddSectionContributor(c compliance.SectionContributor) error {
	s.items = append(s.items, c)
	return nil
}

type captureSchemaSink struct {
	specs []runtimecfg.SchemaSpec
}

func (s *captureSchemaSink) AddSchema(spec runtimecfg.SchemaSpec) error {
	s.specs = append(s.specs, spec)
	return nil
}

type routeMap struct {
	mux *http.ServeMux
	ids map[string]bool
}

func (r *routeMap) AddRoute(rt transport.Route) error {
	if r.ids == nil {
		r.ids = map[string]bool{}
	}
	r.ids[rt.ID] = true
	r.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestAccountsClosedModeBulkOpsExportAndCompliance(t *testing.T) {
	// 1. Validate 5-locale catalog alignment.
	if _, err := locales.Catalog().Validate(); err != nil {
		t.Fatalf("accounts locales invalid: %v", err)
	}

	// 2. Verify security.login schema includes allowSelfPasswordReset and adminBatchOpMaxUsers.
	schemaSink := &captureSchemaSink{}
	if err := accounts.RegisterSchema(accounts.SchemaInputs{Schemas: schemaSink}); err != nil {
		t.Fatalf("RegisterSchema: %v", err)
	}
	if len(schemaSink.specs) != 1 || schemaSink.specs[0].Namespace != "security.login" {
		t.Fatalf("unexpected schema specs: %+v", schemaSink.specs)
	}
	var hasSelfReset, hasBatchMax bool
	for _, f := range schemaSink.specs[0].Fields {
		switch f.Key {
		case "allowSelfPasswordReset":
			hasSelfReset = f.Type == runtimecfg.TypeBool && f.Default == true
		case "adminBatchOpMaxUsers":
			hasBatchMax = f.Type == runtimecfg.TypeInt && f.Default == 100 && f.Min != nil && *f.Min == 1 && f.Max != nil && *f.Max == 500
		}
	}
	if !hasSelfReset || !hasBatchMax {
		t.Fatalf("missing expected security.login fields: allowSelfPasswordReset=%v adminBatchOpMaxUsers=%v", hasSelfReset, hasBatchMax)
	}

	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	clk := staticClock{now: now}
	ds := memstore.New("accounts-test")
	router := memstore.NewRouter(ds, nil)
	storeOut, err := accounts.BindStore(accounts.StoreInputs{Router: router, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	pw, err := accounts.BindPasswords(accounts.PasswordInputs{
		Settings: accounts.PasswordSettings{MemoryKiB: 8192, Time: 1, Threads: 1, MaxInFlight: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	rtCfg := &testRuntimeCfg{
		values: map[string][]byte{
			"security.login": []byte(`{"allowSelfPasswordReset":false,"adminBatchOpMaxUsers":2}`),
		},
	}
	aud := &captureAudit{}
	regOut, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials: storeOut.Credentials,
		Router:      router,
		Proofs:      okProofs{},
		Invitations: okInvites{},
		Profiles:    okProfiles{},
		Audit:       aud,
		Passwords:   pw,
		Clock:       clk,
		RuntimeCfg:  rtCfg,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Seed accounts:
	// - UID 1 (super_admin, caller)
	// - UID 2 (super_admin, protected peer)
	// - UID 3 (regular user, TOTP MFA enabled, locked)
	// - UID 4 (regular user, active)
	createdAt := now.Add(-24 * time.Hour).UnixMilli()
	lockedUntil := now.Add(30 * time.Minute).UnixMilli()
	seedAcct := func(id string, uid int64, email string, roles []string, factor string, locked *int64) {
		t.Helper()
		u := uid
		if err := storeOut.Credentials.InsertAccount(t.Context(), api.Credentials{
			UUID:             id,
			UID:              &u,
			Email:            email,
			EmailLower:       strings.ToLower(email),
			Password:         "hashed",
			Token:            "tok-" + id,
			Roles:            roles,
			Factor:           factor,
			Created:          createdAt,
			Edited:           createdAt,
			PasswordUpdated:  createdAt,
			FailedLoginCount: 10,
			LockedUntil:      locked,
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedAcct("acc-1", 1, "caller@example.test", []string{"super_admin", "user"}, "totp", nil)
	seedAcct("acc-2", 2, "boss@example.test", []string{"super_admin", "user"}, "none", nil)
	seedAcct("acc-3", 3, "alice@example.test", []string{"user"}, "totp", &lockedUntil)
	seedAcct("acc-4", 4, "bob@example.test", []string{"user"}, "none", nil)

	// Create an active session for acc-4 so lastLoginAt and activeSessionsCount are non-zero.
	if _, err := storeOut.Credentials.CreateSession(t.Context(), "acc-4", 4, "raw-session-token-4", "KanriTest/1.0", now.Add(-1*time.Hour).UnixMilli(), now.Add(24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}

	cards := stubProfileCards{
		cards: map[string]session.ProfileCard{
			"acc-1": {AccountID: "acc-1", UID: 1, Username: "caller"},
			"acc-2": {AccountID: "acc-2", UID: 2, Username: "boss"},
			"acc-3": {AccountID: "acc-3", UID: 3, Username: "alice"},
			"acc-4": {AccountID: "acc-4", UID: 4, Username: "bob_dev"},
		},
	}

	guard := &bearerCheckingGuard{
		principal:  &access.Principal{AccountID: "acc-1", UID: 1, AuthMethod: access.AuthCookie},
		bearerOnly: true,
	}
	routes := &routeMap{mux: http.NewServeMux()}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:       routes,
		Registration: regOut.Registration,
		Credentials:  storeOut.Credentials,
		Proofs:       okProofs{},
		Guard:        guard,
		Cookies:      noopCookies{},
		Responder:    testResponder{},
		Audit:        aud,
		Passwords:    pw,
		Clock:        clk,
		ProfileCards: cards,
		RuntimeCfg:   rtCfg,
	}); err != nil {
		t.Fatal(err)
	}
	compSink := &captureComplianceSink{}
	if err := accounts.BindSecurityHTTP(accounts.SecurityHTTPInputs{
		Routes:      routes,
		Compliance:  compSink,
		Credentials: storeOut.Credentials,
		Guard:       guard,
		Cookies:     noopCookies{},
		Responder:   testResponder{},
		Audit:       aud,
		Passwords:   pw,
		Clock:       clk,
		RuntimeCfg:  rtCfg,
	}); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		rec := httptest.NewRecorder()
		routes.mux.ServeHTTP(rec, req)
		return rec
	}

	// 3. Registration "closed" mode + accounts.registration-policy@1 + 403 rejection.
	rec := do(http.MethodPut, "/api/v1/admin/auth/registration-policy", map[string]any{"mode": "closed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("set registration policy closed failed: %d %s", rec.Code, rec.Body.String())
	}
	mode, err := regOut.RegistrationPolicy.GetRegistrationMode(t.Context())
	if err != nil || mode != api.RegistrationModeClosed {
		t.Fatalf("expected registration-policy@1 mode=closed, got %q err=%v", mode, err)
	}
	rec = do(http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email":            "newuser@example.test",
		"username":         "newuser",
		"password":         "StrongPass123!",
		"verificationCode": "123456",
	})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "accounts.registration_closed") {
		t.Fatalf("negative control failed: closed registration must reject with 403 accounts.registration_closed, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Negative control: allowSelfPasswordReset=false rejects POST /api/v1/auth/password-reset with 403 accounts.password_reset_disabled.
	rec = do(http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"email":            "bob@example.test",
		"newPassword":      "NewStrongPass123!",
		"verificationCode": "123456",
	})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "accounts.password_reset_disabled") {
		t.Fatalf("negative control failed: password reset must reject with 403 accounts.password_reset_disabled, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. Bulk restriction batch limit (adminBatchOpMaxUsers=2): 3 UIDs -> 422 accounts.batch_limit_exceeded.
	rec = do(http.MethodPost, "/api/v1/admin/users/bulk-restriction", map[string]any{
		"uids":   []int64{1, 2, 4},
		"action": "ban",
		"reason": "test",
	})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "accounts.batch_limit_exceeded") {
		t.Fatalf("expected 422 accounts.batch_limit_exceeded, got %d %s", rec.Code, rec.Body.String())
	}

	// Raise batch limit to 10 so we can test self + super_admin + regular + missing UID together.
	rtCfg.mu.Lock()
	rtCfg.values["security.login"] = []byte(`{"allowSelfPasswordReset":false,"adminBatchOpMaxUsers":10}`)
	rtCfg.mu.Unlock()

	rec = do(http.MethodPost, "/api/v1/admin/users/bulk-restriction", map[string]any{
		"uids":   []int64{1, 2, 4, 999},
		"action": "ban",
		"reason": "policy violation",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk-restriction failed: %d %s", rec.Code, rec.Body.String())
	}
	var bulkEnv struct {
		Data struct {
			SucceededUIDs []int64 `json:"succeededUids"`
			Failed        []struct {
				UID  int64  `json:"uid"`
				Code string `json:"code"`
			} `json:"failed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bulkEnv); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bulkEnv.Data.SucceededUIDs, []int64{4}) || len(bulkEnv.Data.Failed) != 3 {
		t.Fatalf("unexpected bulk-restriction result: %+v", bulkEnv.Data)
	}
	failByUID := map[int64]string{}
	for _, f := range bulkEnv.Data.Failed {
		failByUID[f.UID] = f.Code
	}
	if failByUID[1] != "accounts.cannot_restrict_self" || failByUID[2] != "accounts.cannot_restrict_super_admin" || failByUID[999] != "accounts.account_not_found" {
		t.Fatalf("negative control failed: expected self/super_admin/not_found protections, got %+v", failByUID)
	}

	// 6. Compliance report contribution ("security_posture") before unlocking UID 3 (so 1 locked, 1 restricted, 2 MFA, 4 total!).
	if len(compSink.items) != 1 || compSink.items[0].ID != "security_posture" || compSink.items[0].Section != "security_posture" {
		t.Fatalf("expected security_posture compliance contributor, got %+v", compSink.items)
	}
	snap, err := compSink.items[0].Collect(t.Context(), compliance.Filter{})
	if err != nil {
		t.Fatalf("compliance Collect failed: %v", err)
	}
	if snap.Section != "security_posture" || snap.Summary["totalAccounts"] != int64(4) || snap.Summary["mfaEnabledCount"] != int64(2) ||
		snap.Summary["currentlyLockedCount"] != int64(1) || snap.Summary["restrictedAccountsCount"] != int64(1) {
		t.Fatalf("unexpected compliance security_posture summary: %+v", snap.Summary)
	}
	if len(snap.Rows) != 2 {
		t.Fatalf("expected 2 compliance posture rows (1 restricted + 1 locked), got %+v", snap.Rows)
	}

	// 7. Bulk unlock UID 3 and missing UID 888.
	rec = do(http.MethodPost, "/api/v1/admin/users/bulk-unlock", map[string]any{
		"uids": []int64{3, 888},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk-unlock failed: %d %s", rec.Code, rec.Body.String())
	}
	bulkEnv.Data.SucceededUIDs = nil
	bulkEnv.Data.Failed = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &bulkEnv); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bulkEnv.Data.SucceededUIDs, []int64{3}) || len(bulkEnv.Data.Failed) != 1 || bulkEnv.Data.Failed[0].UID != 888 {
		t.Fatalf("unexpected bulk-unlock result: %+v", bulkEnv.Data)
	}

	// 8. CSV export negative control: cookie session MUST be rejected (RequireBearerOnly).
	rec = do(http.MethodGet, "/api/v1/admin/users/export", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("negative control failed: cookie-only export must be rejected by RequireBearerOnly, got %d", rec.Code)
	}

	// Switch to elevated Bearer token -> CSV export succeeds with exact SHA-256 & headers!
	guard.principal.AuthMethod = access.AuthBearer
	rec = do(http.MethodGet, "/api/v1/admin/users/export?status=banned&q=bob_dev", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("CSV export failed: %d %s", rec.Code, rec.Body.String())
	}
	if disp := rec.Header().Get("Content-Disposition"); disp != `attachment; filename="kanri-users.csv"` {
		t.Fatalf("unexpected Content-Disposition: %q", disp)
	}
	if cnt := rec.Header().Get("X-Export-Count"); cnt != "1" {
		t.Fatalf("expected X-Export-Count=1, got %q", cnt)
	}
	sum := sha256.Sum256(rec.Body.Bytes())
	wantHash := hex.EncodeToString(sum[:])
	if gotHash := rec.Header().Get("X-Export-SHA256"); gotHash != wantHash {
		t.Fatalf("X-Export-SHA256 mismatch: got %q want %q", gotHash, wantHash)
	}
	csvRows, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	wantHeader := []string{
		"uid", "accountId", "username", "nickname", "email", "department", "jobTitle", "roles",
		"status", "restrictionState", "mfaEnabled", "authenticatorType", "createdAt", "deletedAt", "scheduledPurgeAt", "lastLoginAt",
	}
	if len(csvRows) != 2 || !slices.Equal(csvRows[0], wantHeader) {
		t.Fatalf("unexpected CSV rows: %+v", csvRows)
	}
	if csvRows[1][0] != strconv.Itoa(4) || csvRows[1][2] != "bob_dev" || csvRows[1][4] != "bob@example.test" || csvRows[1][8] != "banned" || csvRows[1][10] != "false" {
		t.Fatalf("unexpected exported row: %+v", csvRows[1])
	}

	// Verify audit trail captured all 3 new admin actions.
	for _, action := range []string{"accounts.admin.bulk_restriction", "accounts.admin.bulk_unlock", "accounts.admin.export"} {
		if !aud.HasAction(action) {
			t.Errorf("missing expected audit action %q", action)
		}
	}

	// 9. Verify 1:1 alignment between extension.json, openapi.yaml, and registered HTTP handlers.
	manifestRaw, err := os.ReadFile("extension.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					declared[id] = true
				}
			}
		}
	}
	openapiRaw, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapiRaw, &doc); err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for p, methods := range doc.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" "+p] = true
		}
	}
	for id := range declared {
		if !documented[id] {
			t.Errorf("declared route %q missing from accounts/openapi.yaml", id)
		}
		if !routes.ids[id] {
			t.Errorf("declared route %q missing from accounts HTTP handlers", id)
		}
	}
	for id := range documented {
		if !declared[id] {
			t.Errorf("accounts/openapi.yaml route %q missing from accounts/extension.json", id)
		}
	}
}

type stubTeamsMembership struct {
	directByTeam      map[string][]string
	descendantsByTeam map[string][]string
}

func (s stubTeamsMembership) ResolveAccountTeams(_ context.Context, accountID string) ([]string, []string, error) {
	var direct, effective []string
	for tid, members := range s.directByTeam {
		if slices.Contains(members, accountID) {
			direct = append(direct, tid)
		}
	}
	for tid, members := range s.descendantsByTeam {
		if slices.Contains(members, accountID) {
			effective = append(effective, tid)
		}
	}
	return direct, effective, nil
}

func (s stubTeamsMembership) MembershipEpoch(_ context.Context) (int64, error) { return 1, nil }

func (s stubTeamsMembership) ListTeamMemberAccountIDs(_ context.Context, teamID string, includeDescendants bool) ([]string, error) {
	if includeDescendants {
		return append([]string(nil), s.descendantsByTeam[teamID]...), nil
	}
	return append([]string(nil), s.directByTeam[teamID]...), nil
}

type stubTeamsFallbackOnly struct {
	directByAccount    map[string][]string
	effectiveByAccount map[string][]string
}

func (s stubTeamsFallbackOnly) ResolveAccountTeams(_ context.Context, accountID string) ([]string, []string, error) {
	return append([]string(nil), s.directByAccount[accountID]...), append([]string(nil), s.effectiveByAccount[accountID]...), nil
}

func (s stubTeamsFallbackOnly) MembershipEpoch(_ context.Context) (int64, error) { return 1, nil }

func TestAdminExportUsersFilterParity(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clk := staticClock{now: now}
	ds := memstore.New("accounts-export-filter-test")
	router := memstore.NewRouter(ds, nil)
	storeOut, err := accounts.BindStore(accounts.StoreInputs{Router: router, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	pw, err := accounts.BindPasswords(accounts.PasswordInputs{
		Settings: accounts.PasswordSettings{MemoryKiB: 8192, Time: 1, Threads: 1, MaxInFlight: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	regOut, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials: storeOut.Credentials,
		Router:      router,
		Proofs:      okProofs{},
		Invitations: okInvites{},
		Profiles:    okProfiles{},
		Passwords:   pw,
		Clock:       clk,
	})
	if err != nil {
		t.Fatal(err)
	}

	tOld := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tMid := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

	seed := func(id string, uid int64, email string, created time.Time) {
		t.Helper()
		u := uid
		if err := storeOut.Credentials.InsertAccount(t.Context(), api.Credentials{
			UUID:            id,
			UID:             &u,
			Email:           email,
			EmailLower:      strings.ToLower(email),
			Password:        "hashed",
			Token:           "tok-" + id,
			Roles:           []string{"user"},
			Factor:          "none",
			Created:         created.UnixMilli(),
			Edited:          created.UnixMilli(),
			PasswordUpdated: created.UnixMilli(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// acc-1: direct member of team-eng, created Dec 1
	// acc-2: subteam member of team-eng (in team-eng-backend), created Dec 10
	// acc-3: member of team-design only, created Dec 18
	seed("acc-1", 1, "direct@example.test", tOld)
	seed("acc-2", 2, "subteam@example.test", tMid)
	seed("acc-3", 3, "other@example.test", tNew)

	cards := stubProfileCards{
		cards: map[string]session.ProfileCard{
			"acc-1": {AccountID: "acc-1", UID: 1, Username: "direct_user"},
			"acc-2": {AccountID: "acc-2", UID: 2, Username: "subteam_user"},
			"acc-3": {AccountID: "acc-3", UID: 3, Username: "other_user"},
		},
	}
	teams := stubTeamsMembership{
		directByTeam: map[string][]string{
			"team-eng":    {"acc-1"},
			"team-design": {"acc-3"},
		},
		descendantsByTeam: map[string][]string{
			"team-eng":    {"acc-1", "acc-2"},
			"team-design": {"acc-3"},
		},
	}

	guard := &bearerCheckingGuard{
		principal:  &access.Principal{AccountID: "acc-1", UID: 1, AuthMethod: access.AuthBearer},
		bearerOnly: true,
	}
	routes := &routeMap{mux: http.NewServeMux()}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:       routes,
		Registration: regOut.Registration,
		Credentials:  storeOut.Credentials,
		Proofs:       okProofs{},
		Guard:        guard,
		Cookies:      noopCookies{},
		Responder:    testResponder{},
		Passwords:    pw,
		Clock:        clk,
		ProfileCards: cards,
		Teams:        teams,
	}); err != nil {
		t.Fatal(err)
	}

	getUIDs := func(t *testing.T, target string) (int, []string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		routes.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			return rec.Code, nil
		}
		rows, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes())).ReadAll()
		if err != nil {
			t.Fatalf("parse CSV for %s: %v", target, err)
		}
		if gotCnt := rec.Header().Get("X-Export-Count"); gotCnt != strconv.Itoa(len(rows)-1) {
			t.Fatalf("%s: X-Export-Count=%q, want %d", target, gotCnt, len(rows)-1)
		}
		uids := make([]string, 0, len(rows)-1)
		for _, r := range rows[1:] {
			uids = append(uids, r[0])
		}
		return rec.Code, uids
	}

	// 1. teamId with default includeSubteams=true returns direct + subteam members.
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng"); code != http.StatusOK || !slices.Equal(uids, []string{"1", "2"}) {
		t.Fatalf("teamId default includeSubteams: code=%d uids=%v, want [1 2]", code, uids)
	}

	// 2. teamId with includeSubteams=false returns only direct members.
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng&includeSubteams=false"); code != http.StatusOK || !slices.Equal(uids, []string{"1"}) {
		t.Fatalf("teamId includeSubteams=false: code=%d uids=%v, want [1]", code, uids)
	}

	// 3. teamId with includeSubteams=0 also returns only direct members.
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng&includeSubteams=0"); code != http.StatusOK || !slices.Equal(uids, []string{"1"}) {
		t.Fatalf("teamId includeSubteams=0: code=%d uids=%v, want [1]", code, uids)
	}

	// 4. teamId with no members returns 200 with header-only CSV (0 rows).
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-empty"); code != http.StatusOK || len(uids) != 0 {
		t.Fatalf("teamId empty: code=%d uids=%v, want []", code, uids)
	}

	// 5. createdAfter is inclusive (>=) and excludes older accounts.
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?createdAfter=2026-12-10T00:00:00Z"); code != http.StatusOK || !slices.Equal(uids, []string{"2", "3"}) {
		t.Fatalf("createdAfter=Dec10: code=%d uids=%v, want [2 3]", code, uids)
	}

	// 6. Combined teamId + includeSubteams=true + createdAfter narrows to subteam member created on Dec 10.
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng&includeSubteams=true&createdAfter=2026-12-10T00:00:00Z"); code != http.StatusOK || !slices.Equal(uids, []string{"2"}) {
		t.Fatalf("combined teamId+createdAfter: code=%d uids=%v, want [2]", code, uids)
	}

	// 7. Invalid createdAfter returns 422 Unprocessable Entity.
	if code, _ := getUIDs(t, "/api/v1/admin/users/export?createdAfter=not-a-timestamp"); code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid createdAfter: got status %d, want 422", code)
	}

	// 8. Fallback path when Teams only implements ResolveAccountTeams (without ListTeamMemberAccountIDs).
	fallbackRoutes := &routeMap{mux: http.NewServeMux()}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:       fallbackRoutes,
		Registration: regOut.Registration,
		Credentials:  storeOut.Credentials,
		Proofs:       okProofs{},
		Guard:        guard,
		Cookies:      noopCookies{},
		Responder:    testResponder{},
		Passwords:    pw,
		Clock:        clk,
		ProfileCards: cards,
		Teams: stubTeamsFallbackOnly{
			directByAccount:    map[string][]string{"acc-1": {"team-eng"}, "acc-2": {"team-eng-be"}},
			effectiveByAccount: map[string][]string{"acc-1": {"team-eng"}, "acc-2": {"team-eng-be", "team-eng"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	routes = fallbackRoutes
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng&includeSubteams=true"); code != http.StatusOK || !slices.Equal(uids, []string{"1", "2"}) {
		t.Fatalf("fallback teamId includeSubteams=true: code=%d uids=%v, want [1 2]", code, uids)
	}
	if code, uids := getUIDs(t, "/api/v1/admin/users/export?teamId=team-eng&includeSubteams=false"); code != http.StatusOK || !slices.Equal(uids, []string{"1"}) {
		t.Fatalf("fallback teamId includeSubteams=false: code=%d uids=%v, want [1]", code, uids)
	}
}
