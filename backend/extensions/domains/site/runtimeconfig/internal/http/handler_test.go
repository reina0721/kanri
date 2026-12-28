package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/store"
)

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:    spec.Code,
			Message: spec.Message,
			Params:  spec.Params,
			Details: spec.Details,
		},
	})
}

func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeGuard struct {
	principal *access.Principal
	perms     map[string]bool
}

func (g *fakeGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.principal)
	}
}

func (g *fakeGuard) RequirePermission(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.principal == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !g.perms[perm] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, *g.principal)
	}
}

func (g *fakeGuard) RequireBearerOnly(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequirePermission(perm, next)
}

type auditRecorder struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *auditRecorder) Record(_ context.Context, ev audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, ev)
	return nil
}

type testMemBackend struct {
	mu          sync.Mutex
	namespaces  map[string]api.NamespaceRecord
	nsRevisions map[string][]api.NamespaceRevision
	flags       map[string]api.FeatureFlag
}

func newTestMemBackend() *testMemBackend {
	return &testMemBackend{
		namespaces:  map[string]api.NamespaceRecord{},
		nsRevisions: map[string][]api.NamespaceRevision{},
		flags:       map[string]api.FeatureFlag{},
	}
}

func (m *testMemBackend) GetNamespaces(_ context.Context, namespaces []string) (api.NamespaceSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(api.NamespaceSnapshot)
	for _, namespace := range namespaces {
		if rec, ok := m.namespaces[namespace]; ok {
			out[namespace] = rec
		}
	}
	return out, nil
}

func (m *testMemBackend) GetNamespace(_ context.Context, ns string) (api.NamespaceRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.namespaces[ns]
	return r, ok, nil
}
func (m *testMemBackend) SaveNamespace(_ context.Context, rec api.NamespaceRecord, rev api.NamespaceRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.namespaces[rec.Namespace] = rec
	m.nsRevisions[rev.Namespace] = append([]api.NamespaceRevision{rev}, m.nsRevisions[rev.Namespace]...)
	return nil
}
func (m *testMemBackend) GetNamespaceRevision(_ context.Context, ns string, v int64) (api.NamespaceRevision, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.nsRevisions[ns] {
		if r.Version == v {
			return r, true, nil
		}
	}
	return api.NamespaceRevision{}, false, nil
}
func (m *testMemBackend) ListNamespaceRevisions(_ context.Context, ns string, page, pageSize int) ([]api.NamespaceRevision, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.nsRevisions[ns]
	start := min((page-1)*pageSize, len(all))
	end := min(start+pageSize, len(all))
	return slices.Clone(all[start:end]), int64(len(all)), nil
}
func (m *testMemBackend) ListFlags(_ context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := make([]api.FeatureFlag, 0, len(m.flags))
	for _, f := range m.flags {
		all = append(all, f)
	}
	slices.SortFunc(all, func(a, b api.FeatureFlag) int { return strings.Compare(a.Key, b.Key) })
	start := min((page-1)*pageSize, len(all))
	end := min(start+pageSize, len(all))
	return all[start:end], int64(len(all)), nil
}
func (m *testMemBackend) GetFlag(_ context.Context, key string) (api.FeatureFlag, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flags[key]
	return f, ok, nil
}
func (m *testMemBackend) InsertFlag(_ context.Context, flag api.FeatureFlag, _ api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[flag.Key]; exists {
		return api.ErrAlreadyExists
	}
	m.flags[flag.Key] = flag
	return nil
}
func (m *testMemBackend) SaveFlag(_ context.Context, flag api.FeatureFlag, _ api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[flag.Key]; !exists {
		return api.ErrNotFound
	}
	m.flags[flag.Key] = flag
	return nil
}
func (m *testMemBackend) DeleteFlag(_ context.Context, key string, _ api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[key]; !exists {
		return api.ErrNotFound
	}
	delete(m.flags, key)
	return nil
}

