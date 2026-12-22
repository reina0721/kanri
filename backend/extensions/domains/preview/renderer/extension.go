// Package renderer owns content-addressed document preview conversion artifacts,
// thumbnails, per-page PDF slicing, and dynamic server-side PDF watermarking.
package renderer

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/httpapi"
	pmaint "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.preview.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.preview.schema requires runtimecfg schema sink")
	}
	if err := in.Schemas.AddSchema(cfgpkg.Schema()); err != nil {
		return err
	}
	return in.Schemas.AddSchema(cfgpkg.OCRSchema())
}

type ConverterBridgeInputs struct {
	RuntimeCfg runtimecfg.Reader
	Providers  docpreview.SettingsProviderSink
}

func RegisterConverterBridge(in ConverterBridgeInputs) error {
	if in.Providers == nil {
		return errors.New("domains.preview.converter-bridge requires docconverter settings provider sink")
	}
	return in.Providers.AddSettingsProvider(docpreview.SettingsProvider{
		ID: "preview-renderer",
		Load: func(ctx context.Context) (docpreview.RuntimeSettings, bool, error) {
			if in.RuntimeCfg == nil {
				return docpreview.RuntimeSettings{}, false, nil
			}
			s := cfgpkg.Load(ctx, in.RuntimeCfg)
			return cfgpkg.ToConverterRuntimeSettings(s), true, nil
		},
	})
}

type OCRBridgeInputs struct {
	RuntimeCfg runtimecfg.Reader
	Providers  docpreview.OCRSettingsProviderSink
}

func RegisterOCRBridge(in OCRBridgeInputs) error {
	if in.Providers == nil {
		return errors.New("domains.preview.ocr-bridge requires docconverter ocr settings provider sink")
	}
	return in.Providers.AddOCRSettingsProvider(docpreview.OCRSettingsProvider{
		ID: "preview-ocr",
		Load: func(ctx context.Context) (docpreview.OCRRuntimeSettings, bool, error) {
			if in.RuntimeCfg == nil {
				return docpreview.OCRRuntimeSettings{}, false, nil
			}
			s := cfgpkg.LoadOCR(ctx, in.RuntimeCfg)
			return cfgpkg.ToConverterOCRSettings(s), true, nil
		},
	})
}

type ServiceInputs struct {
	Router      datastore.Router
	Engine      docpreview.Engine
	Blobs       store.BlobStore
	Metadata    store.MetadataReader
	Watermarks  store.WatermarkRenderer
	ACL         store.ACLEvaluator
	Sensitivity store.SensitivityResolver
	Enqueuer    jobs.Enqueuer
	RuntimeCfg  runtimecfg.Reader
	Cache       hotcache.Factory
	Clock       clock.Source
}

type ServiceOutputs struct {
	Service   api.Service
	Converter docpreview.Converter
}

func BindService(in ServiceInputs) (out ServiceOutputs, err error) {
	if in.Router == nil {
		return ServiceOutputs{}, errors.New("domains.preview.service requires datastore router")
	}
	svc := store.New(store.Deps{
		Handle:      in.Router.For(store.OwnerID),
		Engine:      in.Engine,
		Blobs:       in.Blobs,
		Metadata:    in.Metadata,
		Watermarks:  in.Watermarks,
		ACL:         in.ACL,
		Sensitivity: in.Sensitivity,
		Enqueuer:    in.Enqueuer,
		RuntimeCfg:  in.RuntimeCfg,
		Cache:       in.Cache,
		Clock:       in.Clock,
	})
	return ServiceOutputs{
		Service:   svc,
		Converter: svc,
	}, nil
}

type EventsBridgeInputs struct {
	Service api.Service
	Events  domainevents.Dispatcher
}

func RegisterEventsBridge(in EventsBridgeInputs) error {
	if in.Service == nil {
		return errors.New("domains.preview.events-bridge requires preview service")
	}
	if svc, ok := in.Service.(*store.Service); ok && in.Events != nil {
		svc.SetEvents(in.Events)
	}
	return nil
}

