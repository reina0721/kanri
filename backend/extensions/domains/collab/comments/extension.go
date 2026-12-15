// Package comments owns document & version-anchored threaded comments, inline
// selection annotations, and ACL-gated @mention notifications.
package comments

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
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/httpapi"
	cmaint "github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.comments.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.comments.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router        datastore.Router
	ACL           store.ACLEvaluator
	Metadata      store.MetadataReader
	Usernames     store.UsernameLookup
	Notifications store.NotificationDispatcher
	Blobs         store.BlobStore
	BlobGrants    store.BlobGrants
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.comments.store requires datastore router")
	}
	return store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		ACL:           in.ACL,
		Metadata:      in.Metadata,
		Usernames:     in.Usernames,
		Notifications: in.Notifications,
		Blobs:         in.Blobs,
		BlobGrants:    in.BlobGrants,
		Realtime:      in.Realtime,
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
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		PermCheck: in.PermCheck,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
	}.Register(in.Routes)
}

type BlobUsesInputs struct {
	Store    api.Store
	BlobUses objectstore.BlobUsageSink
}

func RegisterBlobUses(in BlobUsesInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.comments.blob-uses requires store and blob usage sink")
	}
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "comments",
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
		return errors.New("domains.comments.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(cmaint.Inspection(in.Router.For(store.OwnerID)))
}
