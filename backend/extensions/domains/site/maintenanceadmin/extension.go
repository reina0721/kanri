// Package maintenanceadmin exposes admin HTTP endpoints for data maintenance inspection, repair, verification, and diagnostic report history.
package maintenanceadmin

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/maintenanceadmin/internal/httpapi"
)

type Guard = httpapi.Guard

type BackupWorkerInputs struct {
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
	Backup     maintenance.BackupService
	RuntimeCfg runtimecfg.Reader
}

func RegisterBackupWorker(in BackupWorkerInputs) error {
	return httpapi.RegisterBackupWorker(in.Handlers, in.Schedules, in.Backup, in.RuntimeCfg)
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.maintenanceadmin.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(httpapi.SchemaSpec())
}

type RouteInputs struct {
	Routes     transport.Routes
	Service    maintenance.Service
	Backup     maintenance.BackupService
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	RuntimeCfg runtimecfg.Reader
}

func RegisterRoutes(in RouteInputs) error {
	if in.Routes == nil || in.Service == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.maintenanceadmin.http requires routes, maintenance service, guard, and responder")
	}
	return httpapi.Handlers{
		Service:    in.Service,
		Backup:     in.Backup,
		Guard:      in.Guard,
		Responder:  in.Responder,
		Audit:      in.Audit,
		Admission:  in.Admission,
		RuntimeCfg: in.RuntimeCfg,
	}.Register(in.Routes)
}
