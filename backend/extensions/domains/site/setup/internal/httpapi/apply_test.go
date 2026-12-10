package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

const validAdmin = `"admin":{"email":"admin@example.org","username":"admin","password":"example-password"}`

func setupHandler(t *testing.T) *Handler {
	t.Helper()
	coord, err := setupport.NewSetupCoordinator(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	return New(Dependencies{Coordinator: coord, ConfigStore: &fakeInfraStore{},
		Responder: fakeResponder{}, DatabaseTester: fakeDBTester{ok: true},
		CacheTester: fakeCacheTester{ok: true}, StorageTester: fakeStorageTester{ok: true}})
}

func applyRequestForTest(t *testing.T, h *Handler, ctx context.Context, fields string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/system/setup/apply", strings.NewReader("{"+validAdmin+fields+"}"))
	req.RemoteAddr = "127.0.0.1:32100"
	rec := httptest.NewRecorder()
	h.Apply().ServeHTTP(rec, req)
	return rec
}

func TestApplyRejectsInvalidBudgetBeforeActivation(t *testing.T) {
	h := setupHandler(t)
	called := false
	h.deps.Coordinator.SetApplyFunc(func(context.Context, setupport.ConfigDocument, setupport.AdminInitInput) (setupport.ApplyResult, error) {
		called = true
		return setupport.ApplyResult{}, nil
	})
	for _, input := range []string{"0", "-1", "9223372036854775807", "1.5", "null", `"30"`, "true"} {
		rec := applyRequestForTest(t, h, t.Context(), `,"timeoutSeconds":`+input)
		readApplyError(t, rec, http.StatusUnprocessableEntity, "setup.invalid_timeout")
		if called {
			t.Fatalf("activated with invalid timeout %s", input)
		}
	}
}

type testTopologyStore struct {
	storage.TopologyStore
	saves, rollbacks int
	rollbackErr      error
	cleanupDeadline  time.Time
}

func (*testTopologyStore) DataDir(context.Context) (string, error) { return "", nil }
func (s *testTopologyStore) Save(ctx context.Context, _ storage.TopologyDocument) error {
	s.saves++
	return ctx.Err()
}
func (s *testTopologyStore) Rollback(ctx context.Context) error {
	s.rollbacks++
	s.cleanupDeadline, _ = ctx.Deadline()
	return errors.Join(ctx.Err(), s.rollbackErr)
}

type testProbeCatalog struct {
	storage.DriverCatalog
	probe func(context.Context, storage.StoreSpec) storage.ProbeResult
}

func (c testProbeCatalog) Probe(ctx context.Context, spec storage.StoreSpec, _ storage.OpenOptions) storage.ProbeResult {
	return c.probe(ctx, spec)
}

const sixStores = `,"topology":{
    "stores":{
        "data":{"kind":"datastore","driver":"pg","label":"data","config":{"dsn":"secret.example"}},
        "config":{"kind":"datastore","driver":"pg","label":"config"},
        "audit":{"kind":"datastore","driver":"pg","label":"audit"},
        "cache":{"kind":"cache","driver":"redis","label":"cache"},
        "blob":{"kind":"blob","driver":"local","label":"blob"},
        "pubsub":{"kind":"pubsub","driver":"memory","label":"pubsub"}
    },
    "roles":{"data":"data","config":"config","audit":"audit","cache":"cache","blob":"blob","pubsub":"pubsub"}
}`

func readApplyError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) transport.ErrorBody {
	t.Helper()
	var env transport.ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || rec.Code != status || env.Error.Code != code {
		t.Fatalf("status=%d body=%s err=%v, want %d %s", rec.Code, rec.Body.String(), err, status, code)
	}
	return env.Error
}

