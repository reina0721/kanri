package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/locales"
)

const setupTokenHeader = "X-Kanri-Setup-Token"

type Dependencies struct {
	Coordinator    *setupport.Coordinator
	ConfigStore    setupport.ConfigStore
	DatabaseTester setupport.DatabaseTester
	CacheTester    setupport.CacheTester
	StorageTester  setupport.StorageTester
	TopologyStore  storage.TopologyStore
	DriverCatalog  storage.DriverCatalog
	Responder      transport.Responder
}

type Handler struct {
	deps      Dependencies
	applying  atomic.Bool
	tokenMu   sync.Mutex
	failTimes []time.Time
}

func New(deps Dependencies) *Handler {
	return &Handler{deps: deps}
}

type statusResponse struct {
	Configured         bool                  `json:"configured"`
	Mode               string                `json:"mode"`
	IsLoopbackRequest  bool                  `json:"isLoopbackRequest"`
	RequiresSetupToken bool                  `json:"requiresSetupToken"`
	DBMode             string                `json:"dbMode,omitempty"`
	CacheMode          string                `json:"cacheMode,omitempty"`
	StorageDriver      string                `json:"storageDriver,omitempty"`
	ConfiguredAt       string                `json:"configuredAt,omitempty"`
	StoreCount         int                   `json:"storeCount,omitempty"`
	Roles              *storage.RoleBindings `json:"roles,omitempty"`
	Defaults           *setupport.Defaults   `json:"defaults,omitempty"`
	DefaultTopology    *storage.TopologyDocument `json:"defaultTopology,omitempty"`
}

type probeStoreSetupRequest struct {
	SetupToken string            `json:"setupToken,omitempty"`
	Spec       storage.StoreSpec `json:"spec"`
}

type testDatabaseRequest struct {
	SetupToken string                   `json:"setupToken,omitempty"`
	Database   setupport.DatabaseConfig `json:"database"`
}

type testCacheRequest struct {
	SetupToken string                `json:"setupToken,omitempty"`
	Cache      setupport.CacheConfig `json:"cache"`
}

type testStorageRequest struct {
	SetupToken    string                        `json:"setupToken,omitempty"`
	ObjectStorage setupport.ObjectStorageConfig `json:"objectStorage"`
}

type adminInitPayload struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
	Nickname string `json:"nickname,omitempty"`
}

type applyRequest struct {
	SetupToken    string                        `json:"setupToken,omitempty"`
	Database      setupport.DatabaseConfig      `json:"database"`
	Cache         setupport.CacheConfig         `json:"cache"`
	ObjectStorage setupport.ObjectStorageConfig `json:"objectStorage"`
	Topology      *storage.TopologyDocument     `json:"topology,omitempty"`
	Admin         adminInitPayload              `json:"admin"`
}

type applyResponse struct {
	Applied             bool   `json:"applied"`
	Mode                string `json:"mode"`
	AdminCreated        bool   `json:"adminCreated"`
	AlreadyBootstrapped bool   `json:"alreadyBootstrapped"`
	AccountID           string `json:"accountId,omitempty"`
	UID                 int64  `json:"uid,omitempty"`
	SessionID           string `json:"sessionId,omitempty"`
	ExpiresAt           string `json:"expiresAt,omitempty"`
}

