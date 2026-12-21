// Package storageadmin exposes RBAC- and elevated-Bearer-guarded HTTP endpoints
// and heavy background workers for inspecting, probing, adding, deleting, observing,
// cloning, migrating, and live-switching Kanri's heterogeneous multi-store topology.
package storageadmin

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/mobility"
)

type Guard = httpapi.Guard
type BlobInventory = mobility.BlobInventory

// MobilityService is an opaque exported handle wrapping the internal mobility engine
// so generated catalog wiring stays free of internal package references.
type MobilityService struct {
	eng *mobility.Engine
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.storageadmin.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(mobility.Descriptor())
}

type EngineInputs struct {
	Router     datastore.Router
	Manager    storage.TopologyManager
	Inventory  BlobInventory
	Enqueuer   jobs.Enqueuer
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
}

type EngineOutputs struct {
	Engine *MobilityService
}

func RegisterEngine(in EngineInputs) (out EngineOutputs, err error) {
	if in.Router == nil || in.Manager == nil {
		return EngineOutputs{}, errors.New("domains.storageadmin.engine requires datastore router and topology manager")
	}
	eng := mobility.NewEngine(mobility.EngineDeps{
		Handle:     in.Router.For(mobility.OwnerID),
		Manager:    in.Manager,
		Inventory:  in.Inventory,
		Enqueuer:   in.Enqueuer,
		Clock:      in.Clock,
		RuntimeCfg: in.RuntimeCfg,
	})
	return EngineOutputs{Engine: &MobilityService{eng: eng}}, nil
}

type WorkerInputs struct {
	Engine    *MobilityService
	Handlers  jobs.HandlerSink
	Schedules jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Engine == nil || in.Engine.eng == nil || in.Handlers == nil || in.Schedules == nil {
		return errors.New("domains.storageadmin.worker requires mobility engine, handlers, and schedules")
	}
	return mobility.RegisterWorker(in.Handlers, in.Schedules, in.Engine.eng)
}

type Inputs struct {
	Routes    transport.Routes
	Manager   storage.TopologyManager
	Mobility  *MobilityService
	Inventory BlobInventory
	Enqueuer  jobs.Enqueuer
	Clock     clock.Source
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
}

func RegisterHTTP(in Inputs) error {
	if in.Routes == nil || in.Manager == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.storageadmin.http requires routes, manager, guard, and responder")
	}
	var eng *mobility.Engine
	if in.Mobility != nil {
		eng = in.Mobility.eng
	}
	return httpapi.New(httpapi.Dependencies{
		Manager:   in.Manager,
		Mobility:  eng,
		Inventory: in.Inventory,
		Enqueuer:  in.Enqueuer,
		Clock:     in.Clock,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
	}).Register(in.Routes)
}
