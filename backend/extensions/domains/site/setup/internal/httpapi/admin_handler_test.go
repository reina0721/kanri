package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type fakeAdminGuard struct {
	requireBearer bool
	principal     access.Principal
}

func (g fakeAdminGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.principal)
	}
}

func (g fakeAdminGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.requireBearer && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, g.principal)
	}
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data}) // test responder write
}
func (fakeResponder) Created(w http.ResponseWriter, r *http.Request, data any, meta ...*transport.Meta) {
	fakeResponder{}.OK(w, r, data, meta...)
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message, "params": spec.Params}}) // test responder write
}
func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeInfraStore struct {
	savedCount int
	redacted   setupport.RedactedInfrastructureConfig
}

func (f *fakeInfraStore) Summary(context.Context) (setupport.RuntimeSummary, error) {
	return setupport.RuntimeSummary{Configured: true, Mode: setupport.ModeRunning}, nil
}
func (f *fakeInfraStore) Defaults(context.Context) (setupport.Defaults, error) {
	return setupport.Defaults{DBMode: "embedded", EmbeddedPath: ".data/kanri.embedded.db", DBName: "kanri", CacheMode: "memory", StorageDriver: "local", LocalRoot: ".data/blobs"}, nil
}
func (f *fakeInfraStore) Save(context.Context, setupport.ConfigDocument) error { return nil }
func (f *fakeInfraStore) Rollback(context.Context) error                       { return nil }
func (f *fakeInfraStore) LoadRedacted(context.Context) (setupport.RedactedInfrastructureConfig, error) {
	return f.redacted, nil
}
func (f *fakeInfraStore) ResolveForProbe(_ context.Context, patch setupport.ConfigDocument) (setupport.ConfigDocument, error) {
	return patch, nil
}
func (f *fakeInfraStore) UpdatePreservingSecrets(_ context.Context, _ setupport.ConfigDocument) (setupport.RedactedInfrastructureConfig, error) {
	f.savedCount++
	return f.redacted, nil
}

type fakeDBTester struct{ ok bool }

func (t fakeDBTester) TestDatabase(context.Context, setupport.DatabaseConfig) setupport.ProbeResult {
	return setupport.ProbeResult{OK: t.ok, Code: "probe.db"}
}

type fakeCacheTester struct{ ok bool }

func (t fakeCacheTester) TestCache(context.Context, setupport.CacheConfig) setupport.ProbeResult {
	return setupport.ProbeResult{OK: t.ok, Code: "probe.cache"}
}

type fakeStorageTester struct{ ok bool }

func (t fakeStorageTester) TestStorage(context.Context, setupport.ObjectStorageConfig) setupport.ProbeResult {
	return setupport.ProbeResult{OK: t.ok, Code: "probe.storage"}
}

type fakeAudit struct{ events []audit.Event }

func (a *fakeAudit) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

func TestAdminInfrastructureEndpoints(t *testing.T) {
	store := &fakeInfraStore{
		redacted: setupport.RedactedInfrastructureConfig{
			Version:    1,
			ConfigPath: ".data/config.json",
			Database:   setupport.RedactedDatabaseConfig{Mode: "embedded", Name: "kanri"},
			Cache:      setupport.RedactedCacheConfig{Mode: "memory"},
			ObjectStorage: setupport.RedactedObjectStorageConfig{
				Driver:    "local",
				LocalRoot: ".data/blobs",
			},
		},
	}
	aud := &fakeAudit{}
	h := NewAdmin(AdminDependencies{
		ConfigStore:    store,
		DatabaseTester: fakeDBTester{ok: false},
		CacheTester:    fakeCacheTester{ok: true},
		StorageTester:  fakeStorageTester{ok: true},
		Guard:          fakeAdminGuard{requireBearer: true, principal: access.Principal{AccountID: "0194f000-0000-7000-8000-000000000001"}},
		Responder:      fakeResponder{},
		Audit:          aud,
	})

	// 1. Negative control: Cookie-only (missing Bearer) rejected on PUT.
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/system/infrastructure", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.UpdateInfrastructure().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || store.savedCount != 0 {
		t.Fatalf("expected 401 without Bearer, got %d saved=%d", rec.Code, store.savedCount)
	}

	// 2. Negative control: Failing probe must abort save (422) without persisting config.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/system/infrastructure", strings.NewReader(`{"database":{"mode":"embedded"},"cache":{"mode":"memory"},"objectStorage":{"driver":"local"}}`))
	req.Header.Set("Authorization", "Bearer valid-elevated")
	rec = httptest.NewRecorder()
	h.UpdateInfrastructure().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || store.savedCount != 0 {
		t.Fatalf("expected 422 when probe fails, got %d saved=%d body=%s", rec.Code, store.savedCount, rec.Body.String())
	}

	// 3. Positive case: Passing probes persist atomically, return requiresRestart=true, and audit succeeded.
	h.deps.DatabaseTester = fakeDBTester{ok: true}
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/system/infrastructure", strings.NewReader(`{"database":{"mode":"embedded"},"cache":{"mode":"memory"},"objectStorage":{"driver":"local"}}`))
	req.Header.Set("Authorization", "Bearer valid-elevated")
	rec = httptest.NewRecorder()
	h.UpdateInfrastructure().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || store.savedCount != 1 || !strings.Contains(rec.Body.String(), `"requiresRestart":true`) {
		t.Fatalf("expected 200 with save, got %d saved=%d body=%s", rec.Code, store.savedCount, rec.Body.String())
	}
	if len(aud.events) == 0 || aud.events[len(aud.events)-1].Outcome != audit.Succeeded {
		t.Fatalf("expected succeeded audit event, got %+v", aud.events)
	}
}
