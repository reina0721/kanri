package httpapi

import (
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/mobility"
)

const (
	PermStorageRead  = "admin.storage.read"
	PermStorageWrite = "admin.storage.write"
)

type Guard interface {
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Dependencies struct {
	Manager   storage.TopologyManager
	Mobility  *mobility.Engine
	Inventory mobility.BlobInventory
	Enqueuer  jobs.Enqueuer
	Clock     clock.Source
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
}

type Handler struct {
	deps Dependencies
}

func New(deps Dependencies) *Handler { return &Handler{deps: deps} }

func (h *Handler) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{ID: "GET /api/v1/admin/storage/topology", Method: http.MethodGet, Path: "/api/v1/admin/storage/topology", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/topology", Permission: PermStorageRead, Handle: h.GetTopology()},
		{ID: "GET /api/v1/admin/storage/drivers", Method: http.MethodGet, Path: "/api/v1/admin/storage/drivers", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/drivers", Permission: PermStorageRead, Handle: h.ListDrivers()},
		{ID: "POST /api/v1/admin/storage/stores/probe", Method: http.MethodPost, Path: "/api/v1/admin/storage/stores/probe", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/stores/probe", Permission: PermStorageWrite, Handle: h.ProbeStore()},
		{ID: "POST /api/v1/admin/storage/stores", Method: http.MethodPost, Path: "/api/v1/admin/storage/stores", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/stores", Permission: PermStorageWrite, Handle: h.CreateStore()},
		{ID: "PUT /api/v1/admin/storage/stores/{storeId}", Method: http.MethodPut, Path: "/api/v1/admin/storage/stores/{storeId}", OperationOwner: "storageadmin", OperationName: "PUT /api/v1/admin/storage/stores/{storeId}", Permission: PermStorageWrite, Handle: h.UpsertStore()},
		{ID: "DELETE /api/v1/admin/storage/stores/{storeId}", Method: http.MethodDelete, Path: "/api/v1/admin/storage/stores/{storeId}", OperationOwner: "storageadmin", OperationName: "DELETE /api/v1/admin/storage/stores/{storeId}", Permission: PermStorageWrite, Handle: h.DeleteStore()},
		{ID: "POST /api/v1/admin/storage/bindings/preview", Method: http.MethodPost, Path: "/api/v1/admin/storage/bindings/preview", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/bindings/preview", Permission: PermStorageWrite, Handle: h.PreviewBindings()},
		{ID: "PUT /api/v1/admin/storage/bindings", Method: http.MethodPut, Path: "/api/v1/admin/storage/bindings", OperationOwner: "storageadmin", OperationName: "PUT /api/v1/admin/storage/bindings", Permission: PermStorageWrite, Handle: h.ApplyBindings()},
		{ID: "GET /api/v1/admin/storage/stores/{storeId}/telemetry", Method: http.MethodGet, Path: "/api/v1/admin/storage/stores/{storeId}/telemetry", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/stores/{storeId}/telemetry", Permission: PermStorageRead, Handle: h.GetStoreTelemetry()},
		{ID: "POST /api/v1/admin/storage/stores/{storeId}/inventory-scan", Method: http.MethodPost, Path: "/api/v1/admin/storage/stores/{storeId}/inventory-scan", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/stores/{storeId}/inventory-scan", Permission: PermStorageWrite, Handle: h.TriggerInventoryScan()},
		{ID: "POST /api/v1/admin/storage/stores/{storeId}/cleanup-orphans", Method: http.MethodPost, Path: "/api/v1/admin/storage/stores/{storeId}/cleanup-orphans", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/stores/{storeId}/cleanup-orphans", Permission: PermStorageWrite, Handle: h.CleanupStoreOrphans()},
		{ID: "GET /api/v1/admin/storage/blob-groups", Method: http.MethodGet, Path: "/api/v1/admin/storage/blob-groups", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/blob-groups", Permission: PermStorageRead, Handle: h.ListBlobGroups()},
		{ID: "PUT /api/v1/admin/storage/blob-groups/{groupId}", Method: http.MethodPut, Path: "/api/v1/admin/storage/blob-groups/{groupId}", OperationOwner: "storageadmin", OperationName: "PUT /api/v1/admin/storage/blob-groups/{groupId}", Permission: PermStorageWrite, Handle: h.UpsertBlobGroup()},
		{ID: "DELETE /api/v1/admin/storage/blob-groups/{groupId}", Method: http.MethodDelete, Path: "/api/v1/admin/storage/blob-groups/{groupId}", OperationOwner: "storageadmin", OperationName: "DELETE /api/v1/admin/storage/blob-groups/{groupId}", Permission: PermStorageWrite, Handle: h.DeleteBlobGroup()},
		{ID: "GET /api/v1/admin/storage/datastore-groups", Method: http.MethodGet, Path: "/api/v1/admin/storage/datastore-groups", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/datastore-groups", Permission: PermStorageRead, Handle: h.ListDatastoreGroups()},
		{ID: "PUT /api/v1/admin/storage/datastore-groups/{groupId}", Method: http.MethodPut, Path: "/api/v1/admin/storage/datastore-groups/{groupId}", OperationOwner: "storageadmin", OperationName: "PUT /api/v1/admin/storage/datastore-groups/{groupId}", Permission: PermStorageWrite, Handle: h.UpsertDatastoreGroup()},
		{ID: "DELETE /api/v1/admin/storage/datastore-groups/{groupId}", Method: http.MethodDelete, Path: "/api/v1/admin/storage/datastore-groups/{groupId}", OperationOwner: "storageadmin", OperationName: "DELETE /api/v1/admin/storage/datastore-groups/{groupId}", Permission: PermStorageWrite, Handle: h.DeleteDatastoreGroup()},
		{ID: "POST /api/v1/admin/storage/datastore-groups/{groupId}/promote-standby", Method: http.MethodPost, Path: "/api/v1/admin/storage/datastore-groups/{groupId}/promote-standby", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/datastore-groups/{groupId}/promote-standby", Permission: PermStorageWrite, Handle: h.PromoteDatastoreStandby()},
		{ID: "POST /api/v1/admin/storage/mobility/preview", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/preview", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/preview", Permission: PermStorageWrite, Handle: h.PreviewMobility()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs", Permission: PermStorageWrite, Handle: h.CreateMobilityJob()},
		{ID: "GET /api/v1/admin/storage/mobility/jobs", Method: http.MethodGet, Path: "/api/v1/admin/storage/mobility/jobs", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/mobility/jobs", Permission: PermStorageRead, Handle: h.ListMobilityJobs()},
		{ID: "GET /api/v1/admin/storage/mobility/jobs/{jobId}", Method: http.MethodGet, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}", OperationOwner: "storageadmin", OperationName: "GET /api/v1/admin/storage/mobility/jobs/{jobId}", Permission: PermStorageRead, Handle: h.GetMobilityJob()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/pause", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}/pause", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/pause", Permission: PermStorageWrite, Handle: h.PauseMobilityJob()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/resume", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}/resume", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/resume", Permission: PermStorageWrite, Handle: h.ResumeMobilityJob()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/cancel", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}/cancel", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/cancel", Permission: PermStorageWrite, Handle: h.CancelMobilityJob()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/cutover", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}/cutover", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/cutover", Permission: PermStorageWrite, Handle: h.CutoverMobilityJob()},
		{ID: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/rollback", Method: http.MethodPost, Path: "/api/v1/admin/storage/mobility/jobs/{jobId}/rollback", OperationOwner: "storageadmin", OperationName: "POST /api/v1/admin/storage/mobility/jobs/{jobId}/rollback", Permission: PermStorageWrite, Handle: h.RollbackMobilityJob()},
	} {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) GetTopology() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		snap, err := h.deps.Manager.Snapshot(r.Context())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		h.deps.Responder.OK(w, r, snap)
	})
}

func (h *Handler) ListDrivers() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		h.deps.Responder.OK(w, r, map[string]any{"items": h.deps.Manager.Drivers()})
	})
}

type probeStoreRequest struct {
	StoreID string            `json:"storeId,omitempty"`
	Spec    storage.StoreSpec `json:"spec"`
}

func (h *Handler) ProbeStore() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in probeStoreRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		res := h.deps.Manager.ProbeStore(r.Context(), strings.TrimSpace(in.StoreID), in.Spec)
		h.deps.Responder.OK(w, r, res)
	})
}

type createStoreRequest struct {
	ID   string            `json:"id"`
	Spec storage.StoreSpec `json:"spec"`
}

func (h *Handler) CreateStore() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in createStoreRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		h.doUpsertStore(w, r, p, strings.TrimSpace(in.ID), in.Spec)
	})
}

