package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/store"
)

type stubRoleLookup struct {
	byAccount map[string][]string
	err       error
}

func (s stubRoleLookup) RoleNamesByAccount(_ context.Context, accountID string) ([]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.byAccount[accountID], nil
}

type stubRegPolicy struct {
	mode string
	err  error
}

func (s stubRegPolicy) GetRegistrationMode(context.Context) (string, error) {
	return s.mode, s.err
}

func TestEvaluateFlagsPopulatesRolesAndEnforcesDenyRolesOverAllowRoles(t *testing.T) {
	st := memstore.New("config")
	svc, err := store.NewService(store.Options{Backend: store.NewDatastoreBackend(memstore.NewRouter(st, nil).For(store.OwnerID))})
	if err != nil {
		t.Fatal(err)
	}
	roles := &stubRoleLookup{
		byAccount: map[string][]string{
			"acc-beta":   {"beta_tester"},
			"acc-denied": {"beta_tester", "restricted"},
			"acc-plain":  {"user"},
		},
	}
	guard := &fakeGuard{
		principal: &access.Principal{AccountID: "acc-admin", UID: 1},
		perms:     map[string]bool{PermFlagsRead: true, PermFlagsWrite: true},
	}
	mux := http.NewServeMux()
	h := Handlers{
		Store:     svc,
		Schemas:   schemas.NewSchemas(),
		Guard:     guard,
		Responder: fakeResponder{},
		Roles:     roles,
	}
	if err := h.Register(&routeMux{mux: mux}); err != nil {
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
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Create flag with rollout=0, allowRoles=["beta_tester"], denyRoles=["restricted"], allowUids=[55].
	rec := do(http.MethodPost, "/api/v1/admin/feature-flags", map[string]any{
		"key":            "beta_ui",
		"description":    "Next generation workspace UI",
		"enabled":        true,
		"rolloutPercent": 0,
		"allowRoles":     []string{"beta_tester"},
		"denyRoles":      []string{"restricted"},
		"allowUids":      []int64{55},
		"variant":        "v3",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create beta_ui failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodPost, "/api/v1/admin/feature-flags", map[string]any{
		"key":         "search_v2",
		"description": "Improved search ranking",
		"enabled":     true,
	}); rec.Code != http.StatusCreated {
		t.Fatalf("create search_v2 failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify ?q= search on GET /api/v1/admin/feature-flags matches key or description.
	rec = do(http.MethodGet, "/api/v1/admin/feature-flags?q=workspace", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search flags failed: %d %s", rec.Code, rec.Body.String())
	}
	var listEnv transport.Envelope[[]flagDTO]
	if err := json.Unmarshal(rec.Body.Bytes(), &listEnv); err != nil {
		t.Fatal(err)
	}
	if len(listEnv.Data) != 1 || listEnv.Data[0].Key != "beta_ui" || len(listEnv.Data[0].DenyRoles) != 1 || listEnv.Data[0].DenyRoles[0] != "restricted" {
		t.Fatalf("unexpected filtered flags: %+v", listEnv.Data)
	}

	// Positive control: authenticated user with role "beta_tester" evaluates enabled=true (reason=allow_role).
	guard.principal = &access.Principal{AccountID: "acc-beta", UID: 10}
	rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=beta_ui", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate beta_tester failed: %d %s", rec.Code, rec.Body.String())
	}
	var evalEnv transport.Envelope[evaluateFlagsPayload]
	if err := json.Unmarshal(rec.Body.Bytes(), &evalEnv); err != nil {
		t.Fatal(err)
	}
	if got := evalEnv.Data.Flags["beta_ui"]; !got.Enabled || got.Reason != "allow_role" || got.Variant != "v3" {
		t.Fatalf("allowRoles bug regression: expected allow_role enabled, got %+v", got)
	}

	// Negative control: user with UID=55 (in allowUids) AND role "beta_tester" (in allowRoles) AND "restricted" (in denyRoles) MUST be denied!
	guard.principal = &access.Principal{AccountID: "acc-denied", UID: 55}
	rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=beta_ui", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate denied role failed: %d %s", rec.Code, rec.Body.String())
	}
	evalEnv = transport.Envelope[evaluateFlagsPayload]{}
	if err := json.Unmarshal(rec.Body.Bytes(), &evalEnv); err != nil {
		t.Fatal(err)
	}
	if got := evalEnv.Data.Flags["beta_ui"]; got.Enabled || got.Reason != "deny_role" {
		t.Fatalf("negative control failed: denyRoles must override allowUids and allowRoles, got %+v", got)
	}

	// Negative control: plain user gets rollout_zero (disabled).
	guard.principal = &access.Principal{AccountID: "acc-plain", UID: 20}
	rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=beta_ui", nil)
	evalEnv = transport.Envelope[evaluateFlagsPayload]{}
	if err := json.Unmarshal(rec.Body.Bytes(), &evalEnv); err != nil {
		t.Fatal(err)
	}
	if got := evalEnv.Data.Flags["beta_ui"]; got.Enabled || got.Reason != "rollout_zero" {
		t.Fatalf("expected rollout_zero for plain user, got %+v", got)
	}

	// Negative control: role lookup outage fails closed with 503.
	roles.err = errors.New("rbac unavailable")
	rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=beta_ui", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on role lookup error, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestExtendedSiteConfigRegistrationModeAndFeatureFlags(t *testing.T) {
	st := memstore.New("config")
	svc, err := store.NewService(store.Options{Backend: store.NewDatastoreBackend(memstore.NewRouter(st, nil).For(store.OwnerID))})
	if err != nil {
		t.Fatal(err)
	}
	reg := testSiteSchemas(t)
	// Also test explicit override keys in library.spaces & security.dlp.
	_ = reg.AddSchema(runtimecfg.SchemaSpec{
		Namespace: "library.spaces",
		Fields:    []runtimecfg.FieldSpec{{Key: "importEnabled", Type: runtimecfg.TypeBool, Default: true}},
	})
	_ = reg.AddSchema(runtimecfg.SchemaSpec{
		Namespace: "security.dlp",
		Fields:    []runtimecfg.FieldSpec{{Key: "sensitivityLabelsEnabled", Type: runtimecfg.TypeBool, Default: true}},
	})

	if _, err := svc.PutNamespace(t.Context(), "security.login", map[string]any{"allowSelfPasswordReset": false}, "admin", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutNamespace(t.Context(), "preview.renderer", map[string]any{"pollTimeoutSeconds": 180, "zipPreviewMaxMb": 75, "csvPreviewMaxRows": 1200}, "admin", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutNamespace(t.Context(), "push.delivery", map[string]any{"vapidPublicKey": "BEl62iUYgUivxIkv69yViEuiBIa", "vapidPrivateKey": "TOP_SECRET_VAPID_PRIVATE"}, "admin", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutNamespace(t.Context(), "sync.clients", map[string]any{"allowMobileOfflineCache": false}, "admin", ""); err != nil {
		t.Fatal(err)
	}

	h := Handlers{
		Store:              svc,
		Schemas:            reg,
		Responder:          fakeResponder{},
		Mail:               testSiteMail{ready: true},
		RegistrationPolicy: stubRegPolicy{mode: "closed"},
	}
	w := httptest.NewRecorder()
	h.getSiteConfig(w, httptest.NewRequest(http.MethodGet, "/api/v1/site/config", nil), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("site config failed: %d %s", w.Code, w.Body.String())
	}
	raw := w.Body.String()
	if strings.Contains(raw, "TOP_SECRET_VAPID_PRIVATE") || strings.Contains(raw, "BEl62iUYgUivxIkv69yViEuiBIa") {
		t.Fatalf("negative control failed: push keys leaked into public site config: %s", raw)
	}
	var env transport.Envelope[siteConfigDTO]
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	cfg := env.Data
	if cfg.Auth.RegistrationMode != "closed" {
		t.Fatalf("expected registrationMode=closed, got %q", cfg.Auth.RegistrationMode)
	}
	if cfg.Auth.AllowPasswordReset {
		t.Fatalf("expected allowPasswordReset=false when allowSelfPasswordReset=false")
	}
	if cfg.Preview.PollTimeoutSeconds != 180 || cfg.Preview.ZipPreviewMaxMB != 75 || cfg.Preview.CSVPreviewMaxRows != 1200 {
		t.Fatalf("unexpected preview projection: %+v", cfg.Preview)
	}
	if !cfg.Features.WebPushConfigured || cfg.Features.MobileOfflineCacheEnabled || !cfg.Features.ImportEnabled || !cfg.Features.SensitivityLabelsEnabled {
		t.Fatalf("unexpected features projection: %+v", cfg.Features)
	}
}
