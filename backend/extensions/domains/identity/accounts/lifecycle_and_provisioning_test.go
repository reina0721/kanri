package accounts_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/lifecycle"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

type stubRuntimeCfg struct {
	mu   sync.Mutex
	vals map[string]map[string]any
}

func (s *stubRuntimeCfg) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ns, ok := s.vals[namespace]
	if !ok {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(ns)
	return raw, 1, true, err
}

func (s *stubRuntimeCfg) set(ns, key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vals == nil {
		s.vals = map[string]map[string]any{}
	}
	if s.vals[ns] == nil {
		s.vals[ns] = map[string]any{}
	}
	s.vals[ns][key] = val
}

type stubTeamAssigner struct {
	mu          sync.Mutex
	validTeams  map[string]bool
	assignments map[string][]string
}

func (t *stubTeamAssigner) ValidateTeamsExist(_ context.Context, teamIDs []string) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	validated := make([]string, 0, len(teamIDs))
	for _, id := range teamIDs {
		if !t.validTeams[id] {
			return nil, errors.New("team not found: " + id)
		}
		validated = append(validated, id)
	}
	return validated, nil
}

func (t *stubTeamAssigner) AssignAccountTeams(_ context.Context, accountID string, teamIDs []string, _, _ string, _ int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.assignments == nil {
		t.assignments = map[string][]string{}
	}
	t.assignments[accountID] = append([]string(nil), teamIDs...)
	return nil
}

type stubRoleAssigner struct {
	mu         sync.Mutex
	validRoles map[string]bool
	assigned   map[string][]string
}

func (r *stubRoleAssigner) ValidateRoles(_ context.Context, roleNames []string, allowSuperAdmin bool) ([]string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	resolved := make([]string, 0, len(roleNames))
	for _, name := range roleNames {
		if name == "super_admin" && !allowSuperAdmin {
			return nil, "privilege_escalation", errors.New("privilege escalation")
		}
		if !r.validRoles[name] {
			return nil, "role_not_found", errors.New("role not found")
		}
		resolved = append(resolved, name)
	}
	return resolved, "", nil
}

func (r *stubRoleAssigner) AssignInitialRoles(_ context.Context, accountID string, roleNames []string, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.assigned == nil {
		r.assigned = map[string][]string{}
	}
	r.assigned[accountID] = append([]string(nil), roleNames...)
	return nil
}

type stubRetentionGuard struct {
	mu   sync.Mutex
	held map[string]bool
}

func (g *stubRetentionGuard) CheckAllowed(_ context.Context, in lifecycle.RetentionCheckInput) (lifecycle.RetentionCheckResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held[in.OwnerAccountID] {
		return lifecycle.RetentionCheckResult{
			Allowed:   false,
			BlockedBy: "legal_hold",
			HoldID:    "hold-1",
			Reason:    "active legal hold",
		}, nil
	}
	return lifecycle.RetentionCheckResult{Allowed: true}, nil
}

type stubPermChecker struct {
	mu          sync.Mutex
	superAdmins map[string]bool
}

func (c *stubPermChecker) AllowedPermission(_ context.Context, p access.Principal, perm string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if perm == "*" {
		return c.superAdmins[p.AccountID], nil
	}
	return true, nil
}

type stubBearerGuard struct {
	wave1Guard
	requireBearer bool
}

func (g stubBearerGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Admin") != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if g.requireBearer && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, g.admin)
	}
}

type stubProfilesWithMeta struct {
	stubProfiles
	meta map[string][2]string
}

func (p *stubProfilesWithMeta) SeedWithMeta(ctx context.Context, accountID string, uid int64, name string, nickname, dept, jobTitle *string, created int64) error {
	if err := p.Seed(ctx, accountID, uid, name, nickname, created); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.meta == nil {
		p.meta = map[string][2]string{}
	}
	var d, j string
	if dept != nil {
		d = *dept
	}
	if jobTitle != nil {
		j = *jobTitle
	}
	p.meta[accountID] = [2]string{d, j}
	return nil
}

func (p *stubProfilesWithMeta) BatchByAccountIDs(_ context.Context, accountIDs []string) (map[string]session.ProfileCard, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]session.ProfileCard, len(accountIDs))
	want := make(map[string]bool, len(accountIDs))
	for _, id := range accountIDs {
		want[id] = true
	}
	for _, m := range p.byName {
		if want[m.AccountID] {
			out[m.AccountID] = session.ProfileCard{AccountID: m.AccountID, UID: m.UID, Username: m.Username}
		}
	}
	return out, nil
}

