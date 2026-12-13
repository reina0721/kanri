// Package pats binds the Personal Access Token (PAT) identity domain extension leaf,
// providing fine-grained scoped API tokens, sessionguard.pat-resolver@1 verification,
// throttled async lastUsedAt tracking, data export, and account cleanup.
package pats

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/contributions"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/issuer"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/resolver"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/store"
)

type Guard = httpapi.Guard
type AccountDirectory = api.AccountDirectory
type AccountLifecycle = api.AccountLifecycle
type AccountRestrictions = api.AccountRestrictions

// PATResolverSink structurally matches the sessionguard.pat-resolver@1 contribution sink.
type PATResolverSink interface {
	AddPATResolver(access.PATResolver) error
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.pats.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.pats.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(config.SchemaSpec())
}

type StoreInputs struct {
	Router       datastore.Router
	HotCache     hotcache.Factory
	Accounts     AccountDirectory
	Lifecycle    AccountLifecycle
	Restrictions AccountRestrictions
	Clock        clock.Source
	Random       io.Reader
}

type StoreOutputs struct {
	Store api.Store
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	st, err := store.NewPATStoreWithRestrictions(handle, in.HotCache, in.Accounts, in.Lifecycle, in.Restrictions, in.Clock, in.Random)
	if err != nil {
		return StoreOutputs{}, err
	}
	if handle != nil {
		handle.OnSwitch(st.PurgeCaches)
	}
	return StoreOutputs{Store: st}, nil
}

type ResolverInputs struct {
	Units        spi.UnitSink
	Store        api.Store
	Router       datastore.Router
	HotCache     hotcache.Factory
	RuntimeCfg   runtimecfg.Reader
	Clock        clock.Source
	Broker       realtime.Broker
	Logger       *slog.Logger
	PATResolvers PATResolverSink
}

type ResolverOutputs struct {
	Invalidator api.CacheInvalidator
}

func RegisterResolver(in ResolverInputs) (out ResolverOutputs, err error) {
	res, err := resolver.New(resolver.Options{
		Store:      in.Store,
		HotCache:   in.HotCache,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
		Broker:     in.Broker,
		Logger:     in.Logger,
	})
	if err != nil {
		return ResolverOutputs{}, err
	}
	if in.Router != nil {
		if handle := in.Router.For(store.OwnerID); handle != nil {
			handle.OnSwitch(res.Purge)
		}
	}
	if in.Units != nil {
		if err := in.Units.Add(res.Unit("domains.pats.resolver")); err != nil {
			return ResolverOutputs{}, err
		}
	}
	if in.PATResolvers != nil {
		if err := in.PATResolvers.AddPATResolver(res.ResolverFunc()); err != nil {
			return ResolverOutputs{}, err
		}
	}
	return ResolverOutputs{Invalidator: res}, nil
}

type RouteInputs struct {
	Routes      transport.Routes
	Store       api.Store
	Invalidator api.CacheInvalidator
	RuntimeCfg  runtimecfg.Reader
	Guard       Guard
	Responder   transport.Responder
	Audit       audit.Recorder
	Admission   admission.Policy
	Clock       clock.Source
	Random      io.Reader
}

func RegisterHTTP(in RouteInputs) error {
	return httpapi.Handlers{
		Store:       in.Store,
		Invalidator: in.Invalidator,
		RuntimeCfg:  in.RuntimeCfg,
		Guard:       in.Guard,
		Responder:   in.Responder,
		Audit:       in.Audit,
		Admission:   in.Admission,
		Clock:       in.Clock,
		Random:      in.Random,
	}.Register(in.Routes)
}

type ExportInputs struct {
	Store   api.Store
	Sources content.ExportSink
}

func RegisterExport(in ExportInputs) error {
	if in.Sources == nil {
		return errors.New("domains.pats.export requires export source sink")
	}
	return in.Sources.AddExportSource(contributions.NewExportSource(in.Store))
}

type IssuerInputs struct {
	Store       api.Store
	Invalidator api.CacheInvalidator
	RuntimeCfg  runtimecfg.Reader
	Audit       audit.Recorder
	Clock       clock.Source
	Random      io.Reader
}

type IssuerOutputs struct {
	Issuer  api.Issuer
	Revoker api.Revoker
}

type accountRevoker struct {
	store       api.Store
	invalidator api.CacheInvalidator
}

func (r accountRevoker) RevokeAllForAccount(ctx context.Context, accountID string) error {
	hashes, err := r.store.CleanupAccountData(ctx, accountID)
	if err != nil {
		return err
	}
	if r.invalidator != nil {
		for _, h := range hashes {
			r.invalidator.InvalidateHash(h)
		}
	}
	return nil
}

func BindIssuer(in IssuerInputs) (out IssuerOutputs, err error) {
	if in.Store == nil {
		return IssuerOutputs{}, errors.New("domains.pats.issuer requires pats.store")
	}
	return IssuerOutputs{
		Issuer: issuer.New(issuer.Options{
			Store:      in.Store,
			RuntimeCfg: in.RuntimeCfg,
			Audit:      in.Audit,
			Clock:      in.Clock,
			Random:     in.Random,
		}),
		Revoker: accountRevoker{store: in.Store, invalidator: in.Invalidator},
	}, nil
}

type CleanupInputs struct {
	Store       api.Store
	Invalidator api.CacheInvalidator
	Hooks       content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Hooks == nil {
		return errors.New("domains.pats.cleanup requires account cleanup sink")
	}
	return in.Hooks.AddCleanupHook(contributions.NewCleanupHook(in.Store, in.Invalidator))
}
