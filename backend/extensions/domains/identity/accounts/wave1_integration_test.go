package accounts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type wave1Clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *wave1Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *wave1Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type wave1Routes map[string]http.Handler

func (r wave1Routes) AddRoute(rt transport.Route) error {
	r[rt.Method+" "+rt.Path] = rt.Handle
	return nil
}

type wave1Responder struct{}

func (wave1Responder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (wave1Responder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (wave1Responder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (wave1Responder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (wave1Responder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type wave1Guard struct {
	resolve func(context.Context, string) (access.Principal, bool, error)
	admin   access.Principal
}

func (g wave1Guard) principalFromReq(r *http.Request) (*access.Principal, bool) {
	if r.Header.Get("X-Test-Admin") == "1" {
		p := g.admin
		return &p, true
	}
	c, err := r.Cookie("kanri_session")
	if err != nil || c.Value == "" {
		return nil, false
	}
	p, ok, err := g.resolve(r.Context(), c.Value)
	if err != nil || !ok || p.IsFrozen() {
		return nil, false
	}
	return &p, true
}

func (g wave1Guard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := g.principalFromReq(r)
		next(w, r, p)
	}
}

func (g wave1Guard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := g.principalFromReq(r)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *p)
	}
}

func (g wave1Guard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Admin") != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, g.admin)
	}
}

type wave1Cookies struct{}

func (wave1Cookies) SetSession(w http.ResponseWriter, rawToken string, _ time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: rawToken, Path: "/"})
}

func (wave1Cookies) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: "", MaxAge: -1, Path: "/"})
}

type stubProofs struct{}

func (stubProofs) VerifyEmail(context.Context, string, string, string) error           { return nil }
func (stubProofs) VerifyAccount(context.Context, string, string, string, string) error { return nil }
func (stubProofs) VerifyLoginTOTP(context.Context, string, string, string) error       { return nil }

type stubInvitations struct {
	mu    sync.Mutex
	valid map[string]bool
}

func (s *stubInvitations) Available(_ context.Context, code string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.valid[code], nil
}

func (s *stubInvitations) Claim(_ context.Context, code string, _ int64, _ string, _ int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.valid[code] {
		return false, nil
	}
	delete(s.valid, code)
	return true, nil
}

type stubProfiles struct {
	mu      sync.Mutex
	byName  map[string]session.UsernameMatch
	regions []string
}

func (p *stubProfiles) NormalizeUsername(name string) string { return strings.TrimSpace(name) }
func (p *stubProfiles) Seed(_ context.Context, accountID string, uid int64, name string, _ *string, _ int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byName == nil {
		p.byName = map[string]session.UsernameMatch{}
	}
	p.byName[strings.ToLower(name)] = session.UsernameMatch{AccountID: accountID, UID: uid, Username: name}
	return nil
}
func (p *stubProfiles) ResolveByUsername(_ context.Context, username string) (session.UsernameMatch, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.byName[strings.ToLower(strings.TrimSpace(username))]
	return m, ok, nil
}
func (p *stubProfiles) TouchActiveRegion(_ context.Context, accountID, countryCode, regionName string, _ int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.regions = append(p.regions, accountID+":"+countryCode+":"+regionName)
	return nil
}

type stubPeerExtractor struct{}

func (stubPeerExtractor) ClientIP(r *http.Request) (netip.Addr, bool) {
	raw := strings.TrimSpace(r.Header.Get("X-Test-IP"))
	if raw == "" {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(raw)
	return addr, err == nil
}
func (stubPeerExtractor) SanitizeIP(addr netip.Addr) string { return geoip.SanitizeAddr(addr) }

type stubGeoLookup struct {
	byIP map[string]geoip.Location
}

func (g stubGeoLookup) LookupIP(_ context.Context, addr netip.Addr, _ []string) (geoip.Location, bool, error) {
	loc, ok := g.byIP[addr.String()]
	return loc, ok, nil
}

type stubMagicLink struct {
	mu     sync.Mutex
	tokens map[string]session.MagicLinkResult
}

func (m *stubMagicLink) ConsumeMagicLink(_ context.Context, rawToken string) (session.MagicLinkResult, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res, ok := m.tokens[rawToken]
	if !ok {
		return session.MagicLinkResult{}, false, nil
	}
	delete(m.tokens, rawToken)
	return res, true, nil
}

type captureAlerts struct {
	mu     sync.Mutex
	alerts []session.LoginAlertInput
}

func (a *captureAlerts) SendLoginAlert(_ context.Context, in session.LoginAlertInput) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.alerts = append(a.alerts, in)
	return nil
}

type captureAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *captureAudit) Record(_ context.Context, ev audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, ev)
	return nil
}

func (a *captureAudit) HasAction(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ev := range a.events {
		if ev.Action.String() == name {
			return true
		}
	}
	return false
}

type captureEnqueuer struct {
	mu       sync.Mutex
	enqueued []jobs.Request
	canceled []string
}

func (e *captureEnqueuer) Enqueue(_ context.Context, req jobs.Request) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.enqueued = append(e.enqueued, req)
	return "job-1", nil
}
func (e *captureEnqueuer) CancelByDedupe(_ context.Context, key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.canceled = append(e.canceled, key)
	return nil
}
func (e *captureEnqueuer) GetStatus(context.Context, string) (jobs.Record, bool, error) {
	return jobs.Record{}, false, nil
}

type captureJobSinks struct {
	handlers  []jobs.HandlerSpec
	schedules []jobs.ScheduleSpec
}

func (c *captureJobSinks) AddHandler(h jobs.HandlerSpec) error   { c.handlers = append(c.handlers, h); return nil }
func (c *captureJobSinks) AddSchedule(s jobs.ScheduleSpec) error { c.schedules = append(c.schedules, s); return nil }

type captureExportSink struct {
	sources []content.ExportSource
}

func (c *captureExportSink) AddExportSource(src content.ExportSource) error {
	c.sources = append(c.sources, src)
	return nil
}

type stubConfigMap map[string]string

func (m stubConfigMap) Lookup(k string) (string, bool) { v, ok := m[k]; return v, ok }

