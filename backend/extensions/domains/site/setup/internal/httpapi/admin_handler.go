package httpapi

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/locales"
)

const (
	PermInfraRead  = "admin.runtimeconfig.read"
	PermInfraWrite = "admin.runtimeconfig.write"
)

type AdminGuard interface {
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type AdminDependencies struct {
	ConfigStore    setupport.ConfigStore
	DatabaseTester setupport.DatabaseTester
	CacheTester    setupport.CacheTester
	StorageTester  setupport.StorageTester
	TopologyStore  storage.TopologyStore
	DriverCatalog  storage.DriverCatalog
	Guard          AdminGuard
	Responder      transport.Responder
	Audit          audit.Recorder
}

type AdminHandler struct {
	deps     AdminDependencies
	updating atomic.Bool
}

func NewAdmin(deps AdminDependencies) *AdminHandler {
	return &AdminHandler{deps: deps}
}

type updateInfraRequest struct {
	Database      setupport.DatabaseConfig      `json:"database"`
	Cache         setupport.CacheConfig         `json:"cache"`
	ObjectStorage setupport.ObjectStorageConfig `json:"objectStorage"`
}

type updateInfraResponse struct {
	Saved           bool                                     `json:"saved"`
	RequiresRestart bool                                     `json:"requiresRestart"`
	Config          setupport.RedactedInfrastructureConfig   `json:"config"`
}

func (h *AdminHandler) infraStore() (setupport.InfrastructureConfigStore, bool) {
	store, ok := h.deps.ConfigStore.(setupport.InfrastructureConfigStore)
	return store, ok
}

func (h *AdminHandler) GetInfrastructure() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermInfraRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		store, ok := h.infraStore()
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		cfg, err := store.LoadRedacted(r.Context())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		h.deps.Responder.OK(w, r, cfg)
	})
}

func (h *AdminHandler) TestDatabase() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermInfraWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in testDatabaseRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		cfg := fillDBDefaults(r.Context(), h.deps.ConfigStore, in.Database)
		if store, ok := h.infraStore(); ok {
			if resolved, err := store.ResolveForProbe(r.Context(), setupport.ConfigDocument{Database: cfg}); err == nil {
				cfg = resolved.Database
			}
		}
		res := probeDatabase(r.Context(), h.deps.DatabaseTester, h.deps.DriverCatalog, h.deps.TopologyStore, cfg)
		h.deps.Responder.OK(w, r, res)
	})
}

func (h *AdminHandler) TestCache() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermInfraWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in testCacheRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		cfg := normalizeCache(in.Cache)
		if store, ok := h.infraStore(); ok {
			if resolved, err := store.ResolveForProbe(r.Context(), setupport.ConfigDocument{Cache: cfg}); err == nil {
				cfg = resolved.Cache
			}
		}
		res := probeCache(r.Context(), h.deps.CacheTester, h.deps.DriverCatalog, h.deps.TopologyStore, cfg)
		h.deps.Responder.OK(w, r, res)
	})
}

func (h *AdminHandler) TestStorage() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermInfraWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var in testStorageRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		cfg := fillStorageDefaultsCtx(r.Context(), h.deps.ConfigStore, in.ObjectStorage)
		if store, ok := h.infraStore(); ok {
			if resolved, err := store.ResolveForProbe(r.Context(), setupport.ConfigDocument{ObjectStorage: cfg}); err == nil {
				cfg = resolved.ObjectStorage
			}
		}
		res := probeObjectStorage(r.Context(), h.deps.StorageTester, h.deps.DriverCatalog, h.deps.TopologyStore, cfg)
		h.deps.Responder.OK(w, r, res)
	})
}

func (h *AdminHandler) UpdateInfrastructure() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermInfraWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		store, ok := h.infraStore()
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		var in updateInfraRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.updating.CompareAndSwap(false, true) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusConflict, "setup.in_progress", nil)
			return
		}
		defer h.updating.Store(false)

		patch := setupport.ConfigDocument{
			Version:       1,
			Database:      fillDBDefaults(r.Context(), h.deps.ConfigStore, in.Database),
			Cache:         normalizeCache(in.Cache),
			ObjectStorage: fillStorageDefaultsCtx(r.Context(), h.deps.ConfigStore, in.ObjectStorage),
		}
		effective, err := store.ResolveForProbe(r.Context(), patch)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}

		ev := audit.Event{
			Action:  audit.Define("setup.infrastructure.update"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("system", "infrastructure"),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		if dbRes := probeDatabase(r.Context(), h.deps.DatabaseTester, h.deps.DriverCatalog, h.deps.TopologyStore, effective.Database); !dbRes.OK {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "database", "code": dbRes.Code})
			return
		}
		if cacheRes := probeCache(r.Context(), h.deps.CacheTester, h.deps.DriverCatalog, h.deps.TopologyStore, effective.Cache); !cacheRes.OK {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "cache", "code": cacheRes.Code})
			return
		}
		if storageRes := probeObjectStorage(r.Context(), h.deps.StorageTester, h.deps.DriverCatalog, h.deps.TopologyStore, effective.ObjectStorage); !storageRes.OK {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "storage", "code": storageRes.Code})
			return
		}

		redacted, err := store.UpdatePreservingSecrets(r.Context(), patch)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, updateInfraResponse{
			Saved:           true,
			RequiresRestart: true,
			Config:          redacted,
		})
	})
}

func fillDBDefaults(ctx context.Context, store setupport.ConfigStore, cfg setupport.DatabaseConfig) setupport.DatabaseConfig {
	tmp := &Handler{deps: Dependencies{ConfigStore: store}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil) // synthetic context carrier for shared default filler
	return tmp.fillDatabaseDefaults(req, cfg)
}

func fillStorageDefaultsCtx(ctx context.Context, store setupport.ConfigStore, cfg setupport.ObjectStorageConfig) setupport.ObjectStorageConfig {
	tmp := &Handler{deps: Dependencies{ConfigStore: store}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil) // synthetic context carrier for shared default filler
	return tmp.fillStorageDefaults(req, cfg)
}
