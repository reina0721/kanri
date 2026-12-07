// Package storageadmin exposes RBAC- and elevated-Bearer-guarded HTTP endpoints
// for inspecting, probing, adding, deleting, and live-switching Kanri's
// heterogeneous multi-store topology.
package storageadmin

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/httpapi"
)

type Guard = httpapi.Guard

type Inputs struct {
	Routes    transport.Routes
	Manager   storage.TopologyManager
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
}

func RegisterHTTP(in Inputs) error {
	if in.Routes == nil || in.Manager == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.storageadmin.http requires routes, manager, guard, and responder")
	}
	return httpapi.New(httpapi.Dependencies{
		Manager:   in.Manager,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
	}).Register(in.Routes)
}
