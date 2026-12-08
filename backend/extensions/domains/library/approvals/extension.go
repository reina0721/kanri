// Package approvals owns optional per-directory document publish approval workflows.
package approvals

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/approvals"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/httpapi"
	amaint "github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.approvals.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.approvals.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router        datastore.Router
	ACL           store.ACLEvaluator
	Metadata      store.MetadataReader
	VersionWriter store.VersionWriter
	Blobs         store.BlobStore
	Notifications store.NotificationDispatcher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.approvals.store requires datastore router")
	}
	return store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		ACL:           in.ACL,
		Metadata:      in.Metadata,
		VersionWriter: in.VersionWriter,
		Blobs:         in.Blobs,
		Notifications: in.Notifications,
		Events:        in.Events,
		RuntimeCfg:    in.RuntimeCfg,
		Clock:         in.Clock,
	}), nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	PermCheck httpapi.PlatformPermCheck
	Guard     httpapi.Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		PermCheck: in.PermCheck,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Store    api.Store
	BlobUses objectstore.BlobUsageSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.approvals.worker requires store and blob usage sink")
	}
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "approvals",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Store.PendingBlobHashes(ctx)
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.approvals.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(amaint.Inspection(in.Router.For(store.OwnerID)))
}