type routeMux struct {
	mux   *http.ServeMux
	count int
}

func (r *routeMux) AddRoute(rt transport.Route) error {
	r.count++
	r.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestLocalesCatalogValid(t *testing.T) {
	keys, err := locales.Catalog().Validate()
	if err != nil {
		t.Fatalf("locale catalog invalid: %v", err)
	}
	if len(keys) == 0 {
		t.Fatal("expected non-empty locale keys")
	}
}

func TestHandlersRBACValidationLifecycleAndAudit(t *testing.T) {
	svc, err := store.NewService(store.Options{Backend: newTestMemBackend()})
	if err != nil {
		t.Fatal(err)
	}
	guard := &fakeGuard{
		principal: &access.Principal{AccountID: "admin-uuid-1", UID: 100},
		perms: map[string]bool{
			PermConfigRead:  true,
			PermConfigWrite: true,
			PermFlagsRead:   true,
			PermFlagsWrite:  true,
		},
	}
	aud := &auditRecorder{}
	rm := &routeMux{mux: http.NewServeMux()}
	if err := (Handlers{
		Store:     svc,
		Schemas:   schemas.NewSchemas(),
		Guard:     guard,
		Responder: fakeResponder{},
		Audit:     aud,
	}).Register(rm); err != nil {
		t.Fatal(err)
	}
	if rm.count != 13 {
		t.Fatalf("expected 13 routes registered, got %d", rm.count)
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
		rm.mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. RBAC rejection when permission is revoked.
	guard.perms[PermConfigWrite] = false
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/security.headers", map[string]any{"values": map[string]any{"enabled": false}}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without write permission, got %d", rec.Code)
	}
	guard.perms[PermConfigWrite] = true

	// 2. List schemas includes security.headers default.
	rec := do(http.MethodGet, "/api/v1/admin/runtime-config/schemas", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"security.headers"`) {
		t.Fatalf("expected security.headers schema, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Invalid enum rejected with 422.
	rec = do(http.MethodPut, "/api/v1/admin/runtime-config/security.headers", map[string]any{
		"values": map[string]any{"frameOptions": "ALLOW-FROM-BAD"},
	})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "runtimeconfig.invalid_values") {
		t.Fatalf("expected 422 invalid_values, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Valid PUT creates revision 1, second PUT creates revision 2, rollback restores revision 1.
	if rec = do(http.MethodPut, "/api/v1/admin/runtime-config/security.headers", map[string]any{
		"values":     map[string]any{"enabled": true, "frameOptions": "DENY"},
		"changeNote": "v1",
	}); rec.Code != http.StatusOK {
		t.Fatalf("put v1 failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodPut, "/api/v1/admin/runtime-config/security.headers", map[string]any{
		"values":     map[string]any{"enabled": true, "frameOptions": "SAMEORIGIN"},
		"changeNote": "v2",
	}); rec.Code != http.StatusOK {
		t.Fatalf("put v2 failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodPost, "/api/v1/admin/runtime-config/security.headers/rollback", map[string]any{
		"targetVersion": 1,
		"changeNote":    "back to v1",
	}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"DENY"`) {
		t.Fatalf("rollback failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodGet, "/api/v1/admin/runtime-config/security.headers/revisions", nil); rec.Code != http.StatusOK {
		t.Fatalf("list revisions failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Feature flag CRUD + kill-switch + batch evaluation.
	if rec = do(http.MethodPost, "/api/v1/admin/feature-flags", map[string]any{
		"key":            "live_danmaku",
		"enabled":        true,
		"rolloutPercent": 100,
		"variant":        "ws",
	}); rec.Code != http.StatusCreated {
		t.Fatalf("create flag failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodPost, "/api/v1/admin/feature-flags", map[string]any{
		"key": "live_danmaku",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 duplicate flag, got %d", rec.Code)
	}
	if rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=live_danmaku,missing_flag", nil); rec.Code != http.StatusOK {
		t.Fatalf("evaluate failed: %d %s", rec.Code, rec.Body.String())
	}
	var evalResp transport.Envelope[evaluateFlagsPayload]
	if err := json.Unmarshal(rec.Body.Bytes(), &evalResp); err != nil {
		t.Fatal(err)
	}
	if !evalResp.Data.Flags["live_danmaku"].Enabled || evalResp.Data.Flags["missing_flag"].Reason != "not_found" {
		t.Fatalf("unexpected evaluate result: %+v", evalResp.Data.Flags)
	}

	// Activate kill switch -> evaluate immediately returns disabled & killSwitched=true.
	if rec = do(http.MethodPost, "/api/v1/admin/feature-flags/live_danmaku/kill-switch", map[string]any{
		"active": true,
		"reason": "incident",
	}); rec.Code != http.StatusOK {
		t.Fatalf("kill-switch failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys=live_danmaku", nil)
	evalResp = transport.Envelope[evaluateFlagsPayload]{}
	if err := json.Unmarshal(rec.Body.Bytes(), &evalResp); err != nil {
		t.Fatal(err)
	}
	if evalResp.Data.Flags["live_danmaku"].Enabled || !evalResp.Data.Flags["live_danmaku"].KillSwitched {
		t.Fatalf("expected kill-switched flag, got %+v", evalResp.Data.Flags["live_danmaku"])
	}

	// Patch + List + Delete.
	rollout := 50
	if rec = do(http.MethodPatch, "/api/v1/admin/feature-flags/live_danmaku", map[string]any{
		"rolloutPercent": rollout,
	}); rec.Code != http.StatusOK {
		t.Fatalf("patch failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodGet, "/api/v1/admin/feature-flags", nil); rec.Code != http.StatusOK {
		t.Fatalf("list flags failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodDelete, "/api/v1/admin/feature-flags/live_danmaku", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify audit trail captured all 6 mutating audit action types.
	seenActions := map[string]bool{}
	for _, ev := range aud.events {
		seenActions[ev.Action.String()] = true
	}
	for _, want := range []string{
		"runtimeconfig.namespace.update",
		"runtimeconfig.namespace.rollback",
		"runtimeconfig.flag.create",
		"runtimeconfig.flag.update",
		"runtimeconfig.flag.delete",
		"runtimeconfig.flag.kill_switch",
	} {
		if !seenActions[want] {
			t.Errorf("missing expected audit action %q (got %v)", want, seenActions)
		}
	}

	// Verify >50 keys rejected on evaluate.
	many := make([]string, 51)
	for i := range many {
		many[i] = "k" + time.Duration(i).String()
	}
	if rec = do(http.MethodGet, "/api/v1/feature-flags/evaluate?keys="+strings.Join(many, ","), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 too_many_keys, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestSitePortalAndPublicSiteConfigProjection(t *testing.T) {
	mem := newTestMemBackend()
	svc, err := store.NewService(store.Options{Backend: mem})
	if err != nil {
		t.Fatal(err)
	}
	guard := &fakeGuard{
		principal: &access.Principal{AccountID: "acc-admin", UID: 1},
		perms: map[string]bool{
			PermConfigRead:  true,
			PermConfigWrite: true,
		},
	}
	mux := http.NewServeMux()
	h := Handlers{
		Store:     svc,
		Schemas:   testSiteSchemas(t),
		Guard:     guard,
		Responder: fakeResponder{},
	}
	if err := h.Register(&routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Update site.portal and mail.delivery (with sensitive password) and security.login.
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/site.portal", map[string]any{
		"values": map[string]any{
			"uploadConcurrency":   5,
			"allowPublicShares":   false,
			"realtimeAutoRefresh": true,
			"directoryShowEmail":  false,
			"consoleUrl":          "https://console.kanri.internal",
		},
		"changeNote": "configure portal",
	}); rec.Code != http.StatusOK {
		t.Fatalf("put site.portal failed: %d %s", rec.Code, rec.Body.String())
	}

	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/mail.delivery", map[string]any{
		"values": map[string]any{
			"enabled":  true,
			"host":     "smtp.internal",
			"password": "SUPER_SECRET_SMTP_PASSWORD",
		},
		"changeNote": "configure smtp",
	}); rec.Code != http.StatusOK {
		t.Fatalf("put mail.delivery failed: %d %s", rec.Code, rec.Body.String())
	}

	// Public caller reads /api/v1/site/config.
	guard.principal = nil
	rec := do(http.MethodGet, "/api/v1/site/config", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get site config failed: %d %s", rec.Code, rec.Body.String())
	}
	rawBody := rec.Body.String()
	if strings.Contains(rawBody, "SUPER_SECRET_SMTP_PASSWORD") || strings.Contains(rawBody, "smtp.internal") {
		t.Fatalf("negative control failed: sensitive mail config leaked in public site config: %s", rawBody)
	}
	var env transport.Envelope[siteConfigDTO]
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Portal.UploadConcurrency != 5 || env.Data.Portal.AllowPublicShares || !env.Data.Portal.RealtimeAutoRefresh || env.Data.Portal.DirectoryShowEmail {
		t.Fatalf("unexpected portal projection: %+v", env.Data.Portal)
	}
	if env.Data.Portal.ConsoleURL != "https://console.kanri.internal" {
		t.Fatalf("expected consoleUrl, got %q", env.Data.Portal.ConsoleURL)
	}
	if env.Data.Storage.GlobalMaxFileBytes <= 0 || env.Data.Auth.PasswordMinLength <= 0 {
		t.Fatalf("expected non-zero default projections, got %+v", env.Data)
	}
	if env.Data.Portal.UploadHashConcurrency != 4 || env.Data.Portal.UploadMaxTransientRetries != 3 {
		t.Fatalf("expected default upload hash/retry projections (4, 3), got (%d, %d)", env.Data.Portal.UploadHashConcurrency, env.Data.Portal.UploadMaxTransientRetries)
	}
	wantSuites := []string{"doc", "sheet", "bitable", "form", "whiteboard", "mindnote"}
	wantModules := []string{"quick_launch", "spaces", "bookmarks", "recent", "reviews", "activity"}
	if !slices.Equal(env.Data.Portal.WorkspaceEnabledSuites, wantSuites) ||
		!slices.Equal(env.Data.Portal.WorkspaceDefaultHomeModules, wantModules) ||
		!env.Data.Portal.WorkspaceZeroModalCreation ||
		env.Data.Portal.WorkspaceDefaultDocWidth != "reading" ||
		!env.Data.Portal.WorkspaceSidePeekEnabled ||
		!env.Data.Portal.WorkspaceAutoCollapseTreeOnFocusRoutes ||
		env.Data.Portal.WorkspaceTabStripMode != "hidden" ||
		env.Data.Portal.EditorConflictPolicy != "auto_merge_clean" ||
		env.Data.Portal.EditorAutoSaveDebounceMs != 1500 ||
		env.Data.Portal.EditorAutoSaveMaxWaitMs != 10000 ||
		env.Data.Portal.EditorMaxTransientSaveRetries != 2 {
		t.Fatalf("unexpected default workspace/editor portal projection: %+v", env.Data.Portal)
	}

	// Admin updates the workspace experience policies and verifies hot-reloaded projection.
	guard.principal = &access.Principal{AccountID: "acc-admin", UID: 1}
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/site.portal", map[string]any{
		"values": map[string]any{
			"workspaceDefaultDocWidth": "invalid_width",
		},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid workspaceDefaultDocWidth, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/site.portal", map[string]any{
		"values": map[string]any{
			"workspaceTabStripMode": "invalid_mode",
		},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid workspaceTabStripMode, got %d %s", rec.Code, rec.Body.String())
	}
	for _, invalid := range []map[string]any{
		{"editorConflictPolicy": "force_overwrite"},
		{"editorAutoSaveDebounceMs": 200},
		{"editorAutoSaveDebounceMs": 12000},
		{"editorAutoSaveMaxWaitMs": 1500},
		{"editorAutoSaveMaxWaitMs": 90000},
		{"editorMaxTransientSaveRetries": -1},
		{"editorMaxTransientSaveRetries": 6},
	} {
		if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/site.portal", map[string]any{
			"values": invalid,
		}); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for invalid editor sync policy %+v, got %d %s", invalid, rec.Code, rec.Body.String())
		}
	}
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/site.portal", map[string]any{
		"values": map[string]any{
			"workspaceEnabledSuites":                 []string{"doc", "bitable"},
			"workspaceDefaultHomeModules":            []string{"recent", "spaces"},
			"workspaceZeroModalCreation":             false,
			"workspaceDefaultDocWidth":               "full",
			"workspaceSidePeekEnabled":               false,
			"workspaceAutoCollapseTreeOnFocusRoutes": false,
			"workspaceTabStripMode":                  "compact",
			"editorConflictPolicy":                   "prompt_always",
			"editorAutoSaveDebounceMs":               2500,
			"editorAutoSaveMaxWaitMs":                30000,
			"editorMaxTransientSaveRetries":          4,
		},
		"changeNote": "configure workspace and editor sync policies",
	}); rec.Code != http.StatusOK {
		t.Fatalf("put workspace/editor policies failed: %d %s", rec.Code, rec.Body.String())
	}
	guard.principal = nil
	rec = do(http.MethodGet, "/api/v1/site/config", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get site config after workspace update failed: %d %s", rec.Code, rec.Body.String())
	}
	var updatedEnv transport.Envelope[siteConfigDTO]
	if err := json.Unmarshal(rec.Body.Bytes(), &updatedEnv); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(updatedEnv.Data.Portal.WorkspaceEnabledSuites, []string{"doc", "bitable"}) ||
		!slices.Equal(updatedEnv.Data.Portal.WorkspaceDefaultHomeModules, []string{"recent", "spaces"}) ||
		updatedEnv.Data.Portal.WorkspaceZeroModalCreation ||
		updatedEnv.Data.Portal.WorkspaceDefaultDocWidth != "full" ||
		updatedEnv.Data.Portal.WorkspaceSidePeekEnabled ||
		updatedEnv.Data.Portal.WorkspaceAutoCollapseTreeOnFocusRoutes ||
		updatedEnv.Data.Portal.WorkspaceTabStripMode != "compact" ||
		updatedEnv.Data.Portal.EditorConflictPolicy != "prompt_always" ||
		updatedEnv.Data.Portal.EditorAutoSaveDebounceMs != 2500 ||
		updatedEnv.Data.Portal.EditorAutoSaveMaxWaitMs != 30000 ||
		updatedEnv.Data.Portal.EditorMaxTransientSaveRetries != 4 {
		t.Fatalf("unexpected updated workspace/editor portal projection: %+v", updatedEnv.Data.Portal)
	}
}