type HTTPInputs struct {
	Routes        transport.Routes
	Service       api.Service
	Guard         httpapi.Guard
	Responder     transport.Responder
	PermCheck     httpapi.PlatformPermCheck
	Admission     admission.Policy
	PeerExtractor geoip.PeerExtractor
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	if svc, ok := in.Service.(*store.Service); ok && in.Events != nil {
		svc.SetEvents(in.Events)
	}
	return httpapi.Handlers{
		Service:       in.Service,
		Guard:         in.Guard,
		Responder:     in.Responder,
		PermCheck:     in.PermCheck,
		Admission:     in.Admission,
		PeerExtractor: in.PeerExtractor,
		Clock:         in.Clock,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Service       api.Service
	Enqueuer      jobs.Enqueuer
	RuntimeCfg    runtimecfg.Reader
	BlobUses      objectstore.BlobUsageSink
	Handlers      jobs.HandlerSink
	HeavyHandlers jobs.HandlerSink
	Schedules     jobs.ScheduleSink
	Listeners     domainevents.ListenerSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Service == nil {
		return errors.New("domains.preview.worker requires preview service")
	}
	if in.BlobUses != nil {
		if err := in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
			ID: "preview",
			ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
				return in.Service.ReferencedBlobHashes(ctx)
			},
		}); err != nil {
			return err
		}
	}
	if svc, ok := in.Service.(*store.Service); ok {
		if in.Handlers != nil {
			if err := in.Handlers.AddHandler(jobs.HandlerSpec{
				ID:    "preview.render",
				Queue: jobs.QueueGeneral,
				Kind:  "preview.render",
				Lease: 3 * time.Minute,
				Handle: func(ctx context.Context, job jobs.JobContext) error {
					return svc.HandleRenderJob(ctx, job.Payload)
				},
			}); err != nil {
				return err
			}
		}
		if in.HeavyHandlers != nil {
			if err := in.HeavyHandlers.AddHandler(jobs.HandlerSpec{
				ID:    "preview.artifact-evict",
				Queue: jobs.QueueHeavy,
				Kind:  "preview.artifact-evict",
				Lease: 10 * time.Minute,
				Handle: func(ctx context.Context, job jobs.JobContext) error {
					evicted, err := svc.EvictStaleArtifacts(ctx)
					if err != nil {
						return err
					}
					if job.SetResult != nil {
						// Summary metric persistence is informational after eviction rows are removed.
						_ = job.SetResult(ctx, map[string]any{"evictedArtifacts": evicted})
					}
					return nil
				},
			}); err != nil {
				return err
			}
		}
	}
	if in.Schedules != nil {
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "preview.artifact-evict-schedule",
			Queue:    jobs.QueueHeavy,
			Kind:     "preview.artifact-evict",
			Interval: time.Duration(cfgpkg.Defaults().ArtifactEvictIntervalHours) * time.Hour,
			IntervalProvider: func(ctx context.Context) time.Duration {
				cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
				return time.Duration(cfg.ArtifactEvictIntervalHours) * time.Hour
			},
		}); err != nil {
			return err
		}
	}
	if in.Listeners != nil {
		if svc, ok := in.Service.(*store.Service); ok {
			if err := in.Listeners.AddListener(domainevents.Listener{
				ID:         "preview.prewarm",
				EventTypes: []string{"node.created", "node.updated"},
				Handle: func(ctx context.Context, evt domainevents.Event) error {
					cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
					if !cfg.Enabled || !cfg.PrewarmOnUpload || cfg.ConversionStrategy == docpreview.StrategyClientOnly {
						return nil
					}
					sha, _ := evt.Payload["blobHash"].(string)
					name, _ := evt.Payload["name"].(string)
					mime, _ := evt.Payload["mimeType"].(string)
					if sha == "" {
						return nil
					}
					if cfg.OfficeClientPrefer && docpreview.SupportsClientNativeFormat(name) {
						return nil
					}
					return svc.EnqueueRenderForNode(ctx, evt.SpaceID, evt.NodeID, sha, name, mime)
				},
			}); err != nil {
				return err
			}
			if err := in.Listeners.AddListener(domainevents.Listener{
				ID:         "preview.purge-cleanup",
				EventTypes: []string{"node.purged"},
				Handle: func(ctx context.Context, evt domainevents.Event) error {
					sha, _ := evt.Payload["blobHash"].(string)
					if sha == "" {
						return nil
					}
					return svc.PurgeBySourceSHA(ctx, sha)
				},
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.preview.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(pmaint.Inspection(in.Router.For(store.OwnerID)))
}