func TestApplySharesOneBudgetAcrossSixStoresAndActivation(t *testing.T) {
	h := setupHandler(t)
	store := &testTopologyStore{}
	h.deps.TopologyStore = store
	started := time.Now()
	var probeDeadline time.Time
	var seen []string
	h.deps.DriverCatalog = testProbeCatalog{probe: func(ctx context.Context, spec storage.StoreSpec) storage.ProbeResult {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("missing probe deadline")
		}
		if len(seen) == 0 {
			probeDeadline = deadline
		} else if !deadline.Equal(probeDeadline) {
			t.Fatal("probes do not share one deadline")
		}
		seen = append(seen, spec.Label)
		return storage.ProbeResult{OK: true}
	}}
	h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, doc setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
		deadline, _ := ctx.Deadline()
		expected, _ := h.deps.Coordinator.TimeoutPolicy().Budget(len(doc.Topology.Stores), nil)
		if !deadline.Equal(probeDeadline) || deadline.Before(started.Add(expected)) || deadline.After(time.Now().Add(expected)) {
			t.Fatal("incorrect activation budget", deadline, expected)
		}
		return setupport.ApplyResult{Applied: true, AdminCreated: true, SessionID: "session", SetCookies: []string{"kanri_session=session; HttpOnly"}}, nil
	})
	rec := applyRequestForTest(t, h, t.Context(), sixStores)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sessionId":"session"`) || len(rec.Result().Cookies()) != 1 || store.saves != 1 || store.rollbacks != 0 || !slices.Equal(seen, []string{"audit", "blob", "cache", "config", "data", "pubsub"}) {
		t.Fatalf("status=%d body=%s probes=%v saves=%d rollbacks=%d", rec.Code, rec.Body.String(), seen, store.saves, store.rollbacks)
	}
}

func TestApplyBudgetsAndProbesSharedDatabaseOnce(t *testing.T) {
	h := setupHandler(t)
	h.deps.TopologyStore = &testTopologyStore{}
	probes := 0
	h.deps.DriverCatalog = testProbeCatalog{probe: func(context.Context, storage.StoreSpec) storage.ProbeResult {
		probes++
		return storage.ProbeResult{OK: true}
	}}
	// Config, data and audit use the same database. Cache, blob and pubsub are separate.
	const shared = `,"topology":{"stores":{
		"db":{"kind":"datastore","driver":"postgres"},"cache":{"kind":"cache","driver":"redis"},
		"blob":{"kind":"blob","driver":"local"},"bus":{"kind":"pubsub","driver":"memory"}},
		"roles":{"data":"db","config":"db","audit":"db","cache":"cache","blob":"blob","pubsub":"bus"}}`
	started := time.Now()
	expected, err := h.deps.Coordinator.TimeoutPolicy().Budget(4, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, _ setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
		end, ok := ctx.Deadline()
		if !ok || end.Before(started.Add(expected)) || end.After(time.Now().Add(expected)) {
			t.Fatalf("shared topology deadline %v, expected a budget of %v", end, expected)
		}
		return setupport.ApplyResult{Applied: true}, nil
	})
	if rec := applyRequestForTest(t, h, t.Context(), shared); rec.Code != http.StatusOK || probes != 4 {
		t.Fatalf("shared topology status %d, probes %d", rec.Code, probes)
	}
}

func TestApplyReportsProbeTimeoutAndStoreBeforeSaving(t *testing.T) {
	h := setupHandler(t)
	store := &testTopologyStore{}
	h.deps.TopologyStore = store
	policy := setupport.TimeoutPolicy{ProbePerStore: time.Millisecond, Startup: time.Millisecond, Finalize: time.Millisecond, MaxTimeout: time.Minute, CleanupGrace: time.Second}
	h.deps.Coordinator.SetTimeoutPolicy(policy)
	// A single shared 8 ms deadline expires while the first store is being probed.
	h.deps.DriverCatalog = testProbeCatalog{probe: func(ctx context.Context, _ storage.StoreSpec) storage.ProbeResult {
		<-ctx.Done()
		return storage.ProbeResult{Code: "probe.error", Message: "secret.example"}
	}}
	var log bytes.Buffer
	h.deps.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	parent, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	rec := applyRequestForTest(t, h, parent, sixStores)
	issue := readApplyError(t, rec, http.StatusGatewayTimeout, "setup.timeout")
	if store.saves != 0 || store.rollbacks != 0 || issue.Params["stage"] != "probe" || issue.Params["target"] != "audit" || issue.Params["timeoutSeconds"] != 0.008 {
		t.Fatal("preflight timeout", issue.Params, store)
	}
	if !strings.Contains(log.String(), `"stage":"probe"`) || strings.Contains(log.String()+rec.Body.String(), "secret.example") {
		t.Fatal("probe diagnostics omitted stage or exposed config")
	}
}