type upsertStoreRequest struct {
	Spec storage.StoreSpec `json:"spec"`
}

func (h *Handler) UpsertStore() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		storeID := strings.TrimSpace(r.PathValue("storeId"))
		var in upsertStoreRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		h.doUpsertStore(w, r, p, storeID, in.Spec)
	})
}

func (h *Handler) doUpsertStore(w http.ResponseWriter, r *http.Request, p access.Principal, storeID string, spec storage.StoreSpec) {
	if !storage.ValidStoreID(storeID) {
		transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
		return
	}
	ev := audit.Event{
		Action:  audit.Define("storage.store.upsert"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("storage_store", storeID),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

	out, err := h.deps.Manager.UpsertStore(r.Context(), storeID, spec)
	if err != nil {
		ev.Outcome = audit.WriteFailure(err)
		status, code := classifyStoreError(err)
		transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
		return
	}
	ev.Outcome = audit.Succeeded
	h.deps.Responder.OK(w, r, out)
}

func (h *Handler) DeleteStore() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		storeID := strings.TrimSpace(r.PathValue("storeId"))
		if !storage.ValidStoreID(storeID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.store.delete"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_store", storeID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		if err := h.deps.Manager.DeleteStore(r.Context(), storeID); err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		w.WriteHeader(http.StatusNoContent)
	})
}

