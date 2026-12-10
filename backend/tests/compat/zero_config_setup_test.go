package compat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func waitHealthy(t *testing.T, baseURL string, done <-chan error, diag *syncBuffer) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("server exited prematurely: err=%v\ndiag:\n%s", err, diag.String())
		default:
		}
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server at %s did not become healthy in time\ndiag:\n%s", baseURL, diag.String())
}

func TestZeroConfigTwoPhaseSetupHotSwitchAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	port := freePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	// Isolate working directory and ensure zero DATABASE_* env vars are set.
	t.Chdir(t.TempDir())
	for _, k := range []string{"DATABASE_URI", "DATABASE_MODE", "DATABASE_NAME", "DATABASE_EMBEDDED_PATH"} {
		if prev, had := os.LookupEnv(k); had {
			t.Cleanup(func() { _ = os.Setenv(k, prev) })
		}
		_ = os.Unsetenv(k)
	}
	t.Setenv("KANRI_DATA_DIR", dataDir)
	t.Setenv("SERVER_ENV", "dev")
	t.Setenv("SERVER_HOST", "127.0.0.1")
	t.Setenv("SERVER_PORT", strconv.Itoa(port))
	t.Setenv("SERVER_TLS_MODE", "proxy")
	t.Setenv("LOG_LEVEL", "error")

	diag := &syncBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serverfull.RunWithDiagnostics(ctx, diag)
	}()
	stopped := false
	stopFirst := func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(10 * time.Second):
			return fmt.Errorf("server did not stop within timeout")
		}
	}
	defer func() {
		if err := stopFirst(); err != nil {
			t.Error(err)
		}
	}()

	waitHealthy(t, baseURL, done, diag)

	// Extract printed Setup Token for remote-access verification.
	tokenMatch := regexp.MustCompile(`Remote / proxied Setup Token:\s*([0-9a-f]{32})`).FindStringSubmatch(diag.String())
	if len(tokenMatch) != 2 {
		t.Fatalf("expected setup banner with 32-char token, got:\n%s", diag.String())
	}
	setupToken := tokenMatch[1]

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second, Jar: jar}

	doReq := func(method, path string, body any, headers map[string]string) (int, map[string]any, http.Header) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, r)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &out)
		}
		return resp.StatusCode, out, resp.Header
	}

	// 1. Setup Mode checks: /readyz=503, /api/v1/spaces=503 setup.not_configured, /setup/status=200 configured=false.
	code, _, _ := doReq(http.MethodGet, "/readyz", nil, nil)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("expected /readyz=503 in setup mode, got %d", code)
	}

	code, spacesErr, _ := doReq(http.MethodGet, "/api/v1/spaces", nil, nil)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("expected /api/v1/spaces=503 in setup mode, got %d (%v)", code, spacesErr)
	}
	if errObj, _ := spacesErr["error"].(map[string]any); errObj["code"] != "setup.not_configured" {
		t.Fatalf("expected setup.not_configured, got %v", spacesErr)
	}

	code, statusEnv, _ := doReq(http.MethodGet, "/api/v1/system/setup/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("status=%d env=%v", code, statusEnv)
	}
	stData := statusEnv["data"].(map[string]any)
	if stData["configured"] != false || stData["mode"] != "setup" || stData["isLoopbackRequest"] != true || stData["requiresSetupToken"] != false {
		t.Fatalf("unexpected loopback setup status: %+v", stData)
	}

	// 2. Reverse-proxied remote request must require Setup Token.
	code, remoteStatus, _ := doReq(http.MethodGet, "/api/v1/system/setup/status", nil, map[string]string{
		"X-Forwarded-For": "203.0.113.55",
	})
	if code != http.StatusOK {
		t.Fatalf("remote status=%d", code)
	}
	if rs := remoteStatus["data"].(map[string]any); rs["requiresSetupToken"] != true || rs["isLoopbackRequest"] != false {
		t.Fatalf("remote proxied request must require setup token: %+v", rs)
	}

	// Missing token from remote proxy rejected with 403.
	code, deniedEnv, _ := doReq(http.MethodPost, "/api/v1/system/setup/test-database", map[string]any{
		"database": map[string]any{"mode": "embedded"},
	}, map[string]string{"X-Forwarded-For": "203.0.113.55"})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing remote setup token, got %d (%v)", code, deniedEnv)
	}

	// Valid Setup Token from remote proxy succeeds.
	code, remoteProbe, _ := doReq(http.MethodPost, "/api/v1/system/setup/test-database", map[string]any{
		"database": map[string]any{"mode": "embedded"},
	}, map[string]string{
		"X-Forwarded-For":     "203.0.113.55",
		"X-Kanri-Setup-Token": setupToken,
	})
	if code != http.StatusOK || remoteProbe["data"].(map[string]any)["ok"] != true {
		t.Fatalf("expected valid remote setup token to pass, got %d %v", code, remoteProbe)
	}

	// 3. Direct loopback probes skip Setup Token smoothly.
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"/api/v1/system/setup/test-database", map[string]any{"database": map[string]any{"mode": "embedded"}}},
		{"/api/v1/system/setup/test-cache", map[string]any{"cache": map[string]any{"mode": "memory"}}},
		{"/api/v1/system/setup/test-storage", map[string]any{"objectStorage": map[string]any{"driver": "local"}}},
	} {
		c, env, _ := doReq(http.MethodPost, tc.path, tc.body, nil)
		if c != http.StatusOK || env["data"].(map[string]any)["ok"] != true {
			t.Fatalf("%s failed on loopback: code=%d env=%v", tc.path, c, env)
		}
	}

	// 4. Failed preflight apply does NOT persist config.json.
	code, _, _ = doReq(http.MethodPost, "/api/v1/system/setup/apply", map[string]any{
		"database":      map[string]any{"mode": "mongodb", "uri": "not-a-valid-uri"},
		"cache":         map[string]any{"mode": "memory"},
		"objectStorage": map[string]any{"driver": "local"},
		"admin":         map[string]any{"email": "admin@kanri.local", "username": "admin", "password": "StrongPassword123!"},
	}, nil)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid mongodb apply, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("failed apply must not leave config.json behind")
	}

	// 5. Apply Embedded Standalone default on loopback (NO token needed) -> hot-switch without restart!
	code, applyEnv, applyHdr := doReq(http.MethodPost, "/api/v1/system/setup/apply", map[string]any{
		"database":      map[string]any{"mode": "embedded"},
		"cache":         map[string]any{"mode": "memory"},
		"objectStorage": map[string]any{"driver": "local"},
		"admin": map[string]any{
			"email":    "founder@kanri.local",
			"username": "founder",
			"password": "FounderPassword123!",
			"nickname": "Kanri Founder",
		},
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusOK {
		t.Fatalf("setup apply failed: code=%d env=%v\ndiag:\n%s", code, applyEnv, diag.String())
	}
	applyData := applyEnv["data"].(map[string]any)
	if applyData["applied"] != true || applyData["adminCreated"] != true || applyData["mode"] != "running" {
		t.Fatalf("unexpected apply response: %+v", applyData)
	}
	if !strings.Contains(strings.Join(applyHdr.Values("Set-Cookie"), ";"), "kanri_session=") {
		t.Fatalf("expected kanri_session cookie from setup apply, got %v", applyHdr.Values("Set-Cookie"))
	}

	// 6. Immediately verify Running Mode on the EXACT SAME port without restart!
	code, runningStatus, _ := doReq(http.MethodGet, "/api/v1/system/setup/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("running status failed: %d", code)
	}
	rsData := runningStatus["data"].(map[string]any)
	if rsData["configured"] != true || rsData["mode"] != "running" || (rsData["dbMode"] != "sqlite" && rsData["dbMode"] != "embedded") {
		t.Fatalf("unexpected running status: %+v", rsData)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "topology.json")); err != nil {
		t.Fatalf("expected persisted topology.json in %s: %v", dataDir, err)
	}

	// Setup apply is now permanently locked (409).
	code, lockedEnv, _ := doReq(http.MethodPost, "/api/v1/system/setup/apply", map[string]any{
		"database":      map[string]any{"mode": "embedded"},
		"cache":         map[string]any{"mode": "memory"},
		"objectStorage": map[string]any{"driver": "local"},
		"admin":         map[string]any{"email": "x@y.z", "username": "xx", "password": "Password123!"},
	}, nil)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 after setup lock, got %d (%v)", code, lockedEnv)
	}

	// /readyz is now 200.
	code, _, _ = doReq(http.MethodGet, "/readyz", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("expected /readyz=200 after hot-switch, got %d", code)
	}

	// Authenticated session from /apply works immediately: create a space!
	code, meEnv, _ := doReq(http.MethodGet, "/api/v1/me", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("expected /api/v1/me=200 with session from setup apply, got %d (%v)", code, meEnv)
	}
	code, createSpaceEnv, _ := doReq(http.MethodPost, "/api/v1/spaces", map[string]any{
		"slug":        "company-handbook",
		"name":        "Company Handbook",
		"description": "Persisted across restart",
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusCreated {
		t.Fatalf("create space failed: code=%d env=%v", code, createSpaceEnv)
	}

	// 7. Stop first server and restart a brand-new instance with same KANRI_DATA_DIR (still ZERO DATABASE_* env!).
	if err := stopFirst(); err != nil {
		t.Fatalf("first server shutdown error: %v", err)
	}

	port2 := freePort(t)
	baseURL2 := fmt.Sprintf("http://127.0.0.1:%d", port2)
	t.Setenv("SERVER_PORT", strconv.Itoa(port2))
	diag2 := &syncBuffer{}
	ctx2, cancel2 := context.WithCancel(t.Context())
	done2 := make(chan error, 1)
	go func() {
		done2 <- serverfull.RunWithDiagnostics(ctx2, diag2)
	}()
	defer func() {
		cancel2()
		<-done2
	}()

	waitHealthy(t, baseURL2, done2, diag2)
	if strings.Contains(diag2.String(), "SETUP MODE") {
		t.Fatalf("restarted server should boot straight into Running Mode, got:\n%s", diag2.String())
	}

	// Verify /setup/status reports configured=true and previously created admin + space persisted!
	jar2, _ := cookiejar.New(nil)
	client2 := &http.Client{Timeout: 10 * time.Second, Jar: jar2}
	resp, err := client2.Get(baseURL2 + "/api/v1/system/setup/status")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("restarted status check failed: err=%v resp=%v", err, resp)
	}
	var st2 map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&st2)
	_ = resp.Body.Close()
	if st2["data"].(map[string]any)["configured"] != true {
		t.Fatalf("restarted server not configured: %+v", st2)
	}

	// P0-1 end-to-end verification: unauthenticated GET /api/v1/bootstrap on an already-initialized
	// serverfull instance MUST report bootstrapped=true and include siteConfig.
	bootResp, err := client2.Get(baseURL2 + "/api/v1/bootstrap")
	if err != nil || bootResp.StatusCode != http.StatusOK {
		t.Fatalf("unauthenticated /api/v1/bootstrap failed: err=%v resp=%v", err, bootResp)
	}
	var bootEnv map[string]any
	_ = json.NewDecoder(bootResp.Body).Decode(&bootEnv)
	_ = bootResp.Body.Close()
	bootData, _ := bootEnv["data"].(map[string]any)
	if bootData["bootstrapped"] != true {
		t.Fatalf("P0-1 regression: unauthenticated /api/v1/bootstrap reported bootstrapped=%v, want true (body=%+v)", bootData["bootstrapped"], bootEnv)
	}
	if bootData["siteConfig"] == nil {
		t.Fatalf("expected non-nil siteConfig in /api/v1/bootstrap snapshot")
	}

	// Login with founder account created during first setup and confirm space exists!
	loginBody, _ := json.Marshal(map[string]string{"email": "founder@kanri.local", "password": "FounderPassword123!"})
	loginReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL2+"/api/v1/auth/login", bytes.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", baseURL2)
	loginResp, err := client2.Do(loginReq)
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login after restart failed: err=%v resp=%v", err, loginResp)
	}
	if stHdr := loginResp.Header.Get("Server-Timing"); stHdr != "" {
		t.Fatalf("expected Server-Timing suppressed on /api/v1/auth/login, got %q", stHdr)
	}
	_ = loginResp.Body.Close()

	spResp, err := client2.Get(baseURL2 + "/api/v1/spaces")
	if err != nil || spResp.StatusCode != http.StatusOK {
		t.Fatalf("list spaces after restart failed: err=%v resp=%v", err, spResp)
	}
	if spResp.Header.Get("Server-Timing") == "" {
		t.Fatalf("expected Server-Timing header on authenticated /api/v1/spaces")
	}
	rawSp, _ := io.ReadAll(spResp.Body)
	_ = spResp.Body.Close()
	if !strings.Contains(string(rawSp), "Company Handbook") {
		t.Fatalf("persisted space missing after restart: %s", string(rawSp))
	}

	dashResp, err := client2.Get(baseURL2 + "/api/v1/admin/dashboard/summary")
	if err != nil || dashResp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard summary failed: err=%v resp=%v", err, dashResp)
	}
	var dashEnv map[string]any
	_ = json.NewDecoder(dashResp.Body).Decode(&dashEnv)
	_ = dashResp.Body.Close()
	dashData, _ := dashEnv["data"].(map[string]any)
	healthMap, _ := dashData["health"].(map[string]any)
	if healthMap["live"] != true || healthMap["ready"] != true {
		t.Fatalf("unexpected dashboard health summary: %+v", dashEnv)
	}
}

