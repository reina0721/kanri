package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/locales"
)

const setupTokenHeader = "X-Kanri-Setup-Token"

type BootstrapGuard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
}

type SessionCookiePolicy interface {
	SecureOnly() bool
}

type SiteConfigProvider interface {
	BuildSiteConfig(ctx context.Context) (any, error)
}

type BootstrapStatusChecker interface {
	BootstrapStatus(ctx context.Context) (bool, error)
}

type MeProvider interface {
	BuildMePayload(ctx context.Context, accountID string) (any, error)
}

type PermissionsProvider interface {
	BuildMyPermissions(ctx context.Context, accountID string) (any, error)
}

type Dependencies struct {
	Logger          *slog.Logger
	Coordinator     *setupport.Coordinator
	ConfigStore     setupport.ConfigStore
	DatabaseTester  setupport.DatabaseTester
	CacheTester     setupport.CacheTester
	StorageTester   setupport.StorageTester
	TopologyStore   storage.TopologyStore
	DriverCatalog   storage.DriverCatalog
	Responder       transport.Responder
	Guard           BootstrapGuard
	Cookies         SessionCookiePolicy
	SiteConfig      SiteConfigProvider
	BootstrapStatus BootstrapStatusChecker
	ProfilesMe      MeProvider
	Permissions     PermissionsProvider
}

type Handler struct {
	deps          Dependencies
	applying      atomic.Bool
	recoveryStage string // Accessed only by the handler holding applying.
	tokenMu       sync.Mutex
	failTimes     []time.Time
}

func New(deps Dependencies) *Handler {
	return &Handler{deps: deps}
}

