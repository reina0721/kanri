// Package setup exposes the two-phase initial setup status, connectivity test,
// and atomic activation endpoints.
package setup

import (
	"context"
	"errors"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/httpapi"
)

type Inputs struct {
	Routes         transport.Routes
	Layers         transport.Layers
	Probes         transport.Probes
	Coordinator    *setupport.Coordinator
	ConfigStore    setupport.ConfigStore
	DatabaseTester setupport.DatabaseTester
	CacheTester    setupport.CacheTester
	StorageTester  setupport.StorageTester
	Responder      transport.Responder
}

func Register(in Inputs) error {
	if in.Routes == nil || in.Layers == nil || in.Probes == nil ||
		in.Coordinator == nil || in.ConfigStore == nil ||
		in.DatabaseTester == nil || in.CacheTester == nil ||
		in.StorageTester == nil || in.Responder == nil {
		return errors.New("domains.setup.http requires routes, layers, probes, coordinator, config store, testers, and responder")
	}

	h := httpapi.New(httpapi.Dependencies{
		Coordinator:    in.Coordinator,
		ConfigStore:    in.ConfigStore,
		DatabaseTester: in.DatabaseTester,
		CacheTester:    in.CacheTester,
		StorageTester:  in.StorageTester,
		Responder:      in.Responder,
	})

	routes := []struct {
		method string
		path   string
		fn     http.HandlerFunc
	}{
		{http.MethodGet, "/api/v1/system/setup/status", h.Status()},
		{http.MethodPost, "/api/v1/system/setup/test-database", h.TestDatabase()},
		{http.MethodPost, "/api/v1/system/setup/test-cache", h.TestCache()},
		{http.MethodPost, "/api/v1/system/setup/test-storage", h.TestStorage()},
		{http.MethodPost, "/api/v1/system/setup/apply", h.Apply()},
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
	Routes         transport.Routes
	ConfigStore    setupport.ConfigStore
	DatabaseTester setupport.DatabaseTester
	CacheTester    setupport.CacheTester
	StorageTester  setupport.StorageTester
	Guard          httpapi.AdminGuard
	Responder      transport.Responder
	Audit          audit.Recorder
}

// RegisterAdmin mounts post-setup administrative infrastructure reconfiguration routes
// exclusively in Running Mode (not part of the Setup Mode unit subset).
func RegisterAdmin(in AdminInputs) error {
	if in.Routes == nil || in.ConfigStore == nil ||
		in.DatabaseTester == nil || in.CacheTester == nil ||
		in.StorageTester == nil || in.Guard == nil ||
		in.Responder == nil || in.Audit == nil {
		return errors.New("domains.setup.admin-http requires routes, config store, testers, guard, responder, and audit recorder")
	}

	h := httpapi.NewAdmin(httpapi.AdminDependencies{
		ConfigStore:    in.ConfigStore,
		DatabaseTester: in.DatabaseTester,
		CacheTester:    in.CacheTester,
		StorageTester:  in.StorageTester,
		Guard:          in.Guard,
		Responder:      in.Responder,
		Audit:          in.Audit,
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
