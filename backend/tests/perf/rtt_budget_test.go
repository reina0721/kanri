package perf_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type rttTracker struct {
	mu    sync.Mutex
	total atomic.Int64
	byOp  map[string]int64
	byCol map[string]int64
}

func newRTTTracker() *rttTracker {
	return &rttTracker{
		byOp:  map[string]int64{},
		byCol: map[string]int64{},
	}
}

func (r *rttTracker) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total.Store(0)
	clear(r.byOp)
	clear(r.byCol)
}

func (r *rttTracker) Record(op, col string, rtts int64) {
	r.total.Add(rtts)
	r.mu.Lock()
	r.byOp[op] += rtts
	if col != "" {
		r.byCol[col+":"+op] += rtts
	}
	r.mu.Unlock()
}

func (r *rttTracker) Snapshot() (int64, map[string]int64, map[string]int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ops := make(map[string]int64, len(r.byOp))
	for k, v := range r.byOp {
		ops[k] = v
	}
	cols := make(map[string]int64, len(r.byCol))
	for k, v := range r.byCol {
		cols[k] = v
	}
	return r.total.Load(), ops, cols
}

type rttObserver struct {
	tracker *rttTracker
}

func (o *rttObserver) Start(ctx context.Context, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}

func (o *rttObserver) Record(_ context.Context, sample telemetry.Sample) {
	if sample.Signal != "datastore.rtt" {
		return
	}
	rtts, err := strconv.ParseInt(sample.Outcome, 10, 64)
	if err != nil || rtts <= 0 {
		rtts = 1
	}
	col, op, hasSep := strings.Cut(sample.Operation, ":")
	if !hasSep {
		op = sample.Operation
		col = ""
	}
	o.tracker.Record(op, col, rtts)
}

func (o *rttObserver) Active(context.Context, string, int64) {}
func (o *rttObserver) Extract(ctx context.Context, _, _ string) context.Context {
	return ctx
}
func (o *rttObserver) Inject(context.Context, string) string { return "" }

func testCert(t *testing.T) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	priv := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pub) {
		t.Fatal("invalid cert")
	}
	return string(pub), string(priv), roots
}

type perfClient struct {
	t                *testing.T
	baseURL          string
	http             *http.Client
	lastServerTiming string
}

func parseServerTimingRTTs(hdr string) (int64, bool) {
	idx := strings.Index(hdr, "rtts=")
	if idx < 0 {
		return 0, false
	}
	rest := hdr[idx+len("rtts="):]
	end := strings.IndexAny(rest, `";, `)
	if end >= 0 {
		rest = rest[:end]
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func (c *perfClient) mustJSON(want int, method, path string, body any) map[string]any {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.baseURL+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", c.baseURL)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer func() {
		// Response body has been fully drained before closing.
		_ = resp.Body.Close()
	}()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, resp.StatusCode, want, string(data))
	}
	c.lastServerTiming = resp.Header.Get("Server-Timing")
	var out map[string]any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

