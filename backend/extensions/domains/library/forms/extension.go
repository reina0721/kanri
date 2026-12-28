// Package forms owns standalone cloud-native Forms and Surveys (.kform)
// definitions, conditional logic rules, public/scoped collection policies, submissions, and analytics.
package forms

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/httpapi"
	fmaint "github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.forms.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.forms.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router       datastore.Router
	ObjectRouter objectstore.Router
	NodeLookup   store.NodeLookup
	ACL          store.ACLEvaluator
	RuntimeCfg   runtimecfg.Reader
	Clock        clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.forms.store requires datastore router")
	}
	return store.New(store.Deps{
		Handle:       in.Router.For(store.OwnerID),
		ObjectRouter: in.ObjectRouter,
		NodeLookup:   in.NodeLookup,
		ACL:          in.ACL,
		RuntimeCfg:   in.RuntimeCfg,
		Clock:        in.Clock,
	}), nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Guard     httpapi.Guard
	PermCheck httpapi.PlatformPermCheck
	Responder transport.Responder
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		Guard:     in.Guard,
		PermCheck: in.PermCheck,
		Responder: in.Responder,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type BlobUsesInputs struct {
	Store    api.Store
	BlobUses objectstore.BlobUsageSink
}

func RegisterBlobUses(in BlobUsesInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.forms.blob-uses requires store and blob usage sink")
	}
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "forms",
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
		return errors.New("domains.forms.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(fmaint.Inspection(in.Router.For(store.OwnerID)))
}

type NodeLifecycleInputs struct {
	Router datastore.Router
	Out    content.NodeLifecycleHookSink
}

func RegisterNodeLifecycle(in NodeLifecycleInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.forms.node-lifecycle requires datastore router and node lifecycle sink")
	}
	return in.Out.AddNodeLifecycleHook(store.NewNodeLifecycleHook(in.Router.For(store.OwnerID)))
}