func TestDelegatedDomainAdminPermissionsAndNewSiteConfigProjections(t *testing.T) {
	mem := newTestMemBackend()
	svc, err := store.NewService(store.Options{Backend: mem})
	if err != nil {
		t.Fatal(err)
	}
	reg := testSiteSchemas(t)
	// Add security.login password-change fields & delegated domain namespaces.
	for _, spec := range []runtimecfg.SchemaSpec{
		{
			Namespace: "ai.assistant",
			Owner:     "domains.ai",
			Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: false, HotReload: true}},
		},
		{
			Namespace: "collab.feedback",
			Owner:     "domains.feedback",
			Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
		},
	} {
		if err := reg.AddSchema(spec); err != nil {
			t.Fatal(err)
		}
	}

	// DLP admin lacks global admin.runtimeconfig.read/write, only holds admin.dlp.read/write.
	guard := &fakeGuard{
		principal: &access.Principal{AccountID: "dlp-admin", UID: 42},
		perms: map[string]bool{
			"admin.dlp.read":  true,
			"admin.dlp.write": true,
		},
	}
	mux := http.NewServeMux()
	h := Handlers{
		Store:     svc,
		Schemas:   reg,
		Guard:     guard,
		Responder: fakeResponder{},
	}
	if err := h.Register(&routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Delegated admin CAN read and write security.dlp + view revisions + rollback.
	if rec := do(http.MethodGet, "/api/v1/admin/runtime-config/security.dlp", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected delegated admin.dlp.read to read security.dlp, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/security.dlp", map[string]any{
		"values": map[string]any{"stepUpTtlMinutes": 30},
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected delegated admin.dlp.write to update security.dlp, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/admin/runtime-config/security.dlp/revisions", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected delegated admin.dlp.read to list security.dlp revisions, got %d", rec.Code)
	}

	// 2. Delegated DLP admin CANNOT access unrelated namespaces (ai.assistant or security.headers).
	if rec := do(http.MethodGet, "/api/v1/admin/runtime-config/ai.assistant", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DLP admin reading ai.assistant, got %d", rec.Code)
	}
	if rec := do(http.MethodPut, "/api/v1/admin/runtime-config/ai.assistant", map[string]any{"values": map[string]any{"enabled": true}}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DLP admin writing ai.assistant, got %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/admin/runtime-config/security.headers", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DLP admin reading security.headers, got %d", rec.Code)
	}

	// 3. Global admin.runtimeconfig.read/write remains superset across all namespaces.
	guard.perms = map[string]bool{PermConfigRead: true, PermConfigWrite: true}
	if rec := do(http.MethodGet, "/api/v1/admin/runtime-config/ai.assistant", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected global runtimeconfig.read to access ai.assistant, got %d", rec.Code)
	}

	// 4. Verify all 4 new projected fields in GET /api/v1/site/config.
	reg2 := schemas.NewSchemas()
	if err := reg2.AddSchema(runtimecfg.SchemaSpec{
		Namespace: "security.login",
		Owner:     "domains.accounts",
		Fields: []runtimecfg.FieldSpec{
			{Key: "requireEmailVerificationOnPasswordChange", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "requireMfaOnPasswordChange", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	mem.namespaces["security.login"] = api.NamespaceRecord{
		Namespace: "security.login",
		Version:   1,
		Values: map[string]any{
			"requireEmailVerificationOnPasswordChange": true,
			"requireMfaOnPasswordChange":               true,
		},
	}
	mem.namespaces["site.portal"] = api.NamespaceRecord{
		Namespace: "site.portal",
		Version:   1,
		Values: map[string]any{
			"uploadHashConcurrency":     7,
			"uploadMaxTransientRetries": 1,
		},
	}
	h2 := Handlers{Store: svc, Schemas: reg2, Guard: guard, Responder: fakeResponder{}}
	w := httptest.NewRecorder()
	h2.getSiteConfig(w, httptest.NewRequest(http.MethodGet, "/api/v1/site/config", nil), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("getSiteConfig: %d %s", w.Code, w.Body.String())
	}
	var env transport.Envelope[siteConfigDTO]
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Data.Auth.RequireEmailVerificationOnPasswordChange || !env.Data.Auth.RequireMfaOnPasswordChange {
		t.Fatalf("expected auth password-change policies projected true, got %+v", env.Data.Auth)
	}
	if env.Data.Portal.UploadHashConcurrency != 7 || env.Data.Portal.UploadMaxTransientRetries != 1 {
		t.Fatalf("expected portal upload hash=7 retries=1, got %+v", env.Data.Portal)
	}
}
