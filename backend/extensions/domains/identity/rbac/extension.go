package rbac

import (
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	endpoint "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/http"
)

type Protection = endpoint.Guard
type Repository = api.Repository
type MyPermissionsProvider = api.MyPermissionsProvider

type RouteInputs struct {
	Routes     transport.Routes
	Repository Repository
	Decisions  Protection
	Responder  transport.Responder
	Audit      audit.Recorder
	Clock      clock.Source
}

func RegisterRoutes(in RouteInputs) (out api.MyPermissionsProvider, err error) {
	h := endpoint.New(in.Repository, in.Decisions, in.Responder, in.Audit, in.Clock)
	if err := h.Register(in.Routes); err != nil {
		return nil, err
	}
	return h, nil
}
