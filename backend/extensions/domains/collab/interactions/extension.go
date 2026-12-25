// Package interactions owns Cloud Doc emoji reactions, Track Changes suggestions, and inline poll votes.
package interactions

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/internal/httpapi"
	imaint "github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.interactions.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Router     datastore.Router
	NodeLookup store.NodeLookup
	ACL        store.ACLEvaluator
	Realtime   realtime.Publisher
	Clock      clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.interactions.store requires datastore router")
	}
	return store.New(store.Deps{
		Handle:     in.Router.For(store.OwnerID),
		NodeLookup: in.NodeLookup,
		ACL:        in.ACL,
		Realtime:   in.Realtime,
		Clock:      in.Clock,
	}), nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Guard     httpapi.Guard
	PermCheck httpapi.PlatformPermCheck
	Responder transport.Responder
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		Guard:     in.Guard,
		PermCheck: in.PermCheck,
		Responder: in.Responder,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.interactions.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(imaint.Inspection(in.Router.For(store.OwnerID)))
}