func TestPlainHTTPSessionCookieCompatibilityEndToEnd(t *testing.T) {
	dataDir := t.TempDir()
	port := freePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	t.Chdir(t.TempDir())
	for _, k := range []string{"DATABASE_URI", "DATABASE_MODE", "DATABASE_NAME", "DATABASE_EMBEDDED_PATH", "MONGODB_URI"} {
		if prev, had := os.LookupEnv(k); had {
			t.Cleanup(func() { _ = os.Setenv(k, prev) })
		}
		_ = os.Unsetenv(k)
	}
	t.Setenv("KANRI_DATA_DIR", dataDir)
	t.Setenv("SERVER_ENV", "prod")
	t.Setenv("SERVER_HOST", "127.0.0.1")
	t.Setenv("SERVER_PORT", strconv.Itoa(port))
	t.Setenv("SERVER_TLS_MODE", "proxy")
	t.Setenv("AUTH_SESSION_COOKIE_SECURE", "false")
	t.Setenv("CORS_ALLOWED_ORIGINS", baseURL)
	t.Setenv("ADMISSION_ALLOWED_ORIGINS", baseURL)
	t.Setenv("KANRI_SETUP_REQUIRE_TOKEN", "false")
	t.Setenv("LOG_LEVEL", "error")

	diag := &syncBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serverfull.RunWithDiagnostics(ctx, diag)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
		}
	})

	waitHealthy(t, baseURL, done, diag)
	if !strings.Contains(diag.String(), "AUTH_SESSION_COOKIE_SECURE=false") {
		t.Fatalf("expected setup banner notice for AUTH_SESSION_COOKIE_SECURE=false, got:\n%s", diag.String())
	}

	client := &http.Client{Timeout: 10 * time.Second}

	// 1. Setup Mode reports sessionCookieSecure: false.
	stResp, err := client.Get(baseURL + "/api/v1/system/setup/status")
	if err != nil || stResp.StatusCode != http.StatusOK {
		t.Fatalf("setup status failed: err=%v resp=%v", err, stResp)
	}
	var stEnv map[string]any
	_ = json.NewDecoder(stResp.Body).Decode(&stEnv)
	_ = stResp.Body.Close()
	if stEnv["data"].(map[string]any)["sessionCookieSecure"] != false {
		t.Fatalf("expected setup status sessionCookieSecure=false, got %+v", stEnv)
	}

	// 2. Setup apply over plain HTTP issues non-Secure kanri_session_http.
	applyPayload, _ := json.Marshal(map[string]any{
		"database":      map[string]any{"mode": "embedded"},
		"cache":         map[string]any{"mode": "memory"},
		"objectStorage": map[string]any{"driver": "local"},
		"admin": map[string]any{
			"email":    "plain@kanri.local",
			"username": "plainadmin",
			"password": "PlainPassword123!",
		},
	})
	applyReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/system/setup/apply", bytes.NewReader(applyPayload))
	applyReq.Header.Set("Content-Type", "application/json")
	applyReq.Header.Set("Origin", baseURL)
	applyReq.Header.Set("X-Forwarded-Proto", "http")
	applyResp, err := client.Do(applyReq)
	if err != nil || applyResp.StatusCode != http.StatusOK {
		t.Fatalf("setup apply failed: err=%v resp=%v diag=%s", err, applyResp, diag.String())
	}
	var httpCookie *http.Cookie
	for _, c := range applyResp.Cookies() {
		if c.Name == "kanri_session_http" {
			httpCookie = c
		}
	}
	_ = applyResp.Body.Close()
	if httpCookie == nil || httpCookie.Value == "" || httpCookie.Secure || !httpCookie.HttpOnly {
		t.Fatalf("expected non-Secure HttpOnly kanri_session_http cookie from setup apply, got %+v", applyResp.Cookies())
	}

	// 3. GET /api/v1/me succeeds with kanri_session_http on plain HTTP.
	meReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL+"/api/v1/me", nil)
	meReq.Header.Set("X-Forwarded-Proto", "http")
	meReq.AddCookie(httpCookie)
	meResp, err := client.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("expected /api/v1/me=200 with kanri_session_http on HTTP, got err=%v code=%v", err, meResp)
	}
	_ = meResp.Body.Close()

	// 4. HTTPS-forwarded GET /api/v1/me MUST reject kanri_session_http (scheme isolation).
	meHTTPSReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL+"/api/v1/me", nil)
	meHTTPSReq.Header.Set("X-Forwarded-Proto", "https")
	meHTTPSReq.AddCookie(httpCookie)
	meHTTPSResp, err := client.Do(meHTTPSReq)
	if err != nil || meHTTPSResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected /api/v1/me=401 when presenting kanri_session_http on HTTPS, got err=%v code=%v", err, meHTTPSResp)
	}
	_ = meHTTPSResp.Body.Close()

	// 5. Logout clears both kanri_session and kanri_session_http.
	logoutReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/auth/logout", nil)
	logoutReq.Header.Set("Origin", baseURL)
	logoutReq.Header.Set("X-Forwarded-Proto", "http")
	logoutReq.AddCookie(httpCookie)
	logoutResp, err := client.Do(logoutReq)
	if err != nil || logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected logout 204, got err=%v resp=%v", err, logoutResp)
	}
	clearedNames := map[string]bool{}
	for _, c := range logoutResp.Cookies() {
		if c.MaxAge == -1 {
			clearedNames[c.Name] = true
		}
	}
	_ = logoutResp.Body.Close()
	if !clearedNames["kanri_session"] || !clearedNames["kanri_session_http"] {
		t.Fatalf("expected logout to expire both session cookies, got %+v", clearedNames)
	}
}