func (h *Handler) UnconfiguredAPIGate() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if h.deps.Coordinator.Mode() != setupport.ModeSetup {
				next.ServeHTTP(w, r)
				return
			}
			if r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			p := r.URL.Path
			if strings.HasPrefix(p, "/api/v1/") && !strings.HasPrefix(p, "/api/v1/system/setup/") {
				w.Header().Set("Cache-Control", "no-store")
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.not_configured", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) Status() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mode := h.deps.Coordinator.Mode()
		loopback := setupport.IsLoopbackRequest(r)
		reqToken := h.deps.Coordinator.RequiresToken(r)

		summary, err := h.deps.ConfigStore.Summary(r.Context())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}

		if mode == setupport.ModeSetup {
			defaults, dErr := h.deps.ConfigStore.Defaults(r.Context())
			var defPtr *setupport.Defaults
			if dErr == nil {
				defPtr = &defaults
			}
			var defTopo *storage.TopologyDocument
			if h.deps.TopologyStore != nil {
				if dt, tErr := h.deps.TopologyStore.DefaultTopology(r.Context()); tErr == nil {
					defTopo = &dt
				}
			}
			h.deps.Responder.OK(w, r, statusResponse{
				Configured:         false,
				Mode:               setupport.ModeSetup,
				IsLoopbackRequest:  loopback,
				RequiresSetupToken: reqToken,
				Defaults:           defPtr,
				DefaultTopology:    defTopo,
			})
			return
		}

		h.deps.Responder.OK(w, r, statusResponse{
			Configured:         true,
			Mode:               setupport.ModeRunning,
			IsLoopbackRequest:  loopback,
			RequiresSetupToken: false,
			DBMode:             summary.DBMode,
			CacheMode:          summary.CacheMode,
			StorageDriver:      summary.StorageDriver,
			ConfiguredAt:       summary.ConfiguredAt,
			StoreCount:         summary.StoreCount,
			Roles:              summary.Roles,
		})
	}
}

func (h *Handler) Drivers() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var items []storage.DriverMeta
		if h.deps.DriverCatalog != nil {
			items = h.deps.DriverCatalog.Drivers()
		}
		h.deps.Responder.OK(w, r, map[string]any{"items": items})
	}
}

func (h *Handler) ProbeStore() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.ensureSetupMode(w, r) {
			return
		}
		var in probeStoreSetupRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.verifyAccessToken(w, r, in.SetupToken) {
			return
		}
		if h.deps.DriverCatalog == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		dataDir := ""
		if h.deps.TopologyStore != nil {
			dataDir, _ = h.deps.TopologyStore.DataDir(r.Context())
		}
		res := h.deps.DriverCatalog.Probe(r.Context(), in.Spec, storage.OpenOptions{DataDir: dataDir})
		h.deps.Responder.OK(w, r, res)
	}
}

func (h *Handler) TestDatabase() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.ensureSetupMode(w, r) {
			return
		}
		var in testDatabaseRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.verifyAccessToken(w, r, in.SetupToken) {
			return
		}
		cfg := h.fillDatabaseDefaults(r, in.Database)
		res := probeDatabase(r.Context(), h.deps.DatabaseTester, h.deps.DriverCatalog, h.deps.TopologyStore, cfg)
		h.deps.Responder.OK(w, r, res)
	}
}

func (h *Handler) TestCache() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.ensureSetupMode(w, r) {
			return
		}
		var in testCacheRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.verifyAccessToken(w, r, in.SetupToken) {
			return
		}
		res := probeCache(r.Context(), h.deps.CacheTester, h.deps.DriverCatalog, h.deps.TopologyStore, normalizeCache(in.Cache))
		h.deps.Responder.OK(w, r, res)
	}
}

func (h *Handler) TestStorage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.ensureSetupMode(w, r) {
			return
		}
		var in testStorageRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.verifyAccessToken(w, r, in.SetupToken) {
			return
		}
		cfg := h.fillStorageDefaults(r, in.ObjectStorage)
		res := probeObjectStorage(r.Context(), h.deps.StorageTester, h.deps.DriverCatalog, h.deps.TopologyStore, cfg)
		h.deps.Responder.OK(w, r, res)
	}
}