func startCountingServer(t *testing.T, extraEnv map[string]string) (*perfClient, *rttTracker, func()) {
	t.Helper()
	tracker := newRTTTracker()
	dataDir := t.TempDir()
	blobDir := t.TempDir()
	t.Setenv("KANRI_DATA_DIR", dataDir)

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	// Ephemeral port probe listener is intentionally closed before the server binds the port.
	_ = ln.Close()

	cert, key, roots := testCert(t)
	inputs := map[string]string{
		"SERVER_ENV":                "dev",
		"SERVER_HOST":               addr.IP.String(),
		"SERVER_PORT":               strconv.Itoa(addr.Port),
		"SERVER_TLS_MODE":           "direct",
		"SSL_CERT":                  cert,
		"SSL_KEY":                   key,
		"KANRI_DATA_DIR":            dataDir,
		"OBJECT_STORAGE_LOCAL_ROOT": blobDir,
		"STORAGE_SIGNING_SECRET":    "kanri-perf-test-signing-secret-0123456789abcdef",
		"LOG_LEVEL":                 "error",
	}
	for k, v := range extraEnv {
		inputs[k] = v
	}

	catalog := serverfull.Catalog()
	origNewBindings := catalog.NewBindings
	catalog.NewBindings = func(c *assemble.Catalog) {
		origNewBindings(c)
		obs := &rttObserver{tracker: tracker}
		bindObs := func(s *assemble.Scope) error {
			if err := assemble.Provide[telemetry.Observer](s, "telemetry.observe", 1, obs); err != nil {
				return err
			}
			return assemble.Provide[http.Handler](s, "telemetry.metrics", 1, http.NotFoundHandler())
		}
		delete(c.Loaders, "system.observability.runtime")
		delete(c.Bindings, "system.observability.runtime")
		c.SectionLoaders["system.observability.runtime"] = func(context.Context, config.Section) (assemble.Register, error) {
			return bindObs, nil
		}
		delete(c.Loaders, "system.observability.policy")
		delete(c.SectionLoaders, "system.observability.policy")
		c.Bindings["system.observability.policy"] = func(s *assemble.Scope) error {
			_, err := assemble.Require[telemetry.Observer](s, "telemetry.observe", 1)
			return err
		}
	}

	plan, err := assemble.Build(t.Context(), catalog, func(_ context.Context, keys []string) (map[string]string, error) {
		out := make(map[string]string, len(keys))
		for _, k := range keys {
			if v, ok := inputs[k]; ok {
				out[k] = v
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	httpCli := &http.Client{
		Timeout:   15 * time.Second,
		Jar:       jar,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}},
	}
	stop := func() {
		httpCli.CloseIdleConnections()
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}
	return &perfClient{t: t, baseURL: "https://" + addr.String(), http: httpCli}, tracker, stop
}

func TestRTTBudgets(t *testing.T) {
	t.Chdir(t.TempDir())
	client, tracker, stop := startCountingServer(t, nil)
	defer stop()

	// Seed admin, 5 spaces, folders, and one file.
	client.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/auth/bootstrap", map[string]any{
		"email":    "admin@kanri.local",
		"password": "AdminPassword#2026",
		"username": "sysadmin",
	})

	var firstSpaceID, firstFileID string
	for i := 0; i < 5; i++ {
		sp := client.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces", map[string]any{
			"slug":        fmt.Sprintf("space-%d", i),
			"name":        fmt.Sprintf("Space-%d", i),
			"description": "Perf test space",
		})
		sid := sp["data"].(map[string]any)["spaceId"].(string)
		if i == 0 {
			firstSpaceID = sid
			folder := client.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+sid+"/folders", map[string]any{
				"parentId": "",
				"name":     "Docs",
			})
			fid := folder["data"].(map[string]any)["nodeId"].(string)
			file := client.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+sid+"/files", map[string]any{
				"parentId": fid,
				"name":     "Readme.md",
				"content":  "# Hello\ninitial content\n",
			})
			firstFileID = file["data"].(map[string]any)["nodeId"].(string)
		}
	}

	measure := func(name string, maxRTT int64, fn func()) {
		t.Helper()
		tracker.Reset()
		fn()
		total, ops, cols := tracker.Snapshot()
		t.Logf("[RTT] %-36s total=%3d (budget <= %2d) ops=%v cols=%v", name, total, maxRTT, ops, cols)
		if total > maxRTT {
			t.Errorf("%s exceeded RTT budget: got %d DB RTTs, want <= %d (cols=%v)", name, total, maxRTT, cols)
		}
	}

	// Warm caches (including space lock map) with one call each before measuring warm budgets.
	client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/site/config", nil)
	client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces", nil)
	client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+firstSpaceID+"/tree", nil)
	client.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/spaces/"+firstSpaceID+"/nodes/"+firstFileID+"/content", map[string]any{
		"content":       "# Hello\nwarmup content\n",
		"baseVersionNo": 1,
		"changeNote":    "warmup",
	})

	// Wait briefly for warmup background jobs (preview.render + search.index-node) to drain.
	waitQuiet := func() {
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			tracker.Reset()
			time.Sleep(300 * time.Millisecond)
			if total, _, _ := tracker.Snapshot(); total == 0 {
				return
			}
		}
	}
	waitQuiet()

	measure("GET /api/v1/site/config (warm)", 1, func() {
		client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/site/config", nil)
	})

	measure("GET /api/v1/bootstrap (warm, auth)", 5, func() {
		body := client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/bootstrap", nil)
		data := body["data"].(map[string]any)
		if data["siteConfig"] == nil || data["me"] == nil || data["permissions"] == nil {
			t.Fatalf("bootstrap missing aggregated fields: %+v", data)
		}
	})

	measure("GET /api/v1/admin/dashboard/summary", 15, func() {
		body := client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/admin/dashboard/summary", nil)
		data := body["data"].(map[string]any)
		if data["usersCount"] == nil || data["spacesCount"] == nil || data["storage"] == nil {
			t.Fatalf("dashboard summary missing fields: %+v", data)
		}
	})

	measure("GET /api/v1/spaces (warm, 5 spaces)", 6, func() {
		client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces", nil)
	})

	measure("GET /api/v1/spaces/{id}/tree (warm)", 1, func() {
		client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+firstSpaceID+"/tree", nil)
	})

	// PUT /content enqueues background preview+search jobs that wake the worker immediately via pub/sub;
	// verify the foreground request's exact per-request DB RTTs via Server-Timing (immune to async worker wake),
	// then wait for those async jobs to drain before subsequent isolated measurements.
	tracker.Reset()
	client.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/spaces/"+firstSpaceID+"/nodes/"+firstFileID+"/content", map[string]any{
		"content":       "# Hello\nupdated content\n",
		"baseVersionNo": 2,
		"changeNote":    "perf check",
	})
	putTotal, putOps, putCols := tracker.Snapshot()
	reqRTTs, hasTiming := parseServerTimingRTTs(client.lastServerTiming)
	t.Logf("[RTT] %-36s req=%3d (budget <= %2d) header=%q total_with_async=%d ops=%v cols=%v",
		"PUT /spaces/{id}/nodes/{id}/content", reqRTTs, 12, client.lastServerTiming, putTotal, putOps, putCols)
	if !hasTiming {
		t.Errorf("PUT /spaces/{id}/nodes/{id}/content missing Server-Timing rtts header: %q", client.lastServerTiming)
	} else if reqRTTs > 12 {
		t.Errorf("PUT /spaces/{id}/nodes/{id}/content exceeded request RTT budget: got %d, want <= 12 (cols=%v)", reqRTTs, putCols)
	}
	waitQuiet()

	measure("GET /api/v1/me/activity (warm)", 2, func() {
		client.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/me/activity", nil)
	})

	measure("POST /api/v1/auth/login", 6, func() {
		jar, _ := cookiejar.New(nil)
		loginCli := &perfClient{
			t:       t,
			baseURL: client.baseURL,
			http:    &http.Client{Timeout: 10 * time.Second, Jar: jar, Transport: client.http.Transport},
		}
		loginCli.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"email":    "admin@kanri.local",
			"password": "AdminPassword#2026",
		})
	})

	waitQuiet()

	measure("Idle serverfull (3s window)", 30, func() {
		time.Sleep(3 * time.Second)
	})
}
