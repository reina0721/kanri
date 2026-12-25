package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/store"
)

type testRuntimeCfg struct {
	raw string
}

func (c testRuntimeCfg) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	if namespace != cfgpkg.Namespace || c.raw == "" {
		return nil, 0, false, nil
	}
	return []byte(c.raw), 1, true, nil
}

type allowAllACL struct{}

func (allowAllACL) Evaluate(_ context.Context, _ store.ACLEvaluateInput) (store.ACLDecision, error) {
	return store.ACLDecision{Capabilities: []string{"browse", "edit"}}, nil
}

func TestLocalesCatalogParityAndNoRetiredCollabKeys(t *testing.T) {
	localesDir := filepath.Join("..", "locales")
	keys, err := expression.ValidateCatalog("locks", os.DirFS(localesDir))
	if err != nil {
		t.Fatalf("ValidateCatalog(locks) failed: %v", err)
	}
	slices.Sort(keys)
	want := []string{
		"locks.conflict",
		"locks.disabled",
		"locks.forbidden",
		"locks.invalid_input",
		"locks.not_found",
		"locks.rate_limited",
		"locks.unavailable",
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("locks locale keys = %v, want %v", keys, want)
	}
}

func TestMapErrActiveCheckoutLockErrors(t *testing.T) {
	h := Handlers{Responder: testResponder{}}
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"invalid input", api.ErrInvalidInput, http.StatusUnprocessableEntity, "locks.invalid_input"},
		{"not found", api.ErrNotFound, http.StatusNotFound, "locks.not_found"},
		{"forbidden", api.ErrForbidden, http.StatusForbidden, "locks.forbidden"},
		{"conflict", api.ErrLockConflict, http.StatusConflict, "locks.conflict"},
		{"disabled", api.ErrDisabled, http.StatusForbidden, "locks.disabled"},
		{"unknown", errors.New("boom"), http.StatusServiceUnavailable, "locks.unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp1/nodes/n1/lock", nil)
			h.mapErr(w, r, tc.err)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", w.Code, tc.wantStatus, w.Body.String())
			}
			var body transport.ErrorEnvelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", body.Error.Code, tc.wantCode)
			}
		})
	}
}

func TestSpaceLockHTTPLifecycleAndDisabledPolicy(t *testing.T) {
	db := memstore.New("space-locks-http")
	for _, spec := range store.Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	clk := &adminTestClock{now: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)}
	cfg := &testRuntimeCfg{raw: `{"locksEnabled":true,"defaultLockTtlMinutes":30,"maxLockTtlMinutes":120}`}
	meta := adminTestMeta{
		spaces: map[string]string{"sp1": "Engineering"},
		nodes:  map[string]string{"sp1:n1": "design.psd"},
	}
	handle := memstore.NewRouter(db, nil).For(store.OwnerID)
	st := store.New(store.Deps{
		Handle:     handle,
		ACL:        allowAllACL{},
		Metadata:   meta,
		RuntimeCfg: cfg,
		Clock:      clk,
	})
	guard := &permGuard{}
	rec := &routeRecorder{mux: http.NewServeMux()}
	if err := (Handlers{
		Store:     st,
		Guard:     guard,
		Responder: testResponder{},
		Clock:     clk,
	}).Register(rec); err != nil {
		t.Fatal(err)
	}

	// Initially unlocked.
	guard.setPerms("alice")
	w := httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp1/nodes/n1/lock", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"locked":false`) {
		t.Fatalf("initial GET lock = %d %s", w.Code, w.Body.String())
	}

	// Alice acquires exclusive checkout lock.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp1/nodes/n1/lock", strings.NewReader(`{"kind":"exclusive","reason":"editing PSD","ttlMinutes":45}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("POST lock = %d %s", w.Code, w.Body.String())
	}

	// List space locks shows Alice's lock.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp1/locks", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"holderId":"alice"`) {
		t.Fatalf("GET space locks = %d %s", w.Code, w.Body.String())
	}

	// Bob hits 409 locks.conflict on acquire, renew, and non-forced release.
	guard.setPerms("bob")
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp1/nodes/n1/lock", strings.NewReader(`{"kind":"exclusive"}`)),
		httptest.NewRequest(http.MethodPatch, "/api/v1/spaces/sp1/nodes/n1/lock", strings.NewReader(`{"ttlMinutes":30}`)),
		httptest.NewRequest(http.MethodDelete, "/api/v1/spaces/sp1/nodes/n1/lock", nil),
	} {
		w = httptest.NewRecorder()
		rec.mux.ServeHTTP(w, req)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"locks.conflict"`) {
			t.Fatalf("%s as bob = %d %s, want 409 locks.conflict", req.Method, w.Code, w.Body.String())
		}
	}

	// Alice renews and then releases the lock.
	guard.setPerms("alice")
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/api/v1/spaces/sp1/nodes/n1/lock", strings.NewReader(`{"ttlMinutes":60}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH lock as alice = %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/spaces/sp1/nodes/n1/lock", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE lock as alice = %d %s", w.Code, w.Body.String())
	}

	// Disabling locksEnabled via runtime config rejects acquire with 403 locks.disabled.
	cfg.raw = `{"locksEnabled":false}`
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp1/nodes/n1/lock", strings.NewReader(`{"kind":"exclusive"}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"locks.disabled"`) {
		t.Fatalf("POST lock when disabled = %d %s, want 403 locks.disabled", w.Code, w.Body.String())
	}
}
