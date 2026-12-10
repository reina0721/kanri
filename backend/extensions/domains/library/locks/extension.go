// Package locks owns document checkout locks (exclusive & advisory) and
// WebSocket Yjs CRDT real-time collaborative editing sessions with archival.
package locks

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/httpapi"
	lmaint "github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.locks.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.locks.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type CheckerInputs struct {
	Router   datastore.Router
	Clock    clock.Source
	HotCache hotcache.Factory
	Broker   realtime.Broker
	Units    spi.UnitSink
}

func BindChecker(in CheckerInputs) (out api.Checker, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.locks.checker requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	chk := store.NewChecker(handle, in.Clock)
	if err := chk.ConfigureCoherentCache(in.HotCache, in.Broker); err != nil {
		return nil, err
	}
	handle.OnSwitch(chk.PurgeCaches)
	if in.Units != nil && in.Broker != nil && in.HotCache != nil {
		if err := in.Units.Add(chk.InvalidationUnit("domains.locks.checker")); err != nil {
			return nil, err
		}
	}
	return chk, nil
}

type StoreInputs struct {
	Router        datastore.Router
	ACL           store.ACLEvaluator
	Metadata      store.MetadataReader
	VersionWriter store.VersionWriter
	Blobs         store.BlobStore
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Checker       api.Checker
	Drain         realtime.DrainSink
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.locks.store requires datastore router")
	}
	st := store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		ACL:           in.ACL,
		Metadata:      in.Metadata,
		VersionWriter: in.VersionWriter,
		Blobs:         in.Blobs,
		Broker:        in.Broker,
		Realtime:      in.Realtime,
		Events:        in.Events,
		RuntimeCfg:    in.RuntimeCfg,
		Clock:         in.Clock,
		Checker:       in.Checker,
	})
	if in.Drain != nil {
		if err := in.Drain.AddDrainHook(realtime.DrainHook{
			ID: "collab-locks",
			Drain: func(ctx context.Context, grace time.Duration) error {
				return st.Drain(ctx, grace)
			},
		}); err != nil {
			return nil, err
		}
	}
	return st, nil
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

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.locks.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(lmaint.Inspection(in.Router.For(store.OwnerID)))
}
