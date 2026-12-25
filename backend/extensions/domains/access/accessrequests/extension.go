// Package accessrequests owns self-service permission request submission, manager inbox
// triage, approval with atomic ACL materialization, and requester reminders.
package accessrequests

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/internal/httpapi"
	armaint "github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.accessrequests.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Router        datastore.Router
	NodeLookup    store.NodeLookup
	Metadata      store.MetadataReader
	ACL           store.ACLEvaluator
	RuleGranter   store.RuleGranter
	Notifications store.NotificationDispatcher
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

type StoreOutputs struct {
	Store api.Store
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.accessrequests.store requires datastore router")
	}
	st := store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		NodeLookup:    in.NodeLookup,
		Metadata:      in.Metadata,
		ACL:           in.ACL,
		RuleGranter:   in.RuleGranter,
		Notifications: in.Notifications,
		Realtime:      in.Realtime,
		Events:        in.Events,
		Clock:         in.Clock,
	})
	return StoreOutputs{Store: st}, nil
}

type HTTPInputs struct {
	Routes       transport.Routes
	Store        api.Store
	Guard        httpapi.Guard
	PermCheck    httpapi.PlatformPermCheck
	Responder    transport.Responder
	Audit        audit.Recorder
	ProfileCards httpapi.ProfileCards
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:        in.Store,
		Guard:        in.Guard,
		PermCheck:    in.PermCheck,
		Responder:    in.Responder,
		Audit:        in.Audit,
		ProfileCards: in.ProfileCards,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.accessrequests.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(armaint.Inspection(in.Router.For(store.OwnerID)))
}
