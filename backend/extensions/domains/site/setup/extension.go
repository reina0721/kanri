// Package setup exposes the two-phase initial setup status, connectivity test,
// and atomic activation endpoints.
package setup

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/httpapi"
)

type Inputs struct {
	Logger          *slog.Logger
	Routes          transport.Routes
	Layers          transport.Layers
	Probes          transport.Probes
	Coordinator     *setupport.Coordinator
	ConfigStore     setupport.ConfigStore
	TopologyStore   storage.TopologyStore
	DriverCatalog   storage.DriverCatalog
	Responder       transport.Responder
	Guard           httpapi.BootstrapGuard
	Cookies         httpapi.SessionCookiePolicy
	SiteConfig      httpapi.SiteConfigProvider
	BootstrapStatus httpapi.BootstrapStatusChecker
	ProfilesMe      httpapi.MeProvider
	Permissions     httpapi.PermissionsProvider
}

func Register(in Inputs) error {
	if in.Logger == nil || in.Routes == nil || in.Layers == nil || in.Probes == nil ||
		in.Coordinator == nil || in.ConfigStore == nil ||
		in.TopologyStore == nil || in.DriverCatalog == nil || in.Responder == nil {
		return errors.New("domains.setup.http requires logger, routes, layers, probes, coordinator, config store, topology store, driver catalog, and responder")
	}

	h := httpapi.New(httpapi.Dependencies{
		Logger:          in.Logger,
		Coordinator:     in.Coordinator,
		ConfigStore:     in.ConfigStore,
		TopologyStore:   in.TopologyStore,
		DriverCatalog:   in.DriverCatalog,
		Responder:       in.Responder,
		Guard:           in.Guard,
		Cookies:         in.Cookies,
		SiteConfig:      in.SiteConfig,
		BootstrapStatus: in.BootstrapStatus,
		ProfilesMe:      in.ProfilesMe,
		Permissions:     in.Permissions,
	})

	routes := []struct {
		method      string
		path        string
		fn          http.HandlerFunc
		timeoutMode transport.TimeoutMode
	}{
		{http.MethodGet, "/api/v1/bootstrap", h.Bootstrap(), transport.DefaultTimeout},
		{http.MethodGet, "/api/v1/system/setup/status", h.Status(), transport.DefaultTimeout},
		{http.MethodGet, "/api/v1/system/setup/drivers", h.Drivers(), transport.DefaultTimeout},
		{http.MethodPost, "/api/v1/system/setup/probe-store", h.ProbeStore(), transport.DefaultTimeout},
		{http.MethodPost, "/api/v1/system/setup/test-database", h.TestDatabase(), transport.DefaultTimeout},
		{http.MethodPost, "/api/v1/system/setup/test-cache", h.TestCache(), transport.DefaultTimeout},
		{http.MethodPost, "/api/v1/system/setup/test-storage", h.TestStorage(), transport.DefaultTimeout},
		{http.MethodPost, "/api/v1/system/setup/apply", h.Apply(), transport.HandlerTimeout},
	}
	for _, r := range routes {
		id := r.method + " " + r.path
		if err := in.Routes.AddRoute(transport.Route{
			ID:             id,
			Method:         r.method,
			Path:           r.path,
			OperationOwner: "setup",
			OperationName:  id,
			Handle:         r.fn,
			TimeoutMode:    r.timeoutMode,
		}); err != nil {
			return err
		}
	}

	if err := in.Layers.AddLayer(transport.Layer{
		ID:    "setup-mode-gate",
		Order: 60,
		Wrap:  h.UnconfiguredAPIGate(),
	}); err != nil {
		return err
	}

	return in.Probes.AddProbe(transport.Probe{
		ID: "bootstrap.configured",
		Check: func(context.Context) error {
			if in.Coordinator.Mode() == setupport.ModeSetup {
				return errors.New("system is not configured")
			}
			return nil
		},
	})
}

type AdminInputs struct {
	Routes        transport.Routes
	ConfigStore   setupport.ConfigStore
	TopologyStore storage.TopologyStore
	DriverCatalog storage.DriverCatalog
	Guard         httpapi.AdminGuard
	Responder     transport.Responder
	Audit         audit.Recorder
}

// RegisterAdmin mounts post-setup administrative infrastructure reconfiguration routes
// exclusively in Running Mode (not part of the Setup Mode unit subset).
func RegisterAdmin(in AdminInputs) error {
	if in.Routes == nil || in.ConfigStore == nil ||
		in.TopologyStore == nil || in.DriverCatalog == nil ||
		in.Guard == nil || in.Responder == nil || in.Audit == nil {
		return errors.New("domains.setup.admin-http requires routes, config store, topology store, driver catalog, guard, responder, and audit recorder")
	}

	h := httpapi.NewAdmin(httpapi.AdminDependencies{
		ConfigStore:   in.ConfigStore,
		TopologyStore: in.TopologyStore,
		DriverCatalog: in.DriverCatalog,
		Guard:         in.Guard,
		Responder:     in.Responder,
		Audit:         in.Audit,
	})

	routes := []struct {
		method string
		path   string
		perm   string
		fn     http.HandlerFunc
	}{
		{http.MethodGet, "/api/v1/admin/system/infrastructure", httpapi.PermInfraRead, h.GetInfrastructure()},
		{http.MethodPost, "/api/v1/admin/system/infrastructure/test-database", httpapi.PermInfraWrite, h.TestDatabase()},
		{http.MethodPost, "/api/v1/admin/system/infrastructure/test-cache", httpapi.PermInfraWrite, h.TestCache()},
		{http.MethodPost, "/api/v1/admin/system/infrastructure/test-storage", httpapi.PermInfraWrite, h.TestStorage()},
		{http.MethodPut, "/api/v1/admin/system/infrastructure", httpapi.PermInfraWrite, h.UpdateInfrastructure()},
	}
	for _, r := range routes {
		id := r.method + " " + r.path
		if err := in.Routes.AddRoute(transport.Route{
			ID:             id,
			Method:         r.method,
			Path:           r.path,
			Permission:     r.perm,
			OperationOwner: "setup",
			OperationName:  id,
			Handle:         r.fn,
		}); err != nil {
			return err
		}
	}
	return nil
}
