// Package bitable owns Kanri Base multidimensional tables, typed fields,
// views (Grid, Kanban, Form, Dashboard), records, and record comments.
package bitable

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/httpapi"
	bmaint "github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.bitable.setup requires storage descriptor sink")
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
		return nil, errors.New("domains.bitable.store requires datastore router")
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

type BlobUsesInputs struct {
	Store    api.Store
	BlobUses objectstore.BlobUsageSink
}

func RegisterBlobUses(in BlobUsesInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.bitable.blob-uses requires store and blob usage sink")
	}
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "bitable",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Store.ReferencedBlobHashes(ctx)
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.bitable.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(bmaint.Inspection(in.Router.For(store.OwnerID)))
}

type NodeLifecycleInputs struct {
	Router datastore.Router
	Out    content.NodeLifecycleHookSink
}

func RegisterNodeLifecycle(in NodeLifecycleInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.bitable.node-lifecycle requires datastore router and node lifecycle sink")
	}
	return in.Out.AddNodeLifecycleHook(store.NewNodeLifecycleHook(in.Router.For(store.OwnerID)))
}
