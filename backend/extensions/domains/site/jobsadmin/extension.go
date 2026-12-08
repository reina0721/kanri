// Package jobsadmin exposes admin HTTP endpoints for inspecting and manually triggering background jobs.
package jobsadmin

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/jobsadmin/internal/httpapi"
)

type Guard = httpapi.Guard

type RouteInputs struct {
	Routes    transport.Routes
	Inspector jobs.Inspector
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
}

func RegisterRoutes(in RouteInputs) error {
	if in.Routes == nil || in.Inspector == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.jobsadmin.http requires routes, jobs inspector, guard, and responder")
	}
	return httpapi.Handlers{
		Inspector: in.Inspector,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
	}.Register(in.Routes)
}
