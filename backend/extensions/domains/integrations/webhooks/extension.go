// Package webhooks owns space-scoped and global event webhook subscriptions,
// Standard Webhooks HMAC signing, SSRF-protected outbound delivery, retries, and logs.
package webhooks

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
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/http/outbound"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/httpapi"
	wmaint "github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.webhooks.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.webhooks.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Units      spi.UnitSink
	Router     datastore.Router
	HTTPClient outbound.SafeHTTPClient
	ACL        store.ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Cache      hotcache.Factory
	Clock      clock.Source
	Broker     realtime.Broker
	Cipher     secrets.EnvelopeCipher
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.webhooks.store requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	st := store.New(store.Deps{
		Handle:     handle,
		Sender:     outbound.Sender{Client: in.HTTPClient},
		ACL:        in.ACL,
		Enqueuer:   in.Enqueuer,
		RuntimeCfg: in.RuntimeCfg,
		Cache:      in.Cache,
		Clock:      in.Clock,
		Broker:     in.Broker,
		Cipher:     in.Cipher,
	})
	handle.OnSwitch(st.PurgeCaches)
	if in.Units != nil && in.Broker != nil {
		if err := in.Units.Add(st.Unit("domains.webhooks.store")); err != nil {
			return nil, err
		}
	}
	return st, nil
}

type WorkerInputs struct {
	Store     api.Store
	Listeners domainevents.ListenerSink
	Handlers  jobs.HandlerSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil {
		return errors.New("domains.webhooks.worker requires webhook store")
	}
	if in.Listeners != nil {
		if err := in.Listeners.AddListener(domainevents.Listener{
			ID:         "webhook.fanout",
			EventTypes: nil, // wildcard: evaluate subscription filters per event
			Handle: func(ctx context.Context, evt domainevents.Event) error {
				return in.Store.HandleDomainEvent(ctx, evt)
			},
		}); err != nil {
			return err
		}
	}
	if in.Handlers != nil {
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "webhook.deliver",
			Queue: jobs.QueueGeneral,
			Kind:  "webhook.deliver",
			Lease: 2 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				return in.Store.ExecuteDeliveryJob(ctx, job.Payload)
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Rotators  secrets.EnvelopeRotatorSink
	Store     api.Store
	PermCheck httpapi.PlatformPermCheck
	Guard     httpapi.Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Rotators != nil {
		if rot, ok := in.Store.(interface {
			RotateEnvelopes(context.Context) (secrets.RotationResult, error)
		}); ok {
			if err := in.Rotators.AddRotator(secrets.EnvelopeRotator{
				ID:     "webhooks",
				Rotate: rot.RotateEnvelopes,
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
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.webhooks.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(wmaint.Inspection(in.Router.For(store.OwnerID)))
}
