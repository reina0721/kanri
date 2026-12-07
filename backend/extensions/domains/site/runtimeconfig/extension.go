// Package runtimeconfig exposes dynamic runtime configuration namespaces,
// immutable revision rollback, and deterministic feature flag evaluation.
package runtimeconfig

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/store"
)

type Guard = httpapi.Guard
type Schemas = schemas.Schemas

func NewSchemas() *Schemas {
	return schemas.NewSchemas()
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.runtimeconfig.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Router   datastore.Router
	HotCache hotcache.Factory
	Broker   realtime.Broker
	Clock    clock.Source
	Units    spi.UnitSink
}

type StoreOutputs struct {
	Reader runtimecfg.Reader
	Flags  runtimecfg.FlagEvaluator
	Store  api.Store
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.runtimeconfig.store requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	svc, err := store.NewService(store.Options{
		Backend:  store.NewDatastoreBackend(handle),
		HotCache: in.HotCache,
		Broker:   in.Broker,
		Clock:    in.Clock,
	})
	if err != nil {
		return StoreOutputs{}, err
	}
	handle.OnSwitch(svc.PurgeCaches)
	if in.Units != nil {
		if err := in.Units.Add(svc.Unit("domains.runtimeconfig.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{
		Reader: svc,
		Flags:  svc,
		Store:  svc,
	}, nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Schemas   *Schemas
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Routes == nil || in.Store == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.runtimeconfig.http requires routes, store, guard, and responder")
	}
	schemas := in.Schemas
	if schemas == nil {
		schemas = NewSchemas()
	}
	return httpapi.Handlers{
		Store:     in.Store,
		Schemas:   schemas,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type SecurityHeaderValues = struct {
	ContentTypeOptions string
	FrameOptions       string
	ReferrerPolicy     string
	HSTS               string
	PermissionsPolicy  string
}

type SecurityHeaderProvider = func(ctx context.Context) SecurityHeaderValues

type SecurityHeaderSink interface {
	AddSecurityHeaderProvider(SecurityHeaderProvider) error
}

type SecurityHeadersInputs struct {
	Reader runtimecfg.Reader
	Out    SecurityHeaderSink
}

func RegisterSecurityHeaders(in SecurityHeadersInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.security-headers requires security header sink")
	}
	return in.Out.AddSecurityHeaderProvider(func(ctx context.Context) SecurityHeaderValues {
		cfg, _, _ := api.LoadSecurityHeaders(ctx, in.Reader)
		if !cfg.Enabled {
			return SecurityHeaderValues{
				ContentTypeOptions: "off",
				FrameOptions:       "off",
				ReferrerPolicy:     "off",
				HSTS:               "off",
				PermissionsPolicy:  "off",
			}
		}
		return SecurityHeaderValues{
			FrameOptions:      cfg.FrameOptions,
			ReferrerPolicy:    cfg.ReferrerPolicy,
			HSTS:              cfg.HSTS,
			PermissionsPolicy: cfg.PermissionsPolicy,
		}
	})
}