func TestAdminSoftHardDeleteAndOrgProvisioning(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatalf("store.Descriptor.Prepare: %v", err)
	}
	router := memds.NewRouter(ds)
	clk := &wave1Clock{now: time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)}
	storeOut, err := accounts.BindStore(accounts.StoreInputs{
		Router: router,
		Clock:  clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	pwCfg, err := accounts.LoadPasswords(ctx, stubConfigMap{
		"ACCOUNTS_PASSWORD_MEMORY_KIB": "1024",
		"ACCOUNTS_PASSWORD_TIME":       "1",
		"ACCOUNTS_PASSWORD_THREADS":    "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	pw, err := accounts.BindPasswords(accounts.PasswordInputs{Settings: pwCfg})
	if err != nil {
		t.Fatal(err)
	}

	aud := &captureAudit{}
	profs := &stubProfilesWithMeta{}
	cfg := &stubRuntimeCfg{}
	cfg.set("security.login", "defaultUserRoles", []string{"user"})
	cfg.set("security.login", "allowAdminHardDelete", true)
	cfg.set("security.login", "requireSoftDeleteBeforeHardDelete", true)
	cfg.set("security.login", "softDeleteRetentionDays", 30)

	teams := &stubTeamAssigner{validTeams: map[string]bool{"org-1": true, "dept-1": true}}
	roles := &stubRoleAssigner{validRoles: map[string]bool{"user": true, "editor": true, "super_admin": true}}
	retention := &stubRetentionGuard{held: map[string]bool{}}

	hooks := accounts.NewCleanupHooks()
	var softDeletedIDs, purgedIDs []string
	var failFirstAnon bool
	if err := hooks.AddCleanupHook(content.CleanupHook{
		ID: "test-domain",
		OnSoftDelete: func(_ context.Context, accountID string) error {
			softDeletedIDs = append(softDeletedIDs, accountID)
			return nil
		},
		AnonymizeAccount: func(_ context.Context, accountID string) error {
			if failFirstAnon {
				failFirstAnon = false
				return errors.New("transient cleanup error")
			}
			return nil
		},
		PurgeAccount: func(_ context.Context, accountID string) error {
			purgedIDs = append(purgedIDs, accountID)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	jobSinks := &captureJobSinks{}
	lifecycleExec, err := accounts.RegisterLifecycleWorker(accounts.LifecycleWorkerInputs{
		Credentials:  storeOut.Credentials,
		Audit:        aud,
		Clock:        clk,
		CleanupHooks: hooks,
		Retention:    retention,
		RuntimeCfg:   cfg,
		Handlers:     jobSinks,
		Schedules:    jobSinks,
	})
	if err != nil {
		t.Fatal(err)
	}

	regOut, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials:  storeOut.Credentials,
		Router:       router,
		Proofs:       stubProofs{},
		Profiles:     profs,
		Audit:        aud,
		Passwords:    pw,
		Clock:        clk,
		RuntimeCfg:   cfg,
		TeamAssigner: teams,
		RoleAssigner: roles,
	})
	if err != nil {
		t.Fatal(err)
	}

	permCheck := &stubPermChecker{superAdmins: map[string]bool{}}
	guard := &stubBearerGuard{
		wave1Guard: wave1Guard{
			resolve: storeOut.Credentials.ResolveSessionDirect,
			admin:   access.Principal{AccountID: "temp", UID: 1},
		},
		requireBearer: true,
	}

	routes := wave1Routes{}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:         routes,
		Registration:   regOut.Registration,
		Credentials:    storeOut.Credentials,
		Proofs:         stubProofs{},
		Guard:          guard,
		Cookies:        wave1Cookies{},
		Responder:      wave1Responder{},
		PermCheck:      permCheck,
		Audit:          aud,
		Passwords:      pw,
		Clock:          clk,
		UsernameLookup: profs,
		RuntimeCfg:     cfg,
	}); err != nil {
		t.Fatal(err)
	}
	if err := accounts.BindSecurityHTTP(accounts.SecurityHTTPInputs{
		Routes:         routes,
		Credentials:    storeOut.Credentials,
		Guard:          guard,
		Cookies:        wave1Cookies{},
		Responder:      wave1Responder{},
		Audit:          aud,
		Passwords:      pw,
		Clock:          clk,
		UsernameLookup: profs,
		ProfileCards:   profs,
		RuntimeCfg:     cfg,
		Retention:      retention,
		LifecycleExec:  lifecycleExec,
	}); err != nil {
		t.Fatal(err)
	}

	doReq := func(routeKey, method, path, body string, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		h := routes[routeKey]
		if h == nil {
			t.Fatalf("route not registered: %s", routeKey)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if strings.Contains(routeKey, "{uid}") {
			parts := strings.Split(strings.Trim(path, "/"), "/")
			for i, p := range parts {
				if p == "users" && i+1 < len(parts) {
					req.SetPathValue("uid", parts[i+1])
					break
				}
			}
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// 0. Bootstrap root super_admin account (uid=1)
	rec, bootPayload := doReq("POST /api/v1/auth/bootstrap", "POST", "/api/v1/auth/bootstrap",
		`{"email":"root@example.test","password":"secret-password-1","username":"rootadmin"}`, nil)
	if rec.Code != 201 {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	bootData := bootPayload["data"].(map[string]any)
	rootID := bootData["accountId"].(string)
	rootUID := int64(bootData["uid"].(float64))
	guard.admin = access.Principal{AccountID: rootID, UID: rootUID}
	permCheck.superAdmins[rootID] = true

	uidLookup := storeOut.Credentials.(api.UIDAccountLookup)

	// 1. Admin create user with optional org/department teams + default role + department/jobTitle
	rec, payload := doReq("POST /api/v1/admin/users", "POST", "/api/v1/admin/users",
		`{"email":"bob@example.test","password":"secret-password-1","username":"bob","teamIds":["org-1","dept-1"],"teamRole":"member","department":"Engineering","jobTitle":"Staff"}`,
		map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 201 {
		t.Fatalf("admin create user failed: %d %s", rec.Code, rec.Body.String())
	}
	bobData := payload["data"].(map[string]any)
	bobUID := int64(bobData["uid"].(float64))
	bobAcct, err := uidLookup.ByUID(ctx, bobUID)
	if err != nil {
		t.Fatalf("bob not found: %v", err)
	}
	if len(teams.assignments[bobAcct.UUID]) != 2 {
		t.Fatalf("expected 2 team assignments, got %v", teams.assignments[bobAcct.UUID])
	}
	if len(roles.assigned[bobAcct.UUID]) != 1 || roles.assigned[bobAcct.UUID][0] != "user" {
		t.Fatalf("expected default role [user], got %v", roles.assigned[bobAcct.UUID])
	}
	if profs.meta[bobAcct.UUID] != [2]string{"Engineering", "Staff"} {
		t.Fatalf("expected profile meta [Engineering Staff], got %v", profs.meta[bobAcct.UUID])
	}

	// 2. Non-super-admin cannot escalate super_admin role
	permCheck.superAdmins[rootID] = false
	rec, _ = doReq("POST /api/v1/admin/users", "POST", "/api/v1/admin/users",
		`{"email":"esc@example.test","password":"secret-password-1","username":"esc","roles":["super_admin"]}`,
		map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 403 {
		t.Fatalf("expected 403 role_escalation_forbidden, got %d %s", rec.Code, rec.Body.String())
	}
	permCheck.superAdmins[rootID] = true

	// 3. Invalid team returns 422
	rec, _ = doReq("POST /api/v1/admin/users", "POST", "/api/v1/admin/users",
		`{"email":"badteam@example.test","password":"secret-password-1","username":"badteam","teamIds":["no-such-team"]}`,
		map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 422 {
		t.Fatalf("expected 422 invalid_team, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. requireTeamOnAdminCreate blocks missing teamIds
	cfg.set("security.login", "requireTeamOnAdminCreate", true)
	rec, _ = doReq("POST /api/v1/admin/users", "POST", "/api/v1/admin/users",
		`{"email":"noteam@example.test","password":"secret-password-1","username":"noteam"}`,
		map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 422 {
		t.Fatalf("expected 422 team_required, got %d %s", rec.Code, rec.Body.String())
	}
	cfg.set("security.login", "requireTeamOnAdminCreate", false)

	// 5. Hard delete before soft delete is blocked when requireSoftDeleteBeforeHardDelete=true
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/purge", "DELETE", "/api/v1/admin/users/2/purge",
		`{"confirmUsername":"bob","reason":"test"}`,
		map[string]string{"X-Test-Admin": "1", "Authorization": "Bearer sudo-token"})
	if rec.Code != 409 {
		t.Fatalf("expected 409 soft_delete_required, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Self-delete is blocked
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}", "DELETE", "/api/v1/admin/users/1",
		`{"reason":"oops"}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 409 {
		t.Fatalf("expected 409 cannot_delete_self, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Soft delete bob succeeds, triggers OnSoftDelete hook, blocks login
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}", "DELETE", "/api/v1/admin/users/2",
		`{"reason":"offboarded"}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("soft delete failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(softDeletedIDs) != 1 || softDeletedIDs[0] != bobAcct.UUID {
		t.Fatalf("expected OnSoftDelete hook for %s, got %v", bobAcct.UUID, softDeletedIDs)
	}
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"bob@example.test","password":"secret-password-1"}`, nil)
	if rec.Code != 403 {
		t.Fatalf("expected 403 account_deleted on login, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. Restore bob succeeds and restores login
	rec, _ = doReq("POST /api/v1/admin/users/{uid}/restore", "POST", "/api/v1/admin/users/2/restore",
		`{}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("restore failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"bob@example.test","password":"secret-password-1"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("expected 200 login after restore, got %d %s", rec.Code, rec.Body.String())
	}

	// 9. Bulk soft delete bob + self (uid 1 fails, uid 2 succeeds)
	rec, payload = doReq("POST /api/v1/admin/users/bulk-soft-delete", "POST", "/api/v1/admin/users/bulk-soft-delete",
		`{"uids":[1,2],"reason":"bulk offboard"}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("bulk soft delete failed: %d %s", rec.Code, rec.Body.String())
	}
	bulkData := payload["data"].(map[string]any)
	if len(bulkData["succeededUids"].([]any)) != 1 || len(bulkData["failed"].([]any)) != 1 {
		t.Fatalf("unexpected bulk result: %+v", bulkData)
	}

	// 10. Hard delete without Bearer Sudo rejected 401
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/purge", "DELETE", "/api/v1/admin/users/2/purge",
		`{"confirmUsername":"bob","reason":"gdpr"}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 401 {
		t.Fatalf("expected 401 without bearer sudo, got %d", rec.Code)
	}

	// 11. Hard delete blocked by Legal Hold (423 Locked)
	retention.held[bobAcct.UUID] = true
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/purge", "DELETE", "/api/v1/admin/users/2/purge",
		`{"confirmUsername":"bob","reason":"gdpr"}`,
		map[string]string{"X-Test-Admin": "1", "Authorization": "Bearer sudo-token"})
	if rec.Code != 423 {
		t.Fatalf("expected 423 legal_hold_active, got %d %s", rec.Code, rec.Body.String())
	}
	delete(retention.held, bobAcct.UUID)

	// 12. Hard delete confirmUsername mismatch rejected (422)
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/purge", "DELETE", "/api/v1/admin/users/2/purge",
		`{"confirmUsername":"wrong","reason":"gdpr"}`,
		map[string]string{"X-Test-Admin": "1", "Authorization": "Bearer sudo-token"})
	if rec.Code != 422 {
		t.Fatalf("expected 422 confirm_username_mismatch, got %d %s", rec.Code, rec.Body.String())
	}

	// 13. Hard delete succeeds, invokes PurgeAccount hook, physically removes row
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/purge", "DELETE", "/api/v1/admin/users/2/purge",
		`{"confirmUsername":"bob","reason":"gdpr"}`,
		map[string]string{"X-Test-Admin": "1", "Authorization": "Bearer sudo-token"})
	if rec.Code != 200 {
		t.Fatalf("hard delete failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(purgedIDs) != 1 || purgedIDs[0] != bobAcct.UUID {
		t.Fatalf("expected PurgeAccount hook for %s, got %v", bobAcct.UUID, purgedIDs)
	}
	if _, err := uidLookup.ByUID(ctx, bobUID); !api.IsMissing(err) {
		t.Fatalf("expected bob account to be physically deleted, got err=%v", err)
	}

	// 14. Auto-purge sweep when softDeleteAutoPurgeEnabled=true
	rec, _ = doReq("POST /api/v1/admin/users", "POST", "/api/v1/admin/users",
		`{"email":"charlie@example.test","password":"secret-password-1","username":"charlie"}`,
		map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 201 {
		t.Fatalf("create charlie failed: %d", rec.Code)
	}
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}", "DELETE", "/api/v1/admin/users/3",
		`{"reason":"auto-purge test"}`, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("soft delete charlie failed: %d", rec.Code)
	}
	cfg.set("security.login", "softDeleteAutoPurgeEnabled", true)
	clk.Advance(31 * 24 * time.Hour)
	if err := jobSinks.handlers[0].Handle(ctx, jobs.JobContext{Payload: []byte(`{"sweep":true}`)}); err != nil {
		t.Fatalf("auto-purge sweep failed: %v", err)
	}
	if _, err := uidLookup.ByUID(ctx, 3); !api.IsMissing(err) {
		t.Fatalf("expected charlie to be auto-purged after 30d retention, got err=%v", err)
	}
}