func TestWave1AccountsFullFlowMongo(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 60*time.Second)
	native := mongoadapters.Database{DB: db}
	if err := store.Ensure(ctx, db, mongoadapters.ForDatabase(db)); err != nil {
		t.Fatalf("store.Ensure: %v", err)
	}
	clk := &wave1Clock{now: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	storeOut, err := accounts.BindStore(accounts.StoreInputs{
		Database:     native.Connection(),
		Transactions: native,
		Clock:        clk,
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
	invites := &stubInvitations{valid: map[string]bool{"INV-1": true}}
	profiles := &stubProfiles{}
	geo := stubGeoLookup{byIP: map[string]geoip.Location{
		"203.0.113.10": {CountryCode: "JP", CountryName: "Japan", RegionName: "Tokyo", CityName: "Shibuya"},
		"198.51.100.7": {CountryCode: "US", CountryName: "United States", RegionName: "California", CityName: "San Jose"},
	}}
	magic := &stubMagicLink{tokens: map[string]session.MagicLinkResult{}}
	alerts := &captureAlerts{}
	enq := &captureEnqueuer{}

	reg, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials:  storeOut.Credentials,
		Transactions: native,
		Proofs:       stubProofs{},
		Invitations:  invites,
		Profiles:     profiles,
		Audit:        aud,
		Passwords:    pw,
		Clock:        clk,
	})
	if err != nil {
		t.Fatal(err)
	}

	routes := wave1Routes{}
	guard := wave1Guard{
		resolve: storeOut.Credentials.ResolveSessionDirect,
		admin:   access.Principal{AccountID: "admin-root", UID: 999, SessionID: "admin-sess"},
	}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:         routes,
		Registration:   reg,
		Credentials:    storeOut.Credentials,
		Proofs:         stubProofs{},
		Guard:          guard,
		Cookies:        wave1Cookies{},
		Responder:      wave1Responder{},
		Audit:          aud,
		Passwords:      pw,
		Clock:          clk,
		PeerExtractor:  stubPeerExtractor{},
		GeoIP:          geo,
		SecurityAlert:  alerts,
		UsernameLookup: profiles,
		ActiveRegion:   profiles,
		Enqueuer:       enq,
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
		PeerExtractor:  stubPeerExtractor{},
		GeoIP:          geo,
		MagicLink:      magic,
		SecurityAlert:  alerts,
		UsernameLookup: profiles,
		ActiveRegion:   profiles,
		Enqueuer:       enq,
	}); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 27 {
		t.Fatalf("expected 15 + 12 = 27 accounts routes, got %d", len(routes))
	}

	doReq := func(routeKey, method, path, body string, cookie *http.Cookie, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		h := routes[routeKey]
		if h == nil {
			t.Fatalf("route %q not registered", routeKey)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		for k, v := range headers {
			if strings.HasPrefix(k, "PATH:") {
				req.SetPathValue(strings.TrimPrefix(k, "PATH:"), v)
			} else {
				req.Header.Set(k, v)
			}
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var parsed map[string]any
		if len(rec.Body.Bytes()) > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), &parsed) // best-effort JSON decode in test helper
		}
		return rec, parsed
	}

	// --- Feature #1: Registration Admission Modes (invite_only -> open -> quiz_pass) ---
	rec, body := doReq("GET /api/v1/auth/registration-policy", "GET", "/api/v1/auth/registration-policy", "", nil, nil)
	if rec.Code != 200 || body["data"].(map[string]any)["mode"] != api.RegistrationModeInviteOnly {
		t.Fatalf("default policy mismatch: %d %v", rec.Code, body)
	}

	// Switch to open mode via admin route.
	rec, body = doReq("PUT /api/v1/admin/auth/registration-policy", "PUT", "/api/v1/admin/auth/registration-policy",
		`{"mode":"open"}`, nil, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 || !aud.HasAction("accounts.registration_policy.update") {
		t.Fatalf("open policy update failed: %d %v", rec.Code, body)
	}
	// Register user #1 in open mode WITHOUT invitation code!
	rec, body = doReq("POST /api/v1/auth/register", "POST", "/api/v1/auth/register",
		`{"email":"alice@example.test","username":"alice_user","verificationCode":"123456","password":"secret-password-1","deviceFingerprint":"fp-1"}`,
		nil, map[string]string{"X-Test-IP": "203.0.113.10"})
	if rec.Code != 201 {
		t.Fatalf("open registration failed: %d %v", rec.Code, body)
	}
	aliceData := body["data"].(map[string]any)
	aliceID := aliceData["accountId"].(string)
	aliceUID := int64(aliceData["uid"].(float64))
	aliceCookie := rec.Result().Cookies()[0]

	// Switch to quiz_pass mode & update bank.
	rec, _ = doReq("PUT /api/v1/admin/auth/registration-policy", "PUT", "/api/v1/admin/auth/registration-policy",
		`{"mode":"quiz_pass"}`, nil, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("quiz_pass policy update failed: %d", rec.Code)
	}
	rec, _ = doReq("PUT /api/v1/admin/auth/entrance-quiz", "PUT", "/api/v1/admin/auth/entrance-quiz",
		`{"questions":[
			{"questionId":"q1","prompt":"P1","options":["A","B"],"correctIndex":1,"active":true},
			{"questionId":"q2","prompt":"P2","options":["A","B"],"correctIndex":0,"active":true},
			{"questionId":"q3","prompt":"P3","options":["A","B"],"correctIndex":1,"active":true},
			{"questionId":"q4","prompt":"P4","options":["A","B"],"correctIndex":0,"active":true},
			{"questionId":"q5","prompt":"P5","options":["A","B"],"correctIndex":1,"active":true}
		]}`, nil, map[string]string{"X-Test-Admin": "1"})
	if rec.Code != 200 {
		t.Fatalf("quiz bank update failed: %d", rec.Code)
	}
	// Public GET quiz must NOT expose correctIndex.
	rec, _ = doReq("GET /api/v1/auth/entrance-quiz", "GET", "/api/v1/auth/entrance-quiz", "", nil, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "correctIndex") {
		t.Fatalf("quiz leaked correctIndex or failed: %d %s", rec.Code, rec.Body.String())
	}
	// Failing score (3/5 = 60%) -> passed=false, no token.
	rec, body = doReq("POST /api/v1/auth/entrance-quiz/submit", "POST", "/api/v1/auth/entrance-quiz/submit",
		`{"answers":{"q1":1,"q2":0,"q3":1,"q4":1,"q5":0}}`, nil, nil)
	if rec.Code != 200 || body["data"].(map[string]any)["passed"] != false {
		t.Fatalf("expected failed quiz: %d %v", rec.Code, body)
	}
	// Passing score (4/5 = 80%) -> passed=true, issues quizPassToken.
	rec, body = doReq("POST /api/v1/auth/entrance-quiz/submit", "POST", "/api/v1/auth/entrance-quiz/submit",
		`{"answers":{"q1":1,"q2":0,"q3":1,"q4":0,"q5":0}}`, nil, nil)
	quizData := body["data"].(map[string]any)
	if rec.Code != 200 || quizData["passed"] != true || quizData["quizPassToken"] == "" {
		t.Fatalf("expected passing quiz with token: %d %v", rec.Code, body)
	}
	passToken := quizData["quizPassToken"].(string)

	// Register bob using quizPassToken -> 201; reusing same token -> 422 quiz_pass_unavailable!
	rec, _ = doReq("POST /api/v1/auth/register", "POST", "/api/v1/auth/register",
		`{"email":"bob@example.test","username":"bob_user","verificationCode":"123456","password":"bob-password-1","quizPassToken":"`+passToken+`"}`,
		nil, nil)
	if rec.Code != 201 {
		t.Fatalf("quiz_pass registration failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReq("POST /api/v1/auth/register", "POST", "/api/v1/auth/register",
		`{"email":"charlie@example.test","username":"charlie","verificationCode":"123456","password":"charlie-password","quizPassToken":"`+passToken+`"}`,
		nil, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "accounts.quiz_pass_unavailable") {
		t.Fatalf("reused quiz pass should fail 422: %d %s", rec.Code, rec.Body.String())
	}

	// --- Feature #3 & #5: Unified Email / UID / Username Login + GeoIP + Trust + Anomalous Login Alert ---
	// Login by numeric UID from SAME device/IP -> no anomaly alert.
	rec, body = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"identifier":"1","password":"secret-password-1","deviceFingerprint":"fp-1"}`,
		nil, map[string]string{"X-Test-IP": "203.0.113.10"})
	if rec.Code != 200 || len(alerts.alerts) != 0 {
		t.Fatalf("UID login failed or unexpected alert: status=%d alerts=%d body=%v", rec.Code, len(alerts.alerts), body)
	}
	// Login by username from UNSEEN device + UNSEEN country/region -> triggers accounts.login.alert + SecurityAlert + TouchActiveRegion!
	rec, body = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"identifier":"alice_user","password":"secret-password-1","deviceFingerprint":"fp-new-laptop"}`,
		nil, map[string]string{"X-Test-IP": "198.51.100.7"})
	if rec.Code != 200 {
		t.Fatalf("username login failed: %d %v", rec.Code, body)
	}
	if !aud.HasAction("accounts.login.alert") || len(alerts.alerts) != 1 || alerts.alerts[0].Region != "California" || alerts.alerts[0].MaskedIP != "198.51.100.0/24" {
		t.Fatalf("expected anomalous login alert, got audit=%v alerts=%+v", aud.HasAction("accounts.login.alert"), alerts.alerts)
	}
	if len(profiles.regions) == 0 {
		t.Fatal("expected TouchActiveRegion to be called on login")
	}
	newSessionID := body["data"].(map[string]any)["sessionId"].(string)
	aliceCookie = rec.Result().Cookies()[0]

	// Missing account runs constant-time dummy compare and returns 401.
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"identifier":"nobody_here","password":"secret-password-1"}`, nil, nil)
	if rec.Code != 401 {
		t.Fatalf("expected 401 for missing username, got %d", rec.Code)
	}

	// Trust & untrust session + verify GET /api/v1/me/sessions projection.
	rec, _ = doReq("PUT /api/v1/me/sessions/{sessionId}/trust", "PUT", "/api/v1/me/sessions/"+newSessionID+"/trust",
		"", aliceCookie, map[string]string{"PATH:sessionId": newSessionID})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"trusted":true`) {
		t.Fatalf("trust session failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReq("GET /api/v1/me/sessions", "GET", "/api/v1/me/sessions", "", aliceCookie, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"maskedIp":"198.51.100.0/24"`) || !strings.Contains(rec.Body.String(), `"geoRegion":"California"`) || !strings.Contains(rec.Body.String(), `"trusted":true`) {
		t.Fatalf("sessions projection missing GeoIP/trust fields: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReq("DELETE /api/v1/me/sessions/{sessionId}/trust", "DELETE", "/api/v1/me/sessions/"+newSessionID+"/trust",
		"", aliceCookie, map[string]string{"PATH:sessionId": newSessionID})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"trusted":false`) {
		t.Fatalf("untrust session failed: %d %s", rec.Code, rec.Body.String())
	}

	// --- Feature #4: Email Magic Link Verify ---
	magic.tokens["magic-raw-1"] = session.MagicLinkResult{EmailLowerCase: "alice@example.test"}
	rec, body = doReq("POST /api/v1/auth/magic-link/verify", "POST", "/api/v1/auth/magic-link/verify",
		`{"token":"magic-raw-1","deviceFingerprint":"fp-1"}`, nil, map[string]string{"X-Test-IP": "203.0.113.10"})
	if rec.Code != 200 || body["data"].(map[string]any)["factor"] != "magic_link" {
		t.Fatalf("magic link verify failed: %d %v", rec.Code, body)
	}
	aliceCookie = rec.Result().Cookies()[0]
	// Reusing consumed magic link -> 401.
	rec, _ = doReq("POST /api/v1/auth/magic-link/verify", "POST", "/api/v1/auth/magic-link/verify",
		`{"token":"magic-raw-1"}`, nil, nil)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "accounts.magic_link_invalid") {
		t.Fatalf("reused magic link should fail 401: %d %s", rec.Code, rec.Body.String())
	}

	// --- Feature #7: Data Export Source (zero secret leakage) ---
	exportSink := &captureExportSink{}
	if err := accounts.RegisterExport(accounts.ExportInputs{
		Credentials: storeOut.Credentials,
		Clock:       clk,
		Sources:     exportSink,
	}); err != nil {
		t.Fatal(err)
	}
	if len(exportSink.sources) != 1 || exportSink.sources[0].ID != "accounts" || exportSink.sources[0].Filename != "accounts.json" {
		t.Fatalf("unexpected export source registration: %+v", exportSink.sources)
	}
	exported, err := exportSink.sources[0].Export(ctx, aliceID)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}
	exportedStr := string(exported)
	if !strings.Contains(exportedStr, `"alice@example.test"`) ||
		strings.Contains(exportedStr, "argon2id") ||
		strings.Contains(exportedStr, "secret-password-1") ||
		strings.Contains(exportedStr, "tokenHash") ||
		strings.Contains(exportedStr, "ipHash") {
		t.Fatalf("export missing fields or leaked secret: %s", exportedStr)
	}

	// --- Feature #9: Memorialized Account Protection ---
	rec, _ = doReq("POST /api/v1/admin/users/{uid}/memorialize", "POST", "/api/v1/admin/users/1/memorialize",
		`{"reason":"Community tribute","commentPolicy":"followers_only"}`, nil, map[string]string{"X-Test-Admin": "1", "PATH:uid": "1"})
	if rec.Code != 200 || !aud.HasAction("accounts.memorialize") {
		t.Fatalf("memorialize failed: %d %s", rec.Code, rec.Body.String())
	}
	// Blocks password login, magic link login, and password reset!
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"alice@example.test","password":"secret-password-1"}`, nil, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "accounts.account_memorialized") {
		t.Fatalf("memorialized account login must be 403: %d %s", rec.Code, rec.Body.String())
	}
	magic.tokens["magic-memorial"] = session.MagicLinkResult{EmailLowerCase: "alice@example.test"}
	rec, _ = doReq("POST /api/v1/auth/magic-link/verify", "POST", "/api/v1/auth/magic-link/verify",
		`{"token":"magic-memorial"}`, nil, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "accounts.account_memorialized") {
		t.Fatalf("memorialized magic link must be 403: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReq("POST /api/v1/auth/password-reset", "POST", "/api/v1/auth/password-reset",
		`{"email":"alice@example.test","newPassword":"new-password-123","verificationCode":"123456"}`, nil, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "accounts.account_memorialized") {
		t.Fatalf("memorialized password reset must be 403: %d %s", rec.Code, rec.Body.String())
	}
	// Restore from memorialized state.
	rec, _ = doReq("DELETE /api/v1/admin/users/{uid}/memorialize", "DELETE", "/api/v1/admin/users/1/memorialize",
		"", nil, map[string]string{"X-Test-Admin": "1", "PATH:uid": "1"})
	if rec.Code != 200 || !aud.HasAction("accounts.unmemorialize") {
		t.Fatalf("unmemorialize failed: %d %s", rec.Code, rec.Body.String())
	}

	// Re-login after unmemorialize.
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"alice@example.test","password":"secret-password-1","deviceFingerprint":"fp-1"}`,
		nil, map[string]string{"X-Test-IP": "203.0.113.10"})
	if rec.Code != 200 {
		t.Fatalf("login after unmemorialize failed: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookie = rec.Result().Cookies()[0]

	// --- Feature #6: Deactivation Cooling-Off, Cancel, Login-Cancel, & Lifecycle Worker + Cleanup Hooks ---
	rec, _ = doReq("POST /api/v1/me/deactivation", "POST", "/api/v1/me/deactivation",
		`{"password":"secret-password-1","coolingOffDays":14}`, aliceCookie, nil)
	if rec.Code != 200 || !aud.HasAction("accounts.deactivation.request") || len(enq.enqueued) != 1 {
		t.Fatalf("deactivation request failed: status=%d enq=%d body=%s", rec.Code, len(enq.enqueued), rec.Body.String())
	}
	// Login without cancelDeactivation -> 403 accounts.account_deactivating.
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"alice@example.test","password":"secret-password-1"}`, nil, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "accounts.account_deactivating") {
		t.Fatalf("expected 403 account_deactivating: %d %s", rec.Code, rec.Body.String())
	}
	// Cancel via POST /api/v1/auth/deactivation/cancel -> 200 + fresh session + job canceled!
	rec, _ = doReq("POST /api/v1/auth/deactivation/cancel", "POST", "/api/v1/auth/deactivation/cancel",
		`{"identifier":"alice@example.test","password":"secret-password-1"}`, nil, nil)
	if rec.Code != 200 || !aud.HasAction("accounts.deactivation.cancel") || len(enq.canceled) != 1 {
		t.Fatalf("deactivation cancel failed: status=%d canceled=%d body=%s", rec.Code, len(enq.canceled), rec.Body.String())
	}
	aliceCookie = rec.Result().Cookies()[0]

	// Re-request deactivation (7 days) -> cancel seamlessly via login{cancelDeactivation:true}!
	rec, _ = doReq("POST /api/v1/me/deactivation", "POST", "/api/v1/me/deactivation",
		`{"password":"secret-password-1","coolingOffDays":7}`, aliceCookie, nil)
	if rec.Code != 200 {
		t.Fatalf("second deactivation failed: %d", rec.Code)
	}
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"alice@example.test","password":"secret-password-1","cancelDeactivation":true}`, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("login with cancelDeactivation failed: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookie = rec.Result().Cookies()[0]

	// Re-request deactivation (7 days), advance clock 8 days, run lifecycle worker + cleanup hook!
	rec, _ = doReq("POST /api/v1/me/deactivation", "POST", "/api/v1/me/deactivation",
		`{"password":"secret-password-1","coolingOffDays":7}`, aliceCookie, nil)
	if rec.Code != 200 {
		t.Fatalf("third deactivation failed: %d", rec.Code)
	}
	hooks := accounts.NewCleanupHooks()
	var cleanedAccounts []string
	if err := hooks.AddCleanupHook(content.CleanupHook{
		ID: "test-cleanup",
		AnonymizeAccount: func(_ context.Context, accountID string) error {
			cleanedAccounts = append(cleanedAccounts, accountID)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	jobSinks := &captureJobSinks{}
	if err := accounts.RegisterLifecycleWorker(accounts.LifecycleWorkerInputs{
		Credentials:  storeOut.Credentials,
		Audit:        aud,
		Clock:        clk,
		CleanupHooks: hooks,
		Handlers:     jobSinks,
		Schedules:    jobSinks,
	}); err != nil {
		t.Fatal(err)
	}
	if len(jobSinks.handlers) != 1 || len(jobSinks.schedules) != 1 || jobSinks.schedules[0].Interval != 15*time.Minute {
		t.Fatalf("unexpected lifecycle worker job registrations: %+v %+v", jobSinks.handlers, jobSinks.schedules)
	}
	clk.Advance(8 * 24 * time.Hour)
	if err := jobSinks.handlers[0].Handle(ctx, jobs.JobContext{Payload: []byte(`{"sweep":true}`)}); err != nil {
		t.Fatalf("lifecycle worker sweep failed: %v", err)
	}
	if len(cleanedAccounts) != 1 || cleanedAccounts[0] != aliceID || !aud.HasAction("accounts.deactivation.finalize") {
		t.Fatalf("expected cleanup hook + finalize audit for %s (uid=%d), got %v", aliceID, aliceUID, cleanedAccounts)
	}
	// Anonymized account cannot log in anymore.
	rec, _ = doReq("POST /api/v1/auth/login", "POST", "/api/v1/auth/login",
		`{"email":"alice@example.test","password":"secret-password-1"}`, nil, nil)
	if rec.Code != 401 {
		t.Fatalf("expected 401 after anonymization, got %d", rec.Code)
	}
}