func (h *Handler) Apply() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.ensureSetupMode(w, r) {
			return
		}
		var in applyRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		if !h.verifyAccessToken(w, r, in.SetupToken) {
			return
		}

		dbCfg := h.fillDatabaseDefaults(r, in.Database)
		cacheCfg := normalizeCache(in.Cache)
		storageCfg := h.fillStorageDefaults(r, in.ObjectStorage)

		if !validAdminInput(in.Admin) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.invalid_request", nil)
			return
		}

		if !h.applying.CompareAndSwap(false, true) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusConflict, "setup.in_progress", nil)
			return
		}
		defer h.applying.Store(false)

		// Re-check mode inside the single-flight lock to prevent race after cutover.
		if !h.ensureSetupMode(w, r) {
			return
		}

		signingSecret, err := setupport.GenerateSigningSecret()
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
			return
		}

		// When a v2 multi-store Topology document is supplied (or TopologyStore is active),
		// validate & probe all referenced stores and persist <dataDir>/topology.json atomically.
		var savedTopology bool
		var topoDoc *storage.TopologyDocument
		if h.deps.TopologyStore != nil {
			var td storage.TopologyDocument
			if in.Topology != nil {
				td = in.Topology.Clone()
			} else {
				var buildErr error
				td, buildErr = buildTopologyFromSimpleConfigs(r.Context(), h.deps.TopologyStore, dbCfg, cacheCfg, storageCfg)
				if buildErr != nil {
					transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
					return
				}
			}
			td.Version = storage.TopologyVersion
			td.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
			td.SigningSecret = signingSecret
			if err := td.Validate(); err != nil {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.invalid_request", nil)
				return
			}
			if h.deps.DriverCatalog != nil {
				dataDir, _ := h.deps.TopologyStore.DataDir(r.Context())
				for id, spec := range td.Stores {
					pr := h.deps.DriverCatalog.Probe(r.Context(), spec, storage.OpenOptions{DataDir: dataDir, SigningSecret: signingSecret})
					if !pr.OK {
						transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": id, "code": pr.Code})
						return
					}
				}
			}
			if err := h.deps.TopologyStore.Save(r.Context(), td); err != nil {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
				return
			}
			savedTopology = true
			topoDoc = &td
		} else {
			if dbRes := probeDatabase(r.Context(), h.deps.DatabaseTester, h.deps.DriverCatalog, h.deps.TopologyStore, dbCfg); !dbRes.OK {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "database", "code": dbRes.Code})
				return
			}
			if cacheRes := probeCache(r.Context(), h.deps.CacheTester, h.deps.DriverCatalog, h.deps.TopologyStore, cacheCfg); !cacheRes.OK {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "cache", "code": cacheRes.Code})
				return
			}
			if storageRes := probeObjectStorage(r.Context(), h.deps.StorageTester, h.deps.DriverCatalog, h.deps.TopologyStore, storageCfg); !storageRes.OK {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", map[string]any{"target": "objectStorage", "code": storageRes.Code})
				return
			}
		}

		doc := setupport.ConfigDocument{
			Version:       1,
			ConfiguredAt:  time.Now().UTC().Format(time.RFC3339),
			Database:      dbCfg,
			Cache:         cacheCfg,
			ObjectStorage: storageCfg,
			Topology:      topoDoc,
			SigningSecret: signingSecret,
		}

		admin := setupport.AdminInitInput{
			Email:      strings.TrimSpace(in.Admin.Email),
			Username:   strings.TrimSpace(in.Admin.Username),
			Password:   in.Admin.Password,
			Nickname:   strings.TrimSpace(in.Admin.Nickname),
			UserAgent:  r.UserAgent(),
			RemoteAddr: r.RemoteAddr,
			Origin:     r.Header.Get("Origin"),
		}
		if admin.Nickname == "" {
			admin.Nickname = admin.Username
		}

		if !savedTopology {
			if err := h.deps.ConfigStore.Save(r.Context(), doc); err != nil {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
				return
			}
		}

		res, err := h.deps.Coordinator.Apply(r.Context(), doc, admin)
		if err != nil {
			if savedTopology && h.deps.TopologyStore != nil {
				_ = h.deps.TopologyStore.Rollback(context.WithoutCancel(r.Context()))
			} else {
				_ = h.deps.ConfigStore.Rollback(context.WithoutCancel(r.Context()))
			}
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "setup.apply_failed", nil)
			return
		}

		for _, cookie := range res.SetCookies {
			w.Header().Add("Set-Cookie", cookie)
		}
		h.deps.Responder.OK(w, r, applyResponse{
			Applied:             res.Applied,
			Mode:                setupport.ModeRunning,
			AdminCreated:        res.AdminCreated,
			AlreadyBootstrapped: res.AlreadyBootstrapped,
			AccountID:           res.AccountID,
			UID:                 res.UID,
			SessionID:           res.SessionID,
			ExpiresAt:           res.ExpiresAt,
		})
	}
}