type bindingsRequest struct {
	Roles    storage.RoleBindings             `json:"roles"`
	Bindings map[string]storage.DomainBinding `json:"bindings"`
}

func (h *Handler) PreviewBindings() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in bindingsRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		res, err := h.deps.Manager.PreviewBindings(r.Context(), in.Roles, in.Bindings)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.binding_blocked", nil)
			return
		}
		h.deps.Responder.OK(w, r, res)
	})
}

func (h *Handler) ApplyBindings() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in bindingsRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.bindings.apply"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_topology", "bindings"),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		res, err := h.deps.Manager.ApplyBindings(r.Context(), in.Roles, in.Bindings)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, res)
	})
}

func classifyStoreError(err error) (int, string) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "invalid store id"):
		return http.StatusUnprocessableEntity, "storageadmin.invalid_store_id"
	case strings.Contains(msg, "unknown driver"):
		return http.StatusUnprocessableEntity, "storageadmin.unknown_driver"
	case strings.Contains(msg, "store not found"):
		return http.StatusNotFound, "storageadmin.store_not_found"
	case strings.Contains(msg, "currently bound"):
		return http.StatusConflict, "storageadmin.store_in_use"
	case strings.Contains(msg, "locked by localKeys"):
		return http.StatusForbidden, "storageadmin.key_locked"
	case strings.Contains(msg, "probe failed"):
		return http.StatusUnprocessableEntity, "storageadmin.probe_failed"
	case strings.Contains(msg, "binding change blocked"):
		return http.StatusUnprocessableEntity, "storageadmin.binding_blocked"
	default:
		return http.StatusInternalServerError, "storageadmin.apply_failed"
	}
}
