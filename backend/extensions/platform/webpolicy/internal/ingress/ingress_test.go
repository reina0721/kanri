package ingress

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

type observations struct {
	telemetry.Observer
	mu   sync.Mutex
	seen []telemetry.Sample
}

func (o *observations) Record(_ context.Context, s telemetry.Sample) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = append(o.seen, s)
}

func configured(t *testing.T, s section, obs telemetry.Observer) *Policy {
	t.Helper()
	cfg, err := Load(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, obs)
}
func TestBoundedSourcesAndTrustedForwarding(t *testing.T) {
	p := configured(t, section{"ADMISSION_LOGIN_POLICY": `{"ratePerSecond":1,"burst":1}`, "ADMISSION_TRUSTED_PROXIES": "127.0.0.1/32, 10.0.0.0/8"}, nil)
	for _, tt := range []struct{ remote, forwarded, want string }{
		{"192.0.2.6:70", "198.51.100.7", "192.0.2.6"},
		{"127.0.0.1:70", "192.0.2.18, 198.51.100.7, 10.0.0.1", "198.51.100.7"},
		{"127.0.0.1:70", "bad, 10.0.0.2", "127.0.0.1"},
		{"127.0.0.1:70", strings.Repeat("10.0.0.1,", 20) + "192.0.2.1", "127.0.0.1"},
		{"127.0.0.1:70", strings.Repeat("x", 2050), "127.0.0.1"},
		{"malformed", "192.0.2.1", "invalid IP"},
		{"[::ffff:192.0.2.6]:70", "192.0.2.1", "192.0.2.6"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tt.remote
		r.Header.Set("X-Forwarded-For", tt.forwarded)
		if got := p.source(p.Context(r)).Peer.String(); got != tt.want {
			t.Fatalf("wrong trust boundary for %s", tt.remote)
		}
	}
}

func TestOriginClassAndInstanceIsolation(t *testing.T) {
	o := &observations{}
	p := configured(t, section{"ADMISSION_ENFORCE_ORIGIN": "credentials", "ADMISSION_ALLOWED_ORIGINS": "https://console.example:443,http://localhost:4000"}, o)
	other := configured(t, nil, nil)
	for _, tc := range []struct {
		origin []string
		site   string
		allow  bool
		reason string
	}{
		{nil, "", true, "absent"}, {nil, "cross-site", false, "cross"},
		{nil, "same-site", false, "cross"}, {nil, "same-origin", true, "absent"}, {nil, "none", true, "absent"}, {nil, "unknown", false, "cross"},
		{[]string{"https://console.example"}, "cross-site", true, "trusted"},
		{[]string{"http://localhost:4000"}, "", true, "trusted"},
		{[]string{"https://console.example:444"}, "same-site", false, "cross"},
		{[]string{"https://console.example.attacker.invalid"}, "", false, "cross"},
		{[]string{"null"}, "", false, "cross"},
		{[]string{"https://console.example", "https://console.example"}, "", false, "cross"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header["Origin"] = tc.origin
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		ctx := p.Context(r)
		if p.AllowOrigin(ctx, admission.Credentials) != tc.allow || o.seen[len(o.seen)-1].Outcome != tc.reason {
			t.Fatal("unexpected origin decision", tc.reason)
		}
		if !p.AllowOrigin(ctx, admission.Signing) {
			t.Fatal("an unconfigured class rejected the request")
		}
		if !tc.allow && o.seen[len(o.seen)-1].Outcome != "would_cross" {
			t.Fatal("shadow origin was not recorded")
		}
		if other.source(ctx).Origin != admission.CrossOrigin {
			t.Fatal("origin proof leaked between instances")
		}
	}
	if p.AllowOrigin(t.Context(), admission.Credentials) {
		t.Fatal("enforcement accepted missing request provenance")
	}
}

type rateClock struct{ at time.Time }

func (c *rateClock) Now() time.Time { return c.at }

func TestRateSeparatesPeerAndVerifiedSubjectWithBoundedReclaim(t *testing.T) {
	o := &observations{}
	cfg, err := Load(t.Context(), section{"ADMISSION_LOGIN_POLICY": `{"mode":"enforce","ratePerSecond":1,"burst":1,"maxKeys":4,"idleTTL":"1s"}`})
	if err != nil {
		t.Fatal(err)
	}
	wall := &rateClock{at: time.Unix(100, 0)}
	p := NewWithClock(cfg, o, wall)
	attempt := func(peer string, actor admission.Subject) bool {
		t.Helper()
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = peer + ":8731"
		release, ok := p.Begin(p.Context(r), admission.Login, actor)
		release()
		return ok
	}
	u := admission.VerifiedUUID("private")
	if !attempt("192.0.2.1", u) || attempt("192.0.2.2", u) || attempt("192.0.2.1", admission.VerifiedUID(12)) {
		t.Fatal("peer and verified actor budgets were not independent")
	}
	if !attempt("192.0.2.3", admission.Subject{}) || attempt("192.0.2.4", admission.Subject{}) {
		t.Fatal("full table did not share its overflow budget")
	}
	for i := range 100 {
		attempt("198.51.100."+strconv.Itoa(i), admission.Subject{})
	}
	if len(p.budgets[admission.Login].entries) != 4 {
		t.Fatal("unbounded source table")
	}
	wall.at = wall.at.Add(2 * time.Second)
	if !attempt("192.0.2.5", admission.Subject{}) || len(p.budgets[admission.Login].entries) != 1 {
		t.Fatal("idle source quotas were not reclaimed")
	}
	for _, s := range o.seen {
		if s.Signal != "admission.rate" || s.Operation != "login" || (s.Outcome != "allowed" && s.Outcome != "rate") {
			t.Fatal("unbounded metric label")
		}
	}
}

func TestConcurrentPermitReleaseAndShadow(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		o := &observations{}
		p := configured(t, section{"ADMISSION_MAIL_POLICY": `{"maxInFlight":1,"mode":"` + mode + `"}`}, o)
		ctx, cancel := context.WithCancel(t.Context())
		first, ok := p.Begin(ctx, admission.Mail, admission.Subject{})
		if !ok {
			t.Fatal("first work rejected")
		}
		var admitted atomic.Int32
		var group sync.WaitGroup
		for range 20 {
			group.Go(func() {
				release, ok := p.Begin(t.Context(), admission.Mail, admission.Subject{})
				if ok {
					admitted.Add(1)
				}
				release()
			})
		}
		group.Wait()
		if mode == "observe" && admitted.Load() != 20 || mode == "enforce" && admitted.Load() != 0 {
			t.Fatal("wrong concurrent admission count")
		}
		want := "concurrency"
		if mode == "observe" {
			want = "would_concurrency"
		}
		for _, sample := range o.seen[1:] {
			if sample.Outcome != want {
				t.Fatal("wrong saturation observation")
			}
		}
		cancel()
		first()
		first()
		release, ok := p.Begin(t.Context(), admission.Mail, admission.Subject{})
		release()
		if !ok {
			t.Fatal("permit was not released after canceled work returned")
		}
		release, ok = p.Begin(ctx, admission.Mail, admission.Subject{})
		release()
		if ok != (mode == "observe") {
			t.Fatal("unexpected cancellation decision")
		}
		release, ok = p.Begin(ctx, admission.Login, admission.Subject{})
		release()
		if !ok {
			t.Fatal("other class inherited a deployment threshold")
		}
	}
}

func TestRateShadowEnforcementAndIsolation(t *testing.T) {
	observe := &observations{}
	shadow := configured(t, section{"ADMISSION_LOGIN_POLICY": `{"ratePerSecond":0.001,"burst":1}`}, observe)
	active := configured(t, section{"ADMISSION_LOGIN_POLICY": `{"ratePerSecond":0.001,"burst":1,"mode":"enforce"}`}, nil)
	r := httptest.NewRequest("POST", "/", nil)
	attempt := func(p *Policy) bool {
		release, ok := p.Begin(p.Context(r), admission.Login, admission.Subject{})
		release()
		return ok
	}
	if !attempt(shadow) || !attempt(shadow) || observe.seen[1].Outcome != "would_rate" {
		t.Fatal("shadow traffic was not observed without rejecting it")
	}
	if !attempt(active) || attempt(active) {
		t.Fatal("two assembled instances shared source quota state")
	}
}

func TestInvalidConfigReportsOnlyTheOwnerField(t *testing.T) {
	for _, tc := range []struct{ k, v string }{
		{"ADMISSION_LOGIN_POLICY", "secret"}, {"ADMISSION_REGISTER_POLICY", `{"unknown":"secret"}`},
		{"ADMISSION_SIGNING_POLICY", `{"ratePerSecond":1}`}, {"ADMISSION_MAIL_POLICY", `{"maxKeys":100000000}`},
		{"ADMISSION_ENFORCE_ORIGIN", "untrusted-secret"}, {"ADMISSION_TRUSTED_PROXIES", "10.0.0.0/90"},
		{"ADMISSION_ALLOWED_ORIGINS", "https://host.test?"}, {"ADMISSION_ALLOWED_ORIGINS", "https://name:secret@host.test"},
		{"ADMISSION_ALLOWED_ORIGINS", "https://*.host.test"}, {"ADMISSION_ALLOWED_ORIGINS", "https://host.test:65536"},
	} {
		_, err := Load(t.Context(), section{tc.k: tc.v})
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != tc.k || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe or missing configuration diagnostic", tc.k)
		}
	}
}

