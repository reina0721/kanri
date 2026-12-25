package compat_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
)

func extractSessionBearer(headers http.Header) string {
	for _, raw := range headers.Values("Set-Cookie") {
		for _, part := range strings.Split(raw, ";") {
			part = strings.TrimSpace(part)
			if val, ok := strings.CutPrefix(part, "kanri_session="); ok && val != "" {
				return val
			}
		}
	}
	return ""
}

// The setup listener must deliver a successful response after its ordinary 25s socket deadline.
func TestSetupApplyPastOrdinaryWriteDeadlineE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("exercises the real listener write deadline")
	}
	dataDir := t.TempDir()
	baseURL, client, _ := startServerfullForTest(t, dataDir, map[string]string{"KANRI_SETUP_MAX_TIMEOUT": "90s"})
	client.Timeout = 90 * time.Second
	status, env, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/system/setup/status", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("setup status = %d", status)
	}
	topology := env["data"].(map[string]any)["defaultTopology"].(map[string]any)
	configID := topology["roles"].(map[string]any)["config"].(string)
	config := topology["stores"].(map[string]any)[configID].(map[string]any)["config"].(map[string]any)
	config["busyTimeoutMs"] = 60000
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(config["path"].(string))+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(t.Context(), "CREATE TABLE held_until_probe (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	unlocked := make(chan error, 1)
	release := time.AfterFunc(27*time.Second, func() { unlocked <- tx.Rollback() })
	defer release.Stop()
	start := time.Now()
	status, _, headers := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/system/setup/apply", map[string]any{
		"topology": topology,
		"admin":    map[string]string{"email": "slow@example.test", "username": "slowadmin", "password": "SlowStorage123!"},
	}, map[string]string{"Origin": baseURL})
	if status != http.StatusOK || time.Since(start) < 25*time.Second || extractSessionBearer(headers) == "" {
		t.Fatalf("long setup returned HTTP %d after %v; session cookie present = %v", status, time.Since(start), extractSessionBearer(headers) != "")
	}
	if err := <-unlocked; err != nil {
		t.Fatalf("unlock storage: %v", err)
	}
	status, _, _ = doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/me", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("session after setup = %d", status)
	}
}

func TestDisconnectedSetupClientCanRetryE2E(t *testing.T) {
	dataDir := t.TempDir()
	baseURL, client, _ := startServerfullForTest(t, dataDir, nil)
	code, env, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/system/setup/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("setup status = %d", code)
	}
	topology := env["data"].(map[string]any)["defaultTopology"].(map[string]any)
	blocked := maps.Clone(topology)
	stores := maps.Clone(topology["stores"].(map[string]any))
	blocked["stores"] = stores
	id := topology["roles"].(map[string]any)["config"].(string)
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stores[id] = map[string]any{"kind": "datastore", "driver": "postgres", "config": map[string]any{
		"dsn": "postgres://fixture@" + listener.Addr().String() + "/fixture?sslmode=disable",
	}}
	admin := map[string]string{"email": "retry@example.test", "username": "retryadmin", "password": "RetryStorage123!"}
	body, err := json.Marshal(map[string]any{"topology": blocked, "admin": admin})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/system/setup/apply", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	finished := make(chan error, 1)
	go func() {
		resp, err := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		finished <- err
	}()
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("client cancellation = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "topology.json")); !os.IsNotExist(err) {
		t.Fatalf("canceled preflight left a topology: %v", err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		code, env, headers := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/system/setup/apply", map[string]any{
			"topology": topology, "admin": admin,
		}, map[string]string{"Origin": baseURL})
		if code == http.StatusOK && extractSessionBearer(headers) != "" {
			return
		}
		if code != http.StatusConflict || time.Now().After(deadline) {
			t.Fatalf("retry after disconnect = %d %v", code, env["error"])
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func startServerfullForTest(t *testing.T, dataDir string, extraEnv map[string]string) (string, *http.Client, func() error) {
	t.Helper()
	port := freePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	t.Chdir(t.TempDir())
	for _, k := range []string{"DATABASE_URI", "DATABASE_MODE", "DATABASE_NAME", "DATABASE_EMBEDDED_PATH", "KANRI_TOPOLOGY_LOCAL_KEYS", "KANRI_TOPOLOGY_LOCKED"} {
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
	for k, v := range extraEnv {
		t.Setenv(k, v)
	}

	diag := &syncBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serverfull.RunWithDiagnostics(ctx, diag)
	}()

	stopped := false
	stop := func() error {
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
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})

	waitHealthy(t, baseURL, done, diag)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return baseURL, &http.Client{Timeout: 10 * time.Second, Jar: jar}, stop
}

