// Package desktop wires the Windows/desktop folder synchronization domain.
package desktop

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/httpapi"
	syncmaint "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.sync.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.sync.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router datastore.Router
	Clock  clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.sync.store requires datastore router")
	}
	return store.New(in.Router.For(store.OwnerID)), nil
}

type HTTPInputs struct {
	Store         api.Store
	Engine        api.SyncEngine
	Blobs         api.BlobUploader
	Guard         httpapi.Guard
	Responder     transport.Responder
	PermCheck     httpapi.PlatformPermCheck
	Audit         audit.Recorder
	Admission     admission.Policy
	Clock         clock.Source
	DLP           httpapi.DLPEvaluator
	ACL           httpapi.ACLEvaluator
	PeerExtractor geoip.PeerExtractor
	RuntimeCfg    runtimecfg.Reader
	Routes        transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:         in.Store,
		Engine:        in.Engine,
		Blobs:         in.Blobs,
		Guard:         in.Guard,
		Responder:     in.Responder,
		PermCheck:     in.PermCheck,
		Audit:         in.Audit,
		Admission:     in.Admission,
		Clock:         in.Clock,
		DLP:           in.DLP,
		ACL:           in.ACL,
		PeerExtractor: in.PeerExtractor,
		RuntimeCfg:    in.RuntimeCfg,
	}.Register(in.Routes)
}

type CleanupInputs struct {
	Router  datastore.Router
	Clock   clock.Source
	Cleanup content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil {
		return errors.New("domains.sync.cleanup requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID))
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID: "sync",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			return st.RevokeAllClientsForAccount(ctx, accountID, clock.Now(in.Clock).UnixMilli())
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil {
		return errors.New("domains.sync.index-inspections requires datastore router")
	}
	return in.Out.AddInspection(syncmaint.Inspection(in.Router.For(store.OwnerID)))
}