func TestApplyRollsBackUnderSharedDeadlineAfterBootstrapFailure(t *testing.T) {
	for _, tc := range []struct {
		name, code  string
		status      int
		rollbackErr error
		hostErr     error
	}{
		{"expired", "setup.timeout", http.StatusGatewayTimeout, nil, context.DeadlineExceeded},
		{"cleanup failed", "setup.rollback_failed", http.StatusInternalServerError, errors.New("secret.example"), context.DeadlineExceeded},
		{"host rollback failed", "setup.rollback_failed", http.StatusInternalServerError, nil, errors.Join(setupport.ErrRollback, context.DeadlineExceeded)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setupHandler(t)
			store := &testTopologyStore{rollbackErr: tc.rollbackErr}
			h.deps.TopologyStore = store
			h.deps.DriverCatalog = testProbeCatalog{probe: func(context.Context, storage.StoreSpec) storage.ProbeResult { return storage.ProbeResult{OK: true} }}
			var hostCleanupDeadline time.Time
			h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, _ setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
				cleanup, cancel := setupport.CleanupContext(ctx, h.deps.Coordinator.TimeoutPolicy().CleanupGrace)
				defer cancel()
				hostCleanupDeadline, _ = cleanup.Deadline()
				return setupport.ApplyResult{}, &setupport.ActivationError{Stage: "bootstrap", Err: tc.hostErr}
			})
			rec := applyRequestForTest(t, h, t.Context(), sixStores+`,"timeoutSeconds":7`)
			issue := readApplyError(t, rec, tc.status, tc.code)
			if issue.Params["timeoutSeconds"] != float64(7) || issue.Params["stage"] != "bootstrap" || !hostCleanupDeadline.Equal(store.cleanupDeadline) || store.rollbacks != 1 || store.saves != 1 || rec.Header().Get("Set-Cookie") != "" {
				t.Fatal("failed activation", issue, store)
			}
			h.deps.Coordinator.SetApplyFunc(func(context.Context, setupport.ConfigDocument, setupport.AdminInitInput) (setupport.ApplyResult, error) {
				return setupport.ApplyResult{Applied: true}, nil
			})
			retry := applyRequestForTest(t, h, t.Context(), sixStores)
			if tc.code == "setup.rollback_failed" {
				recovery := readApplyError(t, retry, http.StatusServiceUnavailable, "setup.recovery_required")
				if store.saves != 1 || store.rollbacks != 1 || recovery.Params["stage"] != "bootstrap" {
					t.Fatal("unsafe recovery attempt", store, recovery)
				}
			} else if retry.Code != http.StatusOK || store.saves != 2 {
				t.Fatal("clean rollback blocked retry", retry.Code, retry.Body.String(), store)
			}
		})
	}
}

func TestApplyUsesLegacyProbeCountAndStatusPolicy(t *testing.T) {
	h := setupHandler(t)
	policy := h.deps.Coordinator.TimeoutPolicy()
	budget, err := policy.Budget(3, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, _ setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
		end, ok := ctx.Deadline()
		if !ok || end.Before(before.Add(budget)) || end.After(time.Now().Add(budget)) {
			return setupport.ApplyResult{}, fmt.Errorf("unexpected deadline %v", end)
		}
		return setupport.ApplyResult{Applied: true}, nil
	})
	rec := applyRequestForTest(t, h, t.Context(), "")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.Status().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/setup/status", nil))
	var status struct{ Data statusResponse }
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || status.Data.TimeoutPolicy == nil || *status.Data.TimeoutPolicy != policy.Public() {
		t.Fatal(err, rec.Body.String())
	}
}

func TestActivationDeadlineAndConcurrentSubmission(t *testing.T) {
	for _, stage := range []string{"start", "bootstrap"} {
		t.Run(stage, func(t *testing.T) {
			h := setupHandler(t)
			store := &testTopologyStore{}
			h.deps.TopologyStore = store
			h.deps.DriverCatalog = testProbeCatalog{probe: func(context.Context, storage.StoreSpec) storage.ProbeResult { return storage.ProbeResult{OK: true} }}
			entered := make(chan struct{})
			h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, _ setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
				close(entered)
				<-ctx.Done()
				return setupport.ApplyResult{}, &setupport.ActivationError{Stage: stage, Err: ctx.Err()}
			})
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- applyRequestForTest(t, h, parent, sixStores+`,"timeoutSeconds":1`) }()
			select {
			case <-entered:
			case result := <-done:
				t.Fatalf("activation did not start: HTTP %d", result.Code)
			case <-time.After(5 * time.Second):
				t.Fatal("activation did not reach the test barrier")
			}
			readApplyError(t, applyRequestForTest(t, h, t.Context(), sixStores), http.StatusConflict, "setup.in_progress")
			issue := readApplyError(t, <-done, http.StatusGatewayTimeout, "setup.timeout")
			if issue.Params["stage"] != stage || store.saves != 1 || store.rollbacks != 1 {
				t.Fatalf("outcome %+v, saves %d rollbacks %d", issue, store.saves, store.rollbacks)
			}
		})
	}
}