type discardSamples struct{ telemetry.Observer }

func (discardSamples) Record(context.Context, telemetry.Sample) {}

func BenchmarkIngressObservedOrigin(b *testing.B) {
	p := New(Settings{}, discardSamples{})
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = netip.MustParseAddrPort("127.0.0.1:12345").String()
	b.ReportAllocs()
	for b.Loop() {
		p.AllowOrigin(p.Context(r), admission.Credentials)
	}
}

func TestGuardedCredentialsInteractionLookupAndSeparatePeerAccountQuotas(t *testing.T) {
	wall := &rateClock{at: time.Unix(1000, 0)}
	cfg, err := Load(t.Context(), section{
		"ADMISSION_DEFAULT_MODE":       "enforce",
		"ADMISSION_GUARDED_POLICY":     `{"peerRatePerSecond":10,"peerBurst":10,"accountRatePerSecond":0.2,"accountBurst":1}`,
		"ADMISSION_CREDENTIALS_POLICY": `{"ratePerSecond":0.5,"burst":1}`,
		"ADMISSION_INTERACTION_POLICY": `{"peerRatePerSecond":50,"peerBurst":50,"accountRatePerSecond":1,"accountBurst":2}`,
		"ADMISSION_LOOKUP_POLICY":      `{"peerRatePerSecond":0.5,"peerBurst":1}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	obs := &observations{}
	p := NewWithClock(cfg, obs, wall)

	// Shared NAT IP (192.0.2.99): User A hits account quota (1 burst, 5s refill),
	// receives real Retry-After=5, AND does not burn NAT peer tokens for User B!
	req := httptest.NewRequest("POST", "/api/v1/videos/1/comments", nil)
	req.RemoteAddr = "192.0.2.99:5000"
	ctx := p.Context(req)
	userA := admission.VerifiedUUID("acct-a")
	userB := admission.VerifiedUUID("acct-b")

	rel, ok, retry := admission.BeginWithRetry(ctx, p, admission.Guarded, userA)
	rel()
	if !ok || retry != 0 {
		t.Fatalf("first guarded call failed: ok=%t retry=%d", ok, retry)
	}
	rel, ok, retry = admission.BeginWithRetry(ctx, p, admission.Guarded, userA)
	rel()
	if ok || retry != 5 {
		t.Fatalf("expected userA guarded rejection with retry=5s, got ok=%t retry=%d", ok, retry)
	}
	// User B on the SAME NAT IP must succeed immediately!
	rel, ok, retry = admission.BeginWithRetry(ctx, p, admission.Guarded, userB)
	rel()
	if !ok || retry != 0 {
		t.Fatalf("expected userB on same NAT IP to pass, got ok=%t retry=%d", ok, retry)
	}

	// Credentials, Interaction, Lookup all enforce (no silent pass-through).
	for _, tc := range []struct {
		class admission.Class
		sub   admission.Subject
		burst int
		want  int
	}{
		{admission.Credentials, userA, 1, 2},
		{admission.Interaction, userA, 2, 1},
		{admission.Lookup, admission.Subject{}, 1, 2},
	} {
		for i := 0; i < tc.burst; i++ {
			r, allowed, _ := admission.BeginWithRetry(ctx, p, tc.class, tc.sub)
			r()
			if !allowed {
				t.Fatalf("class %s burst #%d unexpectedly rejected", tc.class, i)
			}
		}
		r, allowed, wait := admission.BeginWithRetry(ctx, p, tc.class, tc.sub)
		r()
		if allowed || wait != tc.want {
			t.Fatalf("class %s expected reject with retry=%ds, got allowed=%t retry=%ds", tc.class, tc.want, allowed, wait)
		}
	}
}

func TestCursorSweepBypassesUnrefilledBucketAndNeverEvictsLimitedKey(t *testing.T) {
	wall := &rateClock{at: time.Unix(2000, 0)}
	// Peer refills in 1s (rate=1, burst=1); account refills in 100s (rate=0.01, burst=1); idleTTL=1s; maxKeys=3.
	cfg, err := Load(t.Context(), section{
		"ADMISSION_LOGIN_POLICY": `{"mode":"enforce","peerRatePerSecond":1,"peerBurst":1,"accountRatePerSecond":0.01,"accountBurst":1,"maxKeys":3,"idleTTL":"1s"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := NewWithClock(cfg, nil, wall)
	attempt := func(peer string, actor admission.Subject) bool {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = peer + ":9000"
		release, ok := p.Begin(p.Context(r), admission.Login, actor)
		release()
		return ok
	}

	// Slot 0: Peer 192.0.2.1 + slow-refilling account "locked-acct" consumes its 1 account token (takes 100s to refill).
	lockedAcct := admission.VerifiedUUID("locked-acct")
	if !attempt("192.0.2.1", lockedAcct) {
		t.Fatal("initial login attempt should pass")
	}
	// Slot 2: Peer 192.0.2.2 (anonymous, refills in 1s). Now table is full: 3 keys (peer1, lockedAcct, peer2).
	if !attempt("192.0.2.2", admission.Subject{}) {
		t.Fatal("second peer should fit in last table slot")
	}
	if len(p.budgets[admission.Login].entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(p.budgets[admission.Login].entries))
	}

	// Flood 500 spoofed IPs while table is full: "locked-acct" must NEVER be evicted to reset its 100s penalty!
	for i := 0; i < 500; i++ {
		attempt("198.51.100."+strconv.Itoa(i%250), admission.Subject{})
	}

	// Advance 2s (> idleTTL=1s, peer1 & peer2 have refilled to burst=1, while lockedAcct still has 0.02 < 1 tokens!).
	wall.at = wall.at.Add(2 * time.Second)

	// New peer 192.0.2.99 arrives: circular cursor sweeps past slow-refilling lockedAcct,
	// reclaims refilled peer1 & peer2 without head-of-line blocking, and keeps lockedAcct locked!
	if !attempt("192.0.2.99", admission.Subject{}) {
		t.Fatal("new peer should be admitted into reclaimed slot")
	}
	if len(p.budgets[admission.Login].entries) != 2 {
		t.Fatalf("entries = %d, want 2 (lockedAcct + 192.0.2.99)", len(p.budgets[admission.Login].entries))
	}
	if attempt("192.0.2.50", lockedAcct) {
		t.Fatal("unrefilled rate-limited account must NEVER be evicted or reset")
	}
}

type stubDistributedStore struct {
	mu      sync.Mutex
	calls   int
	lastKey string
	lastLim int
	lastWin time.Duration
	allow   bool
	retry   time.Duration
	err     error
}

func (s *stubDistributedStore) Allow(_ context.Context, bucketKey string, limit int, window time.Duration) (bool, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.lastKey = bucketKey
	s.lastLim = limit
	s.lastWin = window
	return s.allow, s.retry, s.err
}

func TestDistributedStoreDelegationFallbackAndOpenAPIClass(t *testing.T) {
	wall := &rateClock{at: time.Unix(3000, 0)}
	cfg, err := Load(t.Context(), section{
		"ADMISSION_DEFAULT_MODE":   "enforce",
		"ADMISSION_OPENAPI_POLICY": `{"ratePerSecond":2,"burst":120}`,
		"ADMISSION_LOGIN_POLICY":   `{"peerRatePerSecond":0.5,"peerBurst":1}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	dist := &stubDistributedStore{allow: true}
	p := NewWithOptions(cfg, nil, wall, dist)

	req := httptest.NewRequest("GET", "/api/v1/videos", nil)
	req.RemoteAddr = "198.51.100.10:4444"
	ctx := p.Context(req)

	// 1. OpenAPI class delegates to distributed store with 120 / 60s window!
	rel, ok, retry := admission.BeginWithRetry(ctx, p, admission.OpenAPI, admission.Subject{})
	rel()
	if !ok || retry != 0 || dist.calls != 1 || dist.lastLim != 120 || dist.lastWin != 60*time.Second || !strings.Contains(dist.lastKey, "admission:openapi:peer:198.51.100.10") {
		t.Fatalf("distributed OpenAPI allow mismatch: ok=%t retry=%d calls=%d lim=%d win=%v key=%q", ok, retry, dist.calls, dist.lastLim, dist.lastWin, dist.lastKey)
	}

	// 2. Distributed store rejection propagates real Retry-After.
	dist.allow = false
	dist.retry = 7 * time.Second
	rel, ok, retry = admission.BeginWithRetry(ctx, p, admission.OpenAPI, admission.Subject{})
	rel()
	if ok || retry != 7 {
		t.Fatalf("distributed deny mismatch: ok=%t retry=%d", ok, retry)
	}

	// 3. When distributed store returns disabled/transient error, falls back seamlessly to local limiter!
	dist.err = errors.New("distributed store disabled")
	rel, ok, retry = admission.BeginWithRetry(ctx, p, admission.Login, admission.Subject{})
	rel()
	if !ok || retry != 0 {
		t.Fatalf("local fallback 1st attempt should pass: ok=%t retry=%d", ok, retry)
	}
	rel, ok, retry = admission.BeginWithRetry(ctx, p, admission.Login, admission.Subject{})
	rel()
	if ok || retry != 2 {
		t.Fatalf("local fallback 2nd attempt should enforce local 2s refill: ok=%t retry=%d", ok, retry)
	}
}

func TestAnonymousCookiesRequireALocalHTTPEntry(t *testing.T) {
	p := configured(t, section{"ADMISSION_TRUSTED_PROXIES": "127.0.0.1/32", "ADMISSION_ALLOWED_ORIGINS": "http://archives.lan"}, nil)
	for _, tc := range []struct {
		url, remote, proto, forwarded string
		local                         bool
	}{
		{"http://192.168.1.5/", "192.168.1.9:80", "", "", true},
		{"https://192.168.1.5/", "192.168.1.9:80", "http", "", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "http", "", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "http", "invalid", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "https", "192.168.1.9", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "", "192.168.1.9", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "http,https", "192.168.1.9", false},
		{"http://192.168.1.5/", "127.0.0.1:80", "http", "192.168.1.9", true},
		{"http://192.168.1.5/", "127.0.0.1:80", "http", "198.51.100.3", false},
		{"http://archives.lan/", "192.168.1.9:80", "", "", true},
		{"http://unconfigured.example/", "192.168.1.9:80", "", "", false},
		{"http://192.168.1.5/", "192.168.1.9:80", "http", "192.168.1.12", false},
		{"http://192.168.1.5/", "198.51.100.5:80", "", "", false},
	} {
		r := httptest.NewRequest("GET", tc.url, nil)
		r.RemoteAddr = tc.remote
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if p.LocalPlainHTTP(r) != tc.local {
			t.Errorf("origin=%s peer=%s proto=%q expected local=%t", tc.url, tc.remote, tc.proto, tc.local)
		}
	}
}

func TestAllowPlainHTTPCookieFollowsExplicitSettingAndRejectsHTTPS(t *testing.T) {
	strict := configured(t, nil, nil)
	r := httptest.NewRequest("GET", "http://198.51.100.20:5173/api/v1/shares/tok/access", nil)
	r.RemoteAddr = "198.51.100.9:40000"
	if strict.AllowPlainHTTPCookie(r) {
		t.Fatal("default policy must not allow plain HTTP cookies on public IP")
	}

	compat := configured(t, section{"AUTH_SESSION_COOKIE_SECURE": "false"}, nil)
	if !compat.AllowPlainHTTPCookie(r) {
		t.Fatal("explicit AUTH_SESSION_COOKIE_SECURE=false must allow plain HTTP cookies")
	}
	httpsReq := httptest.NewRequest("GET", "https://example.test/api/v1/shares/tok/access", nil)
	if compat.AllowPlainHTTPCookie(httpsReq) {
		t.Fatal("HTTPS request must never allow plain HTTP cookies")
	}
	proxyHTTPS := httptest.NewRequest("GET", "http://kanri-backend:30000/api/v1/shares/tok/access", nil)
	proxyHTTPS.Header.Set("X-Forwarded-Proto", "https")
	if compat.AllowPlainHTTPCookie(proxyHTTPS) {
		t.Fatal("X-Forwarded-Proto=https must reject plain HTTP cookies")
	}
	forwardedHTTPS := httptest.NewRequest("GET", "http://kanri-backend:30000/api/v1/shares/tok/access", nil)
	forwardedHTTPS.Header.Set("Forwarded", "for=198.51.100.9;proto=https")
	if compat.AllowPlainHTTPCookie(forwardedHTTPS) {
		t.Fatal("Forwarded proto=https must reject plain HTTP cookies")
	}
	if _, err := Load(t.Context(), section{"SERVER_TLS_MODE": "direct", "AUTH_SESSION_COOKIE_SECURE": "false"}); err == nil {
		t.Fatal("direct TLS with AUTH_SESSION_COOKIE_SECURE=false must fail validation")
	}
}
