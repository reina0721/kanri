// Package locks owns document checkout locks (exclusive & advisory) and
// WebSocket Yjs CRDT real-time collaborative editing sessions with archival.
package locks

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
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
	PolicyEval    store.PolicyEvaluator
	Metadata      store.MetadataReader
	VersionWriter store.VersionWriter
	Blobs         store.BlobStore
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	CacheRouter   cache.Router
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Checker       api.Checker
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.locks.store requires datastore router")
	}
	st := store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		ACL:           in.ACL,
		PolicyEval:    in.PolicyEval,
		Metadata:      in.Metadata,
		VersionWriter: in.VersionWriter,
		Blobs:         in.Blobs,
		Broker:        in.Broker,
		Realtime:      in.Realtime,
		CacheRouter:   in.CacheRouter,
		Events:        in.Events,
		RuntimeCfg:    in.RuntimeCfg,
		Clock:         in.Clock,
		Checker:       in.Checker,
	})
	return st, nil
}

type CoordinatorInputs struct {
	Store api.Store
}

type lockCoordinatorAdapter struct {
	store api.Store
}

func (a lockCoordinatorAdapter) AcquireNodeLock(ctx context.Context, spaceID, nodeID, kind, reason string, ttlMinutes int, accountID string, superAdmin bool) (api.LockLease, error) {
	lk, err := a.store.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Kind:       kind,
		Reason:     reason,
		TTLMinutes: ttlMinutes,
		Actor:      api.Actor{AccountID: accountID, SuperAdmin: superAdmin},
	})
	if err != nil {
		return api.LockLease{}, err
	}
	return api.LockLease{
		SpaceID:   lk.SpaceID,
		NodeID:    lk.NodeID,
		HolderID:  lk.HolderID,
		Kind:      lk.Kind,
		ExpiresAt: lk.ExpiresAt,
	}, nil
}

func (a lockCoordinatorAdapter) RenewNodeLock(ctx context.Context, spaceID, nodeID string, ttlMinutes int, accountID string, superAdmin bool) (api.LockLease, error) {
	lk, err := a.store.RenewLock(ctx, spaceID, nodeID, ttlMinutes, api.Actor{AccountID: accountID, SuperAdmin: superAdmin})
	if err != nil {
		return api.LockLease{}, err
	}
	return api.LockLease{
		SpaceID:   lk.SpaceID,
		NodeID:    lk.NodeID,
		HolderID:  lk.HolderID,
		Kind:      lk.Kind,
		ExpiresAt: lk.ExpiresAt,
	}, nil
}

func (a lockCoordinatorAdapter) ReleaseNodeLock(ctx context.Context, spaceID, nodeID string, force bool, accountID string, superAdmin bool) error {
	return a.store.ReleaseLock(ctx, spaceID, nodeID, force, api.Actor{AccountID: accountID, SuperAdmin: superAdmin})
}

func BindCoordinator(in CoordinatorInputs) (out api.Coordinator, err error) {
	if in.Store == nil {
		return nil, errors.New("domains.locks.coordinator requires locks store")
	}
	return lockCoordinatorAdapter{store: in.Store}, nil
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
	Drain     realtime.DrainSink
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Drain != nil {
		if drainer, ok := in.Store.(interface {
			Drain(context.Context, time.Duration) error
		}); ok {
			if err := in.Drain.AddDrainHook(realtime.DrainHook{
				ID: "collab-locks",
				Drain: func(ctx context.Context, grace time.Duration) error {
					return drainer.Drain(ctx, grace)
				},
			}); err != nil {
				return err
			}
		}
	}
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
	Store      api.Store
	RuntimeCfg runtimecfg.Reader
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil || in.Handlers == nil || in.Schedules == nil {
		return errors.New("domains.locks.worker requires locks store, handler sink, and schedule sink")
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "locks.collab-archive",
		Queue: jobs.QueueGeneral,
		Kind:  "locks.collab-archive",
		Lease: 5 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			archived, err := in.Store.ArchiveDirtyCollabDocs(ctx)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				// Recording summary job metrics after commits is informational; archive versions are already committed.
				_ = job.SetResult(ctx, map[string]any{"archivedDocs": archived})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "locks.collab-archive-schedule",
		Queue:    jobs.QueueGeneral,
		Kind:     "locks.collab-archive",
		Interval: time.Duration(cfgpkg.Defaults().ArchiveIntervalSeconds) * time.Second,
		IntervalProvider: func(ctx context.Context) time.Duration {
			cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
			return time.Duration(cfg.ArchiveIntervalSeconds) * time.Second
		},
	})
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

type CleanupInputs struct {
	Router  datastore.Router
	Checker api.Checker
	Cleanup content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Cleanup == nil {
		return errors.New("domains.locks.cleanup requires datastore router and cleanup sink")
	}
	handle := in.Router.For(store.OwnerID)
	release := func(ctx context.Context, accountID string) error {
		return store.ReleaseAccountLocks(ctx, handle, in.Checker, accountID)
	}
	inspect := func(ctx context.Context, accountID string) (content.AccountImpact, error) {
		cnt, err := store.CountAccountLocks(ctx, handle, accountID)
		if err != nil {
			return content.AccountImpact{}, err
		}
		return content.AccountImpact{
			Domain: "locks",
			Counts: map[string]int64{"activeLocks": cnt},
		}, nil
	}
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID:               "locks",
		OnSoftDelete:     release,
		AnonymizeAccount: release,
		PurgeAccount:     release,
		InspectImpact:    inspect,
	})
}
