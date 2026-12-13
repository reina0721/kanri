// Package assistant wires Kanri's optional ACL-isolated hybrid semantic search
// and RAG AI knowledge engine.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/service"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/store"
)

type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

type PermissionSink interface {
	AddPermission(PermissionSpec) error
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.ai.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type PermissionsInputs struct {
	Permissions PermissionSink
}

func RegisterPermissions(in PermissionsInputs) error {
	if in.Permissions == nil {
		return nil
	}
	for _, spec := range []PermissionSpec{
		{Code: "admin.ai.read", Category: "ai", Description: "View AI knowledge engine index status, provider settings, and token usage"},
		{Code: "admin.ai.write", Category: "ai", Description: "Probe AI providers and trigger knowledge base vector reindexing"},
	} {
		if err := in.Permissions.AddPermission(spec); err != nil {
			return err
		}
	}
	return nil
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.ai.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type EngineInputs struct {
	Router     datastore.Router
	Blobs      api.BlobStore
	Metadata   api.MetadataReader
	ACL        api.ACLEvaluator
	SafeHTTP   httpapi.SafeHTTPClient
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type EngineOutputs struct {
	Store      api.Store
	Service    api.Service
	PublicInfo api.PublicInfoReader
}

func BindEngine(in EngineInputs) (out EngineOutputs, err error) {
	if in.Router == nil {
		return EngineOutputs{}, errors.New("domains.ai.engine requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID))
	svc := service.New(service.Service{
		Store:      st,
		Blobs:      in.Blobs,
		Metadata:   in.Metadata,
		ACL:        in.ACL,
		Outbound:   httpapi.AdaptSafeHTTP(in.SafeHTTP),
		Enqueuer:   in.Enqueuer,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
	})
	return EngineOutputs{
		Store:      st,
		Service:    svc,
		PublicInfo: svc,
	}, nil
}

type WorkersInputs struct {
	Service       api.Service
	RuntimeCfg    runtimecfg.Reader
	Listeners     domainevents.ListenerSink
	Handlers      jobs.HandlerSink
	HeavyHandlers jobs.HandlerSink
}

func RegisterWorkers(in WorkersInputs) error {
	if in.Service == nil {
		return nil
	}
	if in.Listeners != nil {
		if err := in.Listeners.AddListener(domainevents.Listener{
			ID: "ai.assistant.indexer",
			Handle: func(ctx context.Context, evt domainevents.Event) error {
				if !cfgpkg.Load(ctx, in.RuntimeCfg).Enabled {
					return nil
				}
				switch evt.Type {
				case "node.created", "node.updated", "node.moved", "node.restored":
					return in.Service.EnqueueIndexNode(ctx, evt.SpaceID, evt.NodeID)
				case "node.deleted", "node.purged":
					return in.Service.EnqueueDeleteNode(ctx, evt.SpaceID, evt.NodeID)
				case "space.archived":
					return in.Service.DeleteSpace(ctx, evt.SpaceID)
				}
				return nil
			},
		}); err != nil {
			return err
		}
	}
	if in.Handlers != nil {
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "ai.index-node",
			Queue: jobs.QueueGeneral,
			Kind:  "ai.index-node",
			Lease: 2 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return in.Service.HandleNodeJob(ctx, job.Payload, false)
			},
		}); err != nil {
			return err
		}
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "ai.delete-node",
			Queue: jobs.QueueGeneral,
			Kind:  "ai.delete-node",
			Lease: time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return in.Service.HandleNodeJob(ctx, job.Payload, true)
			},
		}); err != nil {
			return err
		}
	}
	if in.HeavyHandlers != nil {
		if err := in.HeavyHandlers.AddHandler(jobs.HandlerSpec{
			ID:    "ai.reindex",
			Queue: jobs.QueueHeavy,
			Kind:  "ai.reindex",
			Lease: 30 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				var p struct {
					SpaceID string `json:"spaceId"`
				}
				_ = json.Unmarshal(job.Payload, &p)
				_, err := in.Service.ReindexAll(ctx, strings.TrimSpace(p.SpaceID))
				return err
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

type HTTPInputs struct {
	Service    api.Service
	Store      api.Store
	Guard      httpapi.Guard
	Responder  transport.Responder
	PermCheck  httpapi.PlatformPermCheck
	Enqueuer   jobs.Enqueuer
	Audit      audit.Recorder
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
	Routes     transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Service:    in.Service,
		Store:      in.Store,
		Guard:      in.Guard,
		Responder:  in.Responder,
		PermCheck:  in.PermCheck,
		Enqueuer:   in.Enqueuer,
		Audit:      in.Audit,
		Clock:      in.Clock,
		RuntimeCfg: in.RuntimeCfg,
	}.Register(in.Routes)
}
