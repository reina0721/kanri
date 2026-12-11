// Package retention owns Legal Hold preservation orders, WORM immutable retention
// policies, zero-cycle mutation/purge guards, independent blob GC pinning, and
// cross-domain compliance posture and periodic review report exports.
package retention

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/httpapi"
	rmaint "github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/store"
)

type ComplianceContributors = httpapi.ComplianceContributors

func NewComplianceContributors() *ComplianceContributors {
	return httpapi.NewComplianceContributors()
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.retention.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.retention.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type CheckerInputs struct {
	Router     datastore.Router
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
	HotCache   hotcache.Factory
	Broker     realtime.Broker
	Units      spi.UnitSink
}

type CheckerOutputs struct {
	Guard api.Guard
	Store api.Store
}

func BindChecker(in CheckerInputs) (out CheckerOutputs, err error) {
	if in.Router == nil {
		return CheckerOutputs{}, errors.New("domains.retention.checker requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	chk := store.NewChecker(handle, in.Clock, in.RuntimeCfg)
	if err := chk.ConfigureCoherentCache(in.HotCache, in.Broker); err != nil {
		return CheckerOutputs{}, err
	}
	handle.OnSwitch(chk.PurgeCaches)
	if in.Units != nil && in.Broker != nil && in.HotCache != nil {
		if err := in.Units.Add(chk.InvalidationUnit("domains.retention.checker")); err != nil {
			return CheckerOutputs{}, err
		}
	}
	st := store.NewStore(handle, chk, in.Clock, in.RuntimeCfg)
	return CheckerOutputs{Guard: chk, Store: st}, nil
}

type HTTPInputs struct {
	Routes       transport.Routes
	Store        api.Store
	Guard        httpapi.Guard
	Responder    transport.Responder
	Audit        audit.Recorder
	Clock        clock.Source
	Contributors *ComplianceContributors
	ACL          httpapi.ACLEvaluator
	PermCheck    httpapi.PlatformPermCheck
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Routes == nil || in.Store == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.retention.http requires routes, store, guard, and responder")
	}
	return httpapi.Handlers{
		Store:        in.Store,
		Guard:        in.Guard,
		Responder:    in.Responder,
		Audit:        in.Audit,
		Clock:        in.Clock,
		Contributors: in.Contributors,
		ACL:          in.ACL,
		PermCheck:    in.PermCheck,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Store    api.Store
	BlobUses objectstore.BlobUsageSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.retention.worker requires retention store and blob usage sink")
	}
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "retention",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Store.PinnedBlobHashes(ctx)
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.retention.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(rmaint.Inspection(in.Router.For(store.OwnerID)))
}
