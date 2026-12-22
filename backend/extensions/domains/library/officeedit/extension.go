// Package officeedit orchestrates pluggable external online Office editing
// sessions, automatic read-only fallback, checkout lock lifecycle, and
// versioned callback writeback with conflict protection.
package officeedit

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/httpapi"
	omaint "github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.officeedit.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.officeedit.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type ProviderBridgeInputs struct {
	RuntimeCfg runtimecfg.Reader
	Providers  doceditor.SettingsProviderSink
}

func RegisterProviderBridge(in ProviderBridgeInputs) error {
	if in.Providers == nil {
		return errors.New("domains.officeedit.provider-bridge requires doceditor settings provider sink")
	}
	return in.Providers.AddSettingsProvider(doceditor.SettingsProvider{
		ID: "officeedit-runtimecfg",
		Load: func(ctx context.Context) (doceditor.RuntimeSettings, bool, error) {
			if in.RuntimeCfg == nil {
				return doceditor.RuntimeSettings{}, false, nil
			}
			return cfgpkg.Load(ctx, in.RuntimeCfg), true, nil
		},
	})
}

type ServiceInputs struct {
	Router        datastore.Router
	Provider      doceditor.Provider
	RuntimeCfg    runtimecfg.Reader
	ACL           store.ACLEvaluator
	PolicyEval    store.PolicyEvaluator
	Metadata      store.MetadataReader
	Sensitivity   store.SensitivityResolver
	Retention     store.RetentionGuard
	LockChecker   store.LockChecker
	LockCoord     store.LockCoordinator
	Blobs         store.BlobStore
	BlobGrants    store.BlobGrants
	VersionWriter store.VersionWriter
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

type ServiceOutputs struct {
	Service    api.Service
	PublicInfo api.PublicInfoReader
}

func BindService(in ServiceInputs) (out ServiceOutputs, err error) {
	if in.Router == nil {
		return ServiceOutputs{}, errors.New("domains.officeedit.service requires datastore router")
	}
	svc := store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		Provider:      in.Provider,
		RuntimeCfg:    in.RuntimeCfg,
		ACL:           in.ACL,
		PolicyEval:    in.PolicyEval,
		Metadata:      in.Metadata,
		Sensitivity:   in.Sensitivity,
		Retention:     in.Retention,
		LockChecker:   in.LockChecker,
		LockCoord:     in.LockCoord,
		Blobs:         in.Blobs,
		BlobGrants:    in.BlobGrants,
		VersionWriter: in.VersionWriter,
		Events:        in.Events,
		Clock:         in.Clock,
	})
	return ServiceOutputs{
		Service:    svc,
		PublicInfo: svc,
	}, nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Service   api.Service
	Guard     httpapi.Guard
	Responder transport.Responder
	PermCheck httpapi.PlatformPermCheck
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Service:   in.Service,
		Guard:     in.Guard,
		Responder: in.Responder,
		PermCheck: in.PermCheck,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.officeedit.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(omaint.Inspection(in.Router.For(store.OwnerID)))
}