func doJSONReq(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, r)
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
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer func() {
		// Response body already drained below; close error does not invalidate parsed envelope.
		_ = resp.Body.Close()
	}()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out, resp.Header
}

// TestMultiStorePhysicalIsolationAndLiveDomainSwitchE2E exercises the complete
// multi-store lifecycle against the full serverfull release:
//  1. Zero-config boot with v2 isolated 3-SQLite topology (config.db, data.db, audit.db)
//  2. Storage Admin API (/api/v1/admin/storage/*) guarded by Bearer-only elevated auth
//  3. Live store creation + Dry-run Preview (detecting Native ACID -> Split Saga & splitPartners)
//  4. Zero-restart atomic live domain switch (domains.spaces -> dedicated SQLite DB)
//  5. Cross-store compensating Saga creating a space across split spaces + acl stores
//  6. Conflict guard (409) when deleting an in-use store, followed by switch-back & clean delete
//  7. Control-plane isolation proof: wiping business data.db leaves config.db feature flags intact
func TestMultiStorePhysicalIsolationAndLiveDomainSwitchE2E(t *testing.T) {
	dataDir := t.TempDir()
	baseURL, client, stopFirst := startServerfullForTest(t, dataDir, nil)

	// 1. Setup Wizard discovers compiled drivers and default isolated v2 topology.
	code, drvEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/system/setup/drivers", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /setup/drivers = %d %v", code, drvEnv)
	}
	drvItems, _ := drvEnv["data"].(map[string]any)["items"].([]any)
	if len(drvItems) < 8 {
		t.Fatalf("expected >=8 compiled heterogeneous drivers, got %d (%v)", len(drvItems), drvItems)
	}

	code, statusEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/system/setup/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /setup/status = %d %v", code, statusEnv)
	}
	defTopo, ok := statusEnv["data"].(map[string]any)["defaultTopology"].(map[string]any)
	if !ok || defTopo == nil {
		t.Fatalf("expected defaultTopology in setup status, got %v", statusEnv)
	}

	// Apply explicit v2 topology -> hot-switch into Running Mode.
	code, applyEnv, applyHdr := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/system/setup/apply", map[string]any{
		"topology": defTopo,
		"admin": map[string]any{
			"email":    "topo-admin@kanri.local",
			"username": "topoadmin",
			"password": "StrongPassword123!",
			"nickname": "Topology Admin",
		},
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusOK {
		t.Fatalf("POST /setup/apply with topology = %d %v", code, applyEnv)
	}
	bearer := extractSessionBearer(applyHdr)
	if bearer == "" {
		t.Fatalf("expected session cookie token from /setup/apply, got headers=%v", applyHdr)
	}
	bearerHeaders := map[string]string{
		"Authorization": "Bearer " + bearer,
		"Origin":        baseURL,
	}

	// Verify 4 physically isolated SQLite database files exist on disk.
	for _, dbFile := range []string{"config.db", "data.db", "audit.db", "jobs.db", "topology.json"} {
		if _, err := os.Stat(filepath.Join(dataDir, dbFile)); err != nil {
			t.Fatalf("expected isolated storage file %s in %s: %v", dbFile, dataDir, err)
		}
	}

	// 2. Write a control-plane feature flag (lives in config.db) and a business space (lives in data.db).
	code, flagEnv, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/admin/feature-flags", map[string]any{
		"key":         "control_plane_survives_wipe",
		"description": "Stored in config.db",
		"enabled":     true,
	}, bearerHeaders)
	if code != http.StatusCreated {
		t.Fatalf("POST /admin/feature-flags = %d %v", code, flagEnv)
	}

	code, sp1Env, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/spaces", map[string]any{
		"slug":        "default-data-space",
		"name":        "Default Data Space",
		"description": "Lives in data.db",
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusCreated {
		t.Fatalf("POST /spaces (initial) = %d %v", code, sp1Env)
	}

	// 3. Inspect topology & verify Bearer-only protection on mutating /admin/storage/* routes.
	code, topoEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/admin/storage/topology", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /admin/storage/topology = %d %v", code, topoEnv)
	}
	topoData := topoEnv["data"].(map[string]any)
	roles := topoData["roles"].(map[string]any)
	if roles["config"] == roles["data"] || roles["audit"] == roles["data"] {
		t.Fatalf("expected isolated default roles, got %v", roles)
	}

	// Cookie-only mutation must be rejected with 401 auth.bearer_required.
	kbDBPath := filepath.Join(dataDir, "kb_dedicated.db")
	code, cookieDenied, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/admin/storage/stores/probe", map[string]any{
		"spec": map[string]any{"kind": "datastore", "driver": "sqlite", "config": map[string]any{"path": kbDBPath}},
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for cookie-only probe, got %d %v", code, cookieDenied)
	}

	// Probe & create new dedicated SQLite store with Bearer auth.
	code, probeEnv, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/admin/storage/stores/probe", map[string]any{
		"spec": map[string]any{"kind": "datastore", "driver": "sqlite", "config": map[string]any{"path": kbDBPath}},
	}, bearerHeaders)
	if code != http.StatusOK || probeEnv["data"].(map[string]any)["ok"] != true {
		t.Fatalf("POST /admin/storage/stores/probe = %d %v", code, probeEnv)
	}

	code, createStoreEnv, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/admin/storage/stores", map[string]any{
		"id": "sqlite-kb",
		"spec": map[string]any{
			"kind":   "datastore",
			"driver": "sqlite",
			"label":  "Dedicated KB SQLite",
			"config": map[string]any{"path": kbDBPath},
		},
	}, bearerHeaders)
	if code != http.StatusOK {
		t.Fatalf("POST /admin/storage/stores = %d %v", code, createStoreEnv)
	}

	// 4. Dry-run preview switching domains.spaces -> sqlite-kb (splits from domains.acl).
	splitReq := map[string]any{
		"roles": roles,
		"bindings": map[string]any{
			"domains.spaces": map[string]any{"datastore": "sqlite-kb"},
		},
	}
	code, prevEnv, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/admin/storage/bindings/preview", splitReq, bearerHeaders)
	if code != http.StatusOK {
		t.Fatalf("POST /admin/storage/bindings/preview = %d %v", code, prevEnv)
	}
	prevData := prevEnv["data"].(map[string]any)
	if prevData["allowed"] != true || prevData["requiresRestart"] != false {
		t.Fatalf("unexpected preview result: %v", prevData)
	}
	impacts := prevData["impacts"].([]any)
	if len(impacts) != 1 {
		t.Fatalf("expected 1 impact for domains.spaces, got %d (%v)", len(impacts), impacts)
	}
	imp0 := impacts[0].(map[string]any)
	if imp0["ownerId"] != "domains.spaces" || imp0["consistencyBefore"] != "native_acid" || imp0["consistencyAfter"] != "split_saga" {
		t.Fatalf("expected native_acid -> split_saga impact, got %v", imp0)
	}

	// 5. Apply live hot-switch WITHOUT restart!
	code, applyBindEnv, _ := doJSONReq(t, client, http.MethodPut, baseURL+"/api/v1/admin/storage/bindings", splitReq, bearerHeaders)
	if code != http.StatusOK {
		t.Fatalf("PUT /admin/storage/bindings = %d %v", code, applyBindEnv)
	}
	abData := applyBindEnv["data"].(map[string]any)
	if abData["applied"] != true || abData["hotSwapped"] != true || abData["requiresRestart"] != false {
		t.Fatalf("expected live hot-swap, got %v", abData)
	}

	// Old space in data.db is no longer returned because domains.spaces now points to empty sqlite-kb.
	code, listEmptyEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/spaces", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /spaces after split = %d %v", code, listEmptyEnv)
	}
	if items, _ := listEmptyEnv["data"].([]any); len(items) != 0 {
		t.Fatalf("expected 0 spaces on fresh sqlite-kb, got %v", items)
	}

	// Create a new space across SPLIT stores (domains.spaces in kb_dedicated.db, domains.acl in data.db)!
	code, sp2Env, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/spaces", map[string]any{
		"slug":        "dedicated-kb-space",
		"name":        "Dedicated KB Space",
		"description": "Created via split-store Saga",
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusCreated {
		t.Fatalf("POST /spaces across split stores failed: %d %v", code, sp2Env)
	}
	if _, err := os.Stat(kbDBPath); err != nil {
		t.Fatalf("expected kb_dedicated.db file on disk: %v", err)
	}

	code, listSplitEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/spaces", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /spaces on sqlite-kb = %d %v", code, listSplitEnv)
	}
	rawSplit, _ := json.Marshal(listSplitEnv)
	if !strings.Contains(string(rawSplit), "Dedicated KB Space") || strings.Contains(string(rawSplit), "Default Data Space") {
		t.Fatalf("expected only Dedicated KB Space on sqlite-kb, got %s", string(rawSplit))
	}

	// 6. Deleting sqlite-kb while bound must return 409 Conflict.
	code, delBusyEnv, _ := doJSONReq(t, client, http.MethodDelete, baseURL+"/api/v1/admin/storage/stores/sqlite-kb", nil, bearerHeaders)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 deleting bound store, got %d %v", code, delBusyEnv)
	}

	// Switch domains.spaces back to default data-sqlite -> original space returns, then delete sqlite-kb cleanly!
	revertReq := map[string]any{"roles": roles, "bindings": map[string]any{}}
	code, revertEnv, _ := doJSONReq(t, client, http.MethodPut, baseURL+"/api/v1/admin/storage/bindings", revertReq, bearerHeaders)
	if code != http.StatusOK {
		t.Fatalf("PUT /admin/storage/bindings (revert) = %d %v", code, revertEnv)
	}
	code, listBackEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/spaces", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /spaces after revert = %d %v", code, listBackEnv)
	}
	rawBack, _ := json.Marshal(listBackEnv)
	if !strings.Contains(string(rawBack), "Default Data Space") {
		t.Fatalf("expected Default Data Space after reverting to data-sqlite, got %s", string(rawBack))
	}

	code, _, _ = doJSONReq(t, client, http.MethodDelete, baseURL+"/api/v1/admin/storage/stores/sqlite-kb", nil, bearerHeaders)
	if code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting unbound sqlite-kb, got %d", code)
	}

	// 7. Stop server, WIPE business data.db completely, restart -> control-plane config.db survives!
	if err := stopFirst(); err != nil {
		t.Fatalf("stop first server: %v", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(filepath.Join(dataDir, "data.db"+suffix))
	}

	baseURL2, client2, _ := startServerfullForTest(t, dataDir, nil)
	// Bootstrap a brand-new admin in the freshly recreated data.db.
	code, bootEnv, bootHdr := doJSONReq(t, client2, http.MethodPost, baseURL2+"/api/v1/auth/bootstrap", map[string]any{
		"email":    "recovery-admin@kanri.local",
		"username": "recadmin",
		"password": "StrongPassword123!",
		"nickname": "Recovery Admin",
	}, map[string]string{"Origin": baseURL2})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("bootstrap after data.db wipe failed: %d %v", code, bootEnv)
	}
	bearer2 := extractSessionBearer(bootHdr)
	code, flagsAfterWipe, _ := doJSONReq(t, client2, http.MethodGet, baseURL2+"/api/v1/admin/feature-flags", nil, map[string]string{
		"Authorization": "Bearer " + bearer2,
	})
	if code != http.StatusOK {
		t.Fatalf("GET /admin/feature-flags after data.db wipe = %d %v", code, flagsAfterWipe)
	}
	rawFlags, _ := json.Marshal(flagsAfterWipe)
	if !strings.Contains(string(rawFlags), "control_plane_survives_wipe") {
		t.Fatalf("control-plane feature flag in config.db was lost when data.db was wiped: %s", string(rawFlags))
	}
}

