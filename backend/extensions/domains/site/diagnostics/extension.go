// Package diagnostics exposes RBAC-guarded live runtime log tailing, TTL log-level control,
// an allowlisted in-process diagnostic command runner, and structured AI/Agent diagnostic bundles.
package diagnostics

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/presenter"
)

type Guard = httpapi.Guard
type ProbeInspector = presenter.ProbeInspector
type RealtimeCounter = presenter.RealtimeCounter

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.diagnostics.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

type PermissionSink interface {
	AddPermission(PermissionSpec) error
}

type PermissionInputs struct {
	Permissions PermissionSink
}

func RegisterPermissions(in PermissionInputs) error {
	if in.Permissions == nil {
		return errors.New("domains.diagnostics.permissions requires rbac permission sink")
	}
	for _, spec := range []PermissionSpec{
		{
			Code:        httpapi.PermDiagnosticsRead,
			Category:    "system",
			Description: "Inspect live runtime logs, buffer health, and generate diagnostic bundles",
		},
		{
			Code:        httpapi.PermDiagnosticsLogLevel,
			Category:    "system",
			Description: "Temporarily change runtime log verbosity with auto-reset TTL",
		},
		{
			Code:        httpapi.PermDiagnosticsExec,
			Category:    "system",
			Description: "Execute allowlisted in-process diagnostic commands in Admin Console",
		},
	} {
		if err := in.Permissions.AddPermission(spec); err != nil {
			return err
		}
	}
	return nil
}

type RouteInputs struct {
	Routes      transport.Routes
	Guard       Guard
	Responder   transport.Responder
	Logs        telemetry.LogInspector
	Probes      ProbeInspector
	RuntimeCfg  runtimecfg.Reader
	Audit       audit.Recorder
	Clock       clock.Source
	RealtimeHub RealtimeCounter
}

func RegisterRoutes(in RouteInputs) error {
	if in.Routes == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.diagnostics.http requires routes, guard, and responder")
	}
	svc := presenter.New(presenter.Options{
		Logs:        in.Logs,
		Probes:      in.Probes,
		RuntimeCfg:  in.RuntimeCfg,
		Audit:       in.Audit,
		Clock:       in.Clock,
		RealtimeHub: in.RealtimeHub,
	})
	return httpapi.Handlers{
		Service:   svc,
		Guard:     in.Guard,
		Responder: in.Responder,
	}.Register(in.Routes)
}