func TestCanceledActivationRollsBackAndAllowsRetry(t *testing.T) {
	h := setupHandler(t)
	store := &testTopologyStore{}
	h.deps.TopologyStore = store
	h.deps.DriverCatalog = testProbeCatalog{probe: func(context.Context, storage.StoreSpec) storage.ProbeResult { return storage.ProbeResult{OK: true} }}
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.deps.Coordinator.SetApplyFunc(func(ctx context.Context, _ setupport.ConfigDocument, _ setupport.AdminInitInput) (setupport.ApplyResult, error) {
		cancel()
		return setupport.ApplyResult{}, &setupport.ActivationError{Stage: "commit", Err: ctx.Err()}
	})
	rec := applyRequestForTest(t, h, parent, sixStores+`,"timeoutSeconds":10`)
	issue := readApplyError(t, rec, http.StatusRequestTimeout, "setup.canceled")
	if issue.Params["stage"] != "commit" || store.rollbacks != 1 || store.cleanupDeadline.IsZero() {
		t.Fatal(issue, store)
	}
	h.deps.Coordinator.SetApplyFunc(func(context.Context, setupport.ConfigDocument, setupport.AdminInitInput) (setupport.ApplyResult, error) {
		return setupport.ApplyResult{Applied: true}, nil
	})
	if retry := applyRequestForTest(t, h, t.Context(), sixStores); retry.Code != http.StatusOK {
		t.Fatal("canceled operation blocked retry", retry.Code, retry.Body.String())
	}
}

type stubCookiePolicy bool

func (s stubCookiePolicy) SecureOnly() bool { return bool(s) }

func TestStatusReportsSessionCookieSecureAndApplyForwardsProto(t *testing.T) {
	h := setupHandler(t)
	h.deps.DriverCatalog = testProbeCatalog{probe: func(context.Context, storage.StoreSpec) storage.ProbeResult { return storage.ProbeResult{OK: true} }}

	// Default (nil Cookies) reports sessionCookieSecure: true.
	recDefault := httptest.NewRecorder()
	h.Status().ServeHTTP(recDefault, httptest.NewRequest(http.MethodGet, "/api/v1/system/setup/status", nil))
	if recDefault.Code != http.StatusOK || !strings.Contains(recDefault.Body.String(), `"sessionCookieSecure":true`) {
		t.Fatalf("expected default sessionCookieSecure=true, got %d %s", recDefault.Code, recDefault.Body.String())
	}

	// Explicit plain-HTTP compatibility reports sessionCookieSecure: false.
	h.deps.Cookies = stubCookiePolicy(false)
	recCompat := httptest.NewRecorder()
	h.Status().ServeHTTP(recCompat, httptest.NewRequest(http.MethodGet, "/api/v1/system/setup/status", nil))
	if recCompat.Code != http.StatusOK || !strings.Contains(recCompat.Body.String(), `"sessionCookieSecure":false`) {
		t.Fatalf("expected compat sessionCookieSecure=false, got %d %s", recCompat.Code, recCompat.Body.String())
	}

	// Apply forwards X-Forwarded-Proto into AdminInitInput.
	h.deps.TopologyStore = &testTopologyStore{}
	var gotProto string
	h.deps.Coordinator.SetApplyFunc(func(_ context.Context, _ setupport.ConfigDocument, admin setupport.AdminInitInput) (setupport.ApplyResult, error) {
		gotProto = admin.ForwardedProto
		return setupport.ApplyResult{Applied: true, AdminCreated: true}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/setup/apply", strings.NewReader(`{"admin":{"email":"admin@example.test","username":"admin","password":"Password123!"}`+sixStores+`}`))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "http")
	recApply := httptest.NewRecorder()
	h.Apply().ServeHTTP(recApply, req)
	if recApply.Code != http.StatusOK || gotProto != "http" {
		t.Fatalf("expected ForwardedProto=http, got code=%d proto=%q body=%s", recApply.Code, gotProto, recApply.Body.String())
	}
}
