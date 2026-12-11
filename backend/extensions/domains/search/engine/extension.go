// Package search owns full-text content indexing, live ACL-filtered search
// query execution, domain-event incremental sync, and admin reindex controls.
package search

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/httpapi"
	smaint "github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.search.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.search.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type SettingsBridgeInputs struct {
	RuntimeCfg runtimecfg.Reader
	Providers  searchindex.SettingsProviderSink
}

func RegisterSettingsBridge(in SettingsBridgeInputs) error {
	if in.Providers == nil {
		return errors.New("domains.search.settings-bridge requires searchindex settings provider sink")
	}
	return in.Providers.AddSettingsProvider(searchindex.SettingsProvider{
		ID: "search-engine",
		Load: func(ctx context.Context) (searchindex.RuntimeSettings, bool, error) {
			if in.RuntimeCfg == nil {
				return searchindex.RuntimeSettings{}, false, nil
			}
			s := cfgpkg.Load(ctx, in.RuntimeCfg)
			return cfgpkg.ToIndexRuntimeSettings(s), true, nil
		},
	})
}

type EngineInputs struct {
	Router     datastore.Router
	Client     searchindex.Client
	Extractor  docpreview.Engine
	Blobs      store.BlobStore
	Metadata   store.MetadataReader
	ACL        store.ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type EngineOutputs struct {
	Service  api.Service
	Provider api.FulltextProvider
}

func BindEngine(in EngineInputs) (out EngineOutputs, err error) {
	if in.Router == nil {
		return EngineOutputs{}, errors.New("domains.search.engine requires datastore router")
	}
	svc := store.New(store.Deps{
		Handle:     in.Router.For(store.OwnerID),
		Client:     in.Client,
		Extractor:  in.Extractor,
		Blobs:      in.Blobs,
		Metadata:   in.Metadata,
		ACL:        in.ACL,
		Enqueuer:   in.Enqueuer,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
	})
	return EngineOutputs{
		Service:  svc,
		Provider: svc,
	}, nil
}

type WorkerInputs struct {
	Service       api.Service
	RuntimeCfg    runtimecfg.Reader
	Listeners     domainevents.ListenerSink
	Handlers      jobs.HandlerSink
	HeavyHandlers jobs.HandlerSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Service == nil {
		return errors.New("domains.search.worker requires search service")
	}
	svc, ok := in.Service.(*store.Service)
	if !ok {
		return nil
	}
	if in.Listeners != nil {
		if err := in.Listeners.AddListener(domainevents.Listener{
			ID: "search.sync",
			EventTypes: []string{
				"node.created",
				"node.updated",
				"node.moved",
				"node.deleted",
				"node.restored",
				"node.purged",
				"space.archived",
				"preview.ocr_completed",
			},
			Handle: func(ctx context.Context, evt domainevents.Event) error {
				cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
				if !cfg.Enabled || !cfg.AutoIndexOnChange {
					return nil
				}
				switch evt.Type {
				case "node.created", "node.updated", "node.moved", "node.restored":
					return svc.EnqueueIndexNode(ctx, evt.SpaceID, evt.NodeID)
				case "preview.ocr_completed":
					spaceID := strings.TrimSpace(evt.SpaceID)
					if spaceID == "" && evt.Payload != nil {
						if v, ok := evt.Payload["spaceId"].(string); ok {
							spaceID = strings.TrimSpace(v)
						}
					}
					nodeID := strings.TrimSpace(evt.NodeID)
					if nodeID == "" && evt.Payload != nil {
						if v, ok := evt.Payload["nodeId"].(string); ok {
							nodeID = strings.TrimSpace(v)
						}
					}
					return svc.EnqueueIndexNode(ctx, spaceID, nodeID)
				case "node.deleted", "node.purged":
					return svc.EnqueueDeleteNode(ctx, evt.SpaceID, evt.NodeID)
				case "space.archived":
					return svc.DeleteSpace(ctx, evt.SpaceID)
				}
				return nil
			},
		}); err != nil {
			return err
		}
	}
	if in.Handlers != nil {
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "search.index-node",
			Queue: jobs.QueueGeneral,
			Kind:  "search.index-node",
			Lease: 2 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return svc.HandleIndexNodeJob(ctx, job.Payload)
			},
		}); err != nil {
			return err
		}
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "search.delete-node",
			Queue: jobs.QueueGeneral,
			Kind:  "search.delete-node",
			Lease: time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return svc.HandleDeleteNodeJob(ctx, job.Payload)
			},
		}); err != nil {
			return err
		}
	}
	if in.HeavyHandlers != nil {
		if err := in.HeavyHandlers.AddHandler(jobs.HandlerSpec{
			ID:    "search.reindex",
			Queue: jobs.QueueHeavy,
			Kind:  "search.reindex",
			Lease: 30 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return svc.HandleReindexJob(ctx, job.Payload)
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Service   api.Service
	Guard     httpapi.Guard
	Responder transport.Responder
	PermCheck httpapi.PlatformPermCheck
	Audit     audit.Recorder
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Service:   in.Service,
		Guard:     in.Guard,
		Responder: in.Responder,
		PermCheck: in.PermCheck,
		Audit:     in.Audit,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.search.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(smaint.Inspection(in.Router.For(store.OwnerID)))
}