type statusResponse struct {
	TimeoutPolicy      *setupport.PublicTimeoutPolicy `json:"timeoutPolicy,omitempty"`
	Configured         bool                           `json:"configured"`
	Mode               string                         `json:"mode"`
	IsLoopbackRequest   bool                           `json:"isLoopbackRequest"`
	RequiresSetupToken  bool                           `json:"requiresSetupToken"`
	SessionCookieSecure bool                           `json:"sessionCookieSecure"`
	DBMode              string                         `json:"dbMode,omitempty"`
	CacheMode          string                         `json:"cacheMode,omitempty"`
	StorageDriver      string                         `json:"storageDriver,omitempty"`
	ConfiguredAt       string                         `json:"configuredAt,omitempty"`
	StoreCount         int                            `json:"storeCount,omitempty"`
	Roles              *storage.RoleBindings          `json:"roles,omitempty"`
	Defaults           *setupport.Defaults            `json:"defaults,omitempty"`
	DefaultTopology    *storage.TopologyDocument      `json:"defaultTopology,omitempty"`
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
	TimeoutSeconds json.RawMessage               `json:"timeoutSeconds,omitempty"`
	SetupToken     string                        `json:"setupToken,omitempty"`
	Database       setupport.DatabaseConfig      `json:"database"`
	Cache          setupport.CacheConfig         `json:"cache"`
	ObjectStorage  setupport.ObjectStorageConfig `json:"objectStorage"`
	Topology       *storage.TopologyDocument     `json:"topology,omitempty"`
	Admin          adminInitPayload              `json:"admin"`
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
			if strings.HasPrefix(p, "/api/v1/") && !strings.HasPrefix(p, "/api/v1/system/setup/") && p != "/api/v1/bootstrap" {
				w.Header().Set("Cache-Control", "no-store")
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.not_configured", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) buildStatus(r *http.Request) (statusResponse, error) {
	mode := h.deps.Coordinator.Mode()
	loopback := setupport.IsLoopbackRequest(r)
	reqToken := h.deps.Coordinator.RequiresToken(r)

	summary, err := h.deps.ConfigStore.Summary(r.Context())
	if err != nil {
		return statusResponse{}, err
	}

	sessionCookieSecure := true
	if h.deps.Cookies != nil {
		sessionCookieSecure = h.deps.Cookies.SecureOnly()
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
		policy := h.deps.Coordinator.TimeoutPolicy().Public()
		return statusResponse{
			TimeoutPolicy:       &policy,
			Configured:          false,
			Mode:                setupport.ModeSetup,
			IsLoopbackRequest:   loopback,
			RequiresSetupToken:  reqToken,
			SessionCookieSecure: sessionCookieSecure,
			Defaults:            defPtr,
			DefaultTopology:     defTopo,
		}, nil
	}

	return statusResponse{
		Configured:          true,
		Mode:                setupport.ModeRunning,
		IsLoopbackRequest:   loopback,
		RequiresSetupToken:  false,
		SessionCookieSecure: sessionCookieSecure,
		DBMode:              summary.DBMode,
		CacheMode:           summary.CacheMode,
		StorageDriver:       summary.StorageDriver,
		ConfiguredAt:        summary.ConfiguredAt,
		StoreCount:          summary.StoreCount,
		Roles:               summary.Roles,
	}, nil
}

type bootstrapSessionDTO struct {
	Authenticated bool   `json:"authenticated"`
	AccountID     string `json:"accountId,omitempty"`
	UID           *int64 `json:"uid,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	AuthMethod    string `json:"authMethod,omitempty"`
}

type bootstrapResponse struct {
	Setup        statusResponse      `json:"setup"`
	Bootstrapped bool                `json:"bootstrapped"`
	SiteConfig   any                 `json:"siteConfig"`
	Session      bootstrapSessionDTO `json:"session"`
	Me           any                 `json:"me"`
	Permissions  any                 `json:"permissions"`
}

// Bootstrap serves the single-flight BFF startup snapshot combining setup status,
// public site config, session status, and (when signed in) profile/settings and permissions.
func (h *Handler) Bootstrap() http.HandlerFunc {
	serve := func(w http.ResponseWriter, r *http.Request, principal *access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		setupResp, err := h.buildStatus(r)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		resp := bootstrapResponse{
			Setup:   setupResp,
			Session: bootstrapSessionDTO{Authenticated: false},
		}
		if !setupResp.Configured {
			h.deps.Responder.OK(w, r, resp)
			return
		}

		ctx := r.Context()
		var wg sync.WaitGroup
		var meErr, permsErr, bootErr error
		if h.deps.SiteConfig != nil {
			wg.Go(func() {
				if cfg, cfgErr := h.deps.SiteConfig.BuildSiteConfig(ctx); cfgErr == nil {
					resp.SiteConfig = cfg
				}
			})
		}

		if principal != nil {
			uid := principal.UID
			resp.Bootstrapped = true
			resp.Session = bootstrapSessionDTO{
				Authenticated: true,
				AccountID:     principal.AccountID,
				UID:           &uid,
				SessionID:     principal.SessionID,
				AuthMethod:    string(principal.AuthMethod),
			}
			if h.deps.ProfilesMe != nil {
				wg.Go(func() {
					var me any
					me, meErr = h.deps.ProfilesMe.BuildMePayload(ctx, principal.AccountID)
					if meErr == nil {
						resp.Me = me
					}
				})
			}
			if h.deps.Permissions != nil {
				wg.Go(func() {
					var perms any
					perms, permsErr = h.deps.Permissions.BuildMyPermissions(ctx, principal.AccountID)
					if permsErr == nil {
						resp.Permissions = perms
					}
				})
			}
		} else if h.deps.BootstrapStatus != nil {
			wg.Go(func() {
				var ok bool
				ok, bootErr = h.deps.BootstrapStatus.BootstrapStatus(ctx)
				if bootErr == nil {
					resp.Bootstrapped = ok
				}
			})
		} else {
			// When setup is already configured and no explicit bootstrap checker is wired,
			// fail safe to bootstrapped=true so Console does not falsely trap users in /bootstrap.
			resp.Bootstrapped = true
		}
		wg.Wait()
		if bootErr != nil || meErr != nil || permsErr != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		h.deps.Responder.OK(w, r, resp)
	}
	if h.deps.Guard != nil {
		return h.deps.Guard.Optional(serve)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, nil)
	}
}

func (h *Handler) Status() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		resp, err := h.buildStatus(r)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.unavailable", nil)
			return
		}
		h.deps.Responder.OK(w, r, resp)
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

		if h.recoveryStage != "" {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "setup.recovery_required", map[string]any{"stage": h.recoveryStage})
			return
		}

		doc, err := h.prepareConfig(r, in)
		if err != nil {
			if errors.Is(err, errInvalidTopology) {
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.invalid_request", nil)
			} else {
				h.writeApplyError(w, r, "persist", "", 0, err)
			}
			return
		}
		storeCount := 3
		if doc.Topology != nil {
			storeCount = len(doc.Topology.Stores)
		}
		policy := h.deps.Coordinator.TimeoutPolicy()
		budget, err := in.budget(policy, storeCount)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.invalid_timeout", map[string]any{"maxTimeoutSeconds": int64(policy.MaxTimeout / time.Second)})
			return
		}
		req, cancel, err := transport.WithRequestBudget(w, r, budget, policy.CleanupGrace)
		if err != nil {
			h.writeApplyError(w, r, "probe", "", budget, err)
			return
		}
		defer cancel()
		r = req.WithContext(setupport.WithCleanupBudget(req.Context(), policy.CleanupGrace))
		if !h.probeApplyStores(w, r, doc, budget) {
			return
		}
		if err := h.saveConfig(r.Context(), doc); err != nil {
			h.writeApplyError(w, r, "persist", "", budget, err)
			return
		}

		forwardedProto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
		if r.TLS != nil {
			forwardedProto = "https"
		}
		admin := setupport.AdminInitInput{
			Email:          strings.TrimSpace(in.Admin.Email),
			Username:       strings.TrimSpace(in.Admin.Username),
			Password:       in.Admin.Password,
			Nickname:       strings.TrimSpace(in.Admin.Nickname),
			UserAgent:      r.UserAgent(),
			RemoteAddr:     r.RemoteAddr,
			Origin:         r.Header.Get("Origin"),
			ForwardedProto: forwardedProto,
		}
		if admin.Nickname == "" {
			admin.Nickname = admin.Username
		}

		var res setupport.ApplyResult
		err = r.Context().Err()
		if err == nil {
			res, err = h.deps.Coordinator.Apply(r.Context(), doc, admin)
		}
		if err != nil {
			cleanup, finish := setupport.CleanupContext(r.Context(), policy.CleanupGrace)
			rollback := h.deps.ConfigStore.Rollback
			if doc.Topology != nil {
				rollback = h.deps.TopologyStore.Rollback
			}
			if rollbackErr := rollback(cleanup); rollbackErr != nil {
				err = errors.Join(err, setupport.ErrRollback, rollbackErr)
			}
			finish()
			stage := "start"
			var activation *setupport.ActivationError
			if errors.As(err, &activation) {
				stage = activation.Stage
			}
			if errors.Is(err, setupport.ErrRollback) {
				h.recoveryStage = stage
			}
			h.writeApplyError(w, r, stage, "", budget, err)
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