func (h *Handler) ensureSetupMode(w http.ResponseWriter, r *http.Request) bool {
	if h.deps.Coordinator.Mode() != setupport.ModeSetup {
		transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusConflict, "setup.already_configured", nil)
		return false
	}
	return true
}

func (h *Handler) verifyAccessToken(w http.ResponseWriter, r *http.Request, bodyToken string) bool {
	if !h.deps.Coordinator.RequiresToken(r) {
		return true
	}
	if h.isTokenRateLimited() {
		transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, "setup.token_rate_limited", nil)
		return false
	}
	candidate := strings.TrimSpace(r.Header.Get(setupTokenHeader))
	if candidate == "" {
		candidate = strings.TrimSpace(bodyToken)
	}
	if !h.deps.Coordinator.ValidateToken(candidate) {
		h.recordTokenFailure()
		transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusForbidden, "setup.token_required", nil)
		return false
	}
	return true
}

func (h *Handler) isTokenRateLimited() bool {
	h.tokenMu.Lock()
	defer h.tokenMu.Unlock()
	cutoff := time.Now().Add(-time.Minute)
	kept := h.failTimes[:0]
	for _, ts := range h.failTimes {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	h.failTimes = kept
	return len(h.failTimes) >= 5
}

func (h *Handler) recordTokenFailure() {
	h.tokenMu.Lock()
	defer h.tokenMu.Unlock()
	h.failTimes = append(h.failTimes, time.Now())
}

func (h *Handler) fillDatabaseDefaults(r *http.Request, cfg setupport.DatabaseConfig) setupport.DatabaseConfig {
	defaults, _ := h.deps.ConfigStore.Defaults(r.Context())
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		cfg.Mode = setupport.DBModeEmbedded
	}
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		cfg.Name = defaults.DBName
	}
	if cfg.Name == "" {
		cfg.Name = "kanri"
	}
	if cfg.Mode == setupport.DBModeEmbedded {
		cfg.EmbeddedPath = strings.TrimSpace(cfg.EmbeddedPath)
		if cfg.EmbeddedPath == "" {
			cfg.EmbeddedPath = defaults.EmbeddedPath
		}
	}
	return cfg
}

func normalizeCache(cfg setupport.CacheConfig) setupport.CacheConfig {
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		cfg.Mode = setupport.CacheModeMemory
	}
	cfg.Addr = strings.TrimSpace(cfg.Addr)
	cfg.KeyPrefix = strings.TrimSpace(cfg.KeyPrefix)
	return cfg
}

func (h *Handler) fillStorageDefaults(r *http.Request, cfg setupport.ObjectStorageConfig) setupport.ObjectStorageConfig {
	defaults, _ := h.deps.ConfigStore.Defaults(r.Context())
	cfg.Driver = strings.ToLower(strings.TrimSpace(cfg.Driver))
	if cfg.Driver == "" {
		cfg.Driver = setupport.StorageDriverLocal
	}
	if cfg.Driver == setupport.StorageDriverLocal {
		cfg.LocalRoot = strings.TrimSpace(cfg.LocalRoot)
		if cfg.LocalRoot == "" {
			cfg.LocalRoot = defaults.LocalRoot
		}
	}
	return cfg
}

func validAdminInput(in adminInitPayload) bool {
	email := strings.TrimSpace(in.Email)
	username := strings.TrimSpace(in.Username)
	if len(email) < 5 || len(email) > 254 || !strings.Contains(email, "@") || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	if len(username) < 2 || len(username) > 64 {
		return false
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return false
	}
	return true
}