func TestMultiStoreLocalKeysEnvLockBlocksConsoleMutationE2E(t *testing.T) {
	dataDir := t.TempDir()
	// First boot & setup normally so topology.json exists.
	baseURL, client, stopFirst := startServerfullForTest(t, dataDir, nil)
	code, statusEnv, _ := doJSONReq(t, client, http.MethodGet, baseURL+"/api/v1/system/setup/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("setup status = %d", code)
	}
	defTopo := statusEnv["data"].(map[string]any)["defaultTopology"]
	code, applyEnv, _ := doJSONReq(t, client, http.MethodPost, baseURL+"/api/v1/system/setup/apply", map[string]any{
		"topology": defTopo,
		"admin": map[string]any{
			"email":    "lock-admin@kanri.local",
			"username": "lockadmin",
			"password": "StrongPassword123!",
		},
	}, map[string]string{"Origin": baseURL})
	if code != http.StatusOK {
		t.Fatalf("setup apply = %d %v", code, applyEnv)
	}
	if err := stopFirst(); err != nil {
		t.Fatal(err)
	}

	// Restart with env localKeys locking roles.data and stores.data-sqlite.
	baseURL2, client2, _ := startServerfullForTest(t, dataDir, map[string]string{
		"KANRI_TOPOLOGY_LOCAL_KEYS": "roles.data,stores.data-sqlite",
	})
	code, loginEnv, loginHdr := doJSONReq(t, client2, http.MethodPost, baseURL2+"/api/v1/auth/login", map[string]any{
		"email":    "lock-admin@kanri.local",
		"password": "StrongPassword123!",
	}, map[string]string{"Origin": baseURL2})
	if code != http.StatusOK {
		t.Fatalf("login = %d %v", code, loginEnv)
	}
	bearer := extractSessionBearer(loginHdr)
	authHeaders := map[string]string{"Authorization": "Bearer " + bearer, "Origin": baseURL2}

	code, topoEnv, _ := doJSONReq(t, client2, http.MethodGet, baseURL2+"/api/v1/admin/storage/topology", nil, authHeaders)
	if code != http.StatusOK {
		t.Fatalf("GET topology = %d %v", code, topoEnv)
	}
	topoData := topoEnv["data"].(map[string]any)
	roleLocks := topoData["roleLocks"].(map[string]any)
	if roleLocks["data"] != true {
		t.Fatalf("expected roles.data locked, got roleLocks=%v", roleLocks)
	}

	// Mutating locked store must fail with 403 Forbidden.
	code, lockedStoreEnv, _ := doJSONReq(t, client2, http.MethodPut, baseURL2+"/api/v1/admin/storage/stores/data-sqlite", map[string]any{
		"spec": map[string]any{"kind": "datastore", "driver": "sqlite", "label": "Tampered", "config": map[string]any{"path": filepath.Join(dataDir, "other.db")}},
	}, authHeaders)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 editing locked store, got %d %v", code, lockedStoreEnv)
	}

	// Previewing a change to locked roles.data must be blocked.
	roles := topoData["roles"].(map[string]any)
	roles["data"] = roles["config"]
	code, prevEnv, _ := doJSONReq(t, client2, http.MethodPost, baseURL2+"/api/v1/admin/storage/bindings/preview", map[string]any{
		"roles":    roles,
		"bindings": map[string]any{},
	}, authHeaders)
	if code != http.StatusOK {
		t.Fatalf("POST preview = %d %v", code, prevEnv)
	}
	if prevEnv["data"].(map[string]any)["allowed"] != false {
		t.Fatalf("expected preview blocked for locked role, got %v", prevEnv)
	}
}
