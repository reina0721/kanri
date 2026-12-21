package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/mobility"
)

type stubGuard struct{}

func (stubGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, access.Principal{AccountID: "admin-1"})
	}
}
func (stubGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, access.Principal{AccountID: "admin-1"})
	}
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (stubResponder) Created(w http.ResponseWriter, r *http.Request, data any, meta ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
	stubResponder{}.OK(w, r, data, meta...)
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message}})
}
func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type stubManager struct{}

func (stubManager) Snapshot(context.Context) (storage.TopologySnapshot, error) {
	return storage.TopologySnapshot{Version: storage.TopologyVersion}, nil
}
func (stubManager) Drivers() []storage.DriverMeta {
	return []storage.DriverMeta{{Kind: storage.KindDatastore, Driver: "sqlite", DisplayName: "SQLite"}}
}
func (stubManager) ProbeStore(_ context.Context, _ string, _ storage.StoreSpec) storage.ProbeResult {
	return storage.ProbeResult{OK: true, Code: "ok", Message: "reachable"}
}
func (stubManager) UpsertStore(_ context.Context, id string, spec storage.StoreSpec) (storage.RedactedStoreSpec, error) {
	return storage.RedactedStoreSpec{ID: id, Kind: spec.Kind, Driver: spec.Driver}, nil
}
func (stubManager) DeleteStore(context.Context, string) error { return nil }
func (stubManager) PreviewBindings(context.Context, storage.RoleBindings, map[string]storage.DomainBinding) (storage.BindingPreviewResult, error) {
	return storage.BindingPreviewResult{Allowed: true}, nil
}
func (stubManager) ApplyBindings(context.Context, storage.RoleBindings, map[string]storage.DomainBinding) (storage.BindingApplyResult, error) {
	return storage.BindingApplyResult{Applied: true, HotSwapped: true}, nil
}

func TestStorageAdminRoutesAndBearerGate(t *testing.T) {
	h := New(Dependencies{Manager: stubManager{}, Guard: stubGuard{}, Responder: stubResponder{}})

	// GET topology works with session auth.
	rec := httptest.NewRecorder()
	h.GetTopology().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/storage/topology", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET topology status=%d", rec.Code)
	}

	// POST create store without Bearer token must return 401.
	body := bytes.NewBufferString(`{"id":"pg-main","spec":{"kind":"datastore","driver":"postgres"}}`)
	rec = httptest.NewRecorder()
	h.CreateStore().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/storage/stores", body))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer, got %d", rec.Code)
	}

	// POST create store with Bearer token succeeds.
	body = bytes.NewBufferString(`{"id":"pg-main","spec":{"kind":"datastore","driver":"postgres"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/storage/stores", body)
	req.Header.Set("Authorization", "Bearer elevated-tok")
	rec = httptest.NewRecorder()
	h.CreateStore().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMobilityJobDTOCapabilities(t *testing.T) {
	scrub := toMobilityJobDTO(mobility.JobRecord{
		JobID:  "j-scrub",
		Kind:   mobility.KindBlobBitrotScrub,
		Status: mobility.StatusCompleted,
	})
	if scrub.CanRollback || scrub.CanPause || scrub.CanCancel || scrub.CanCutover || scrub.CanResume {
		t.Fatalf("completed scrub should expose all capabilities false, got %+v", scrub)
	}

	roles := storage.RoleBindings{Data: "data-a"}
	awaiting := toMobilityJobDTO(mobility.JobRecord{
		JobID:         "j-mig",
		Kind:          mobility.KindDatastoreOnlineMigrate,
		Status:        mobility.StatusVerifying,
		Progress:      mobility.JobProgress{CurrentPhase: "awaiting_cutover"},
		RollbackRoles: &roles,
	})
	if !awaiting.CanCutover || !awaiting.CanCancel || awaiting.CanRollback || awaiting.CanPause {
		t.Fatalf("awaiting cutover capabilities mismatch: %+v", awaiting)
	}

	completedMig := awaiting
	completedMig = toMobilityJobDTO(mobility.JobRecord{
		JobID:         "j-mig",
		Kind:          mobility.KindDatastoreOnlineMigrate,
		Status:        mobility.StatusCompleted,
		RollbackRoles: &roles,
	})
	if !completedMig.CanRollback || completedMig.CanCutover {
		t.Fatalf("completed online migration capabilities mismatch: %+v", completedMig)
	}
}
