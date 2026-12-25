// Package engine owns multimodal real-time CRDT collaboration rooms (Y.Doc),
// live SpaceACLEpoch enforcement, authoritative CAS version materialization,
// and embedded collaborative asset reference tracking.
package engine

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/httpapi"
	cmaint "github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.collab.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.collab.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type EngineInputs struct {
	Units         spi.UnitSink
	Router        datastore.Router
	ACL           store.ACLEvaluator
	PolicyEval    store.PolicyEvaluator
	Metadata      store.MetadataReader
	VersionWriter store.VersionWriter
	Blobs         store.BlobStore
	Locks         store.LockChecker
	Retention     store.RetentionGuard
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	CacheRouter   cache.Router
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Logger        *slog.Logger
	Drain         realtime.DrainSink
}

type EngineOutputs struct {
	Engine      api.Engine
	Coordinator api.Coordinator
}

func BindEngine(in EngineInputs) (out EngineOutputs, err error) {
	if in.Router == nil {
		return EngineOutputs{}, errors.New("domains.collab.engine requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	eng := store.New(store.Deps{
		Handle:        handle,
		ACL:           in.ACL,
		PolicyEval:    in.PolicyEval,
		Metadata:      in.Metadata,
		VersionWriter: in.VersionWriter,
		Blobs:         in.Blobs,
		Locks:         in.Locks,
		Retention:     in.Retention,
		Broker:        in.Broker,
		Realtime:      in.Realtime,
		CacheRouter:   in.CacheRouter,
		RuntimeCfg:    in.RuntimeCfg,
		Clock:         in.Clock,
		Logger:        in.Logger,
	})
	handle.OnSwitch(eng.OnStorageSwitch)
	if in.Units != nil {
		if err := in.Units.Add(eng.LifecycleUnit("domains.collab.engine")); err != nil {
			return EngineOutputs{}, err
		}
	}
	if in.Drain != nil {
		if err := in.Drain.AddDrainHook(realtime.DrainHook{
			ID:    "collab-engine",
			Drain: eng.Drain,
		}); err != nil {
			return EngineOutputs{}, err
		}
	}
	return EngineOutputs{Engine: eng, Coordinator: eng}, nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Engine    api.Engine
	PermCheck httpapi.PlatformPermCheck
	Guard     httpapi.Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Engine:    in.Engine,
		PermCheck: in.PermCheck,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Engine     api.Engine
	RuntimeCfg runtimecfg.Reader
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Engine == nil || in.Handlers == nil || in.Schedules == nil {
		return errors.New("domains.collab.worker requires engine, handler sink, and schedule sink")
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "collab.auto-checkpoint",
		Queue: jobs.QueueGeneral,
		Kind:  "collab.auto-checkpoint",
		Lease: 5 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			archived, err := in.Engine.CheckpointDirtyDocs(ctx)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"checkpointedDocs": archived})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "collab.auto-checkpoint-schedule",
		Queue:    jobs.QueueGeneral,
		Kind:     "collab.auto-checkpoint",
		Interval: time.Duration(cfgpkg.Defaults().SweepIntervalSeconds) * time.Second,
		IntervalProvider: func(ctx context.Context) time.Duration {
			return time.Duration(cfgpkg.Load(ctx, in.RuntimeCfg).SweepIntervalSeconds) * time.Second
		},
	})
}

type BlobUsesInputs struct {
	Router   datastore.Router
	BlobUses objectstore.BlobUsageSink
}

func RegisterBlobUses(in BlobUsesInputs) error {
	if in.Router == nil || in.BlobUses == nil {
		return errors.New("domains.collab.blob-uses requires datastore router and blob usage sink")
	}
	handle := in.Router.For(store.OwnerID)
	return in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "collab",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return store.ReferencedBlobHashes(ctx, handle)
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.collab.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(cmaint.Inspection(in.Router.For(store.OwnerID)))
}

type NodeLifecycleInputs struct {
	Router datastore.Router
	Out    content.NodeLifecycleHookSink
}

func RegisterNodeLifecycle(in NodeLifecycleInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.collab.node-lifecycle requires datastore router and node lifecycle sink")
	}
	return in.Out.AddNodeLifecycleHook(store.NewNodeLifecycleHook(in.Router.For(store.OwnerID)))
}
