package invitations

import (
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	endpoint "github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/issue"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/query"
)

type Guard = endpoint.Guard

type HTTPInputs struct {
	Routes     transport.Routes
	Repository api.Repository
	Decisions  Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	Clock      clock.Source
	Random     entropy.Generator
	RuntimeCfg runtimecfg.Reader
}

func BindSources(in HTTPInputs) error {
	return endpoint.Register(
		in.Routes,
		&issue.Accounts{Clock: in.Clock, Random: in.Random, Store: in.Repository, Admission: in.Admission, Audit: in.Audit, RuntimeCfg: in.RuntimeCfg},
		&query.Accounts{Store: in.Repository},
		in.Decisions,
		in.Responder,
	)
}
