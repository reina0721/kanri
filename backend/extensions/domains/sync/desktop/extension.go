// Package desktop wires the Windows/desktop folder synchronization domain.
package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/httpapi"
	syncmaint "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.sync.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.sync.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router     datastore.Router
	Clock      clock.Source
	Realtime   realtime.Publisher
	RuntimeCfg runtimecfg.Reader
}

type StoreOutputs struct {
	Store api.Store
	Wiper api.OffboardWiper
}

type offboardWiper struct {
	st         *store.Store
	rt         realtime.Publisher
	runtimeCfg runtimecfg.Reader
}

func (w offboardWiper) WipeAllClientsForAccount(ctx context.Context, accountID string, remoteWipe bool, now int64) error {
	if err := w.st.WipeAllClientsForAccount(ctx, accountID, remoteWipe, now); err != nil {
		return err
	}
	if w.rt != nil && accountID != "" {
		cfg := cfgpkg.Load(ctx, w.runtimeCfg)
		if payload, err := json.Marshal(map[string]any{
			"clientId":   "",
			"remoteWipe": remoteWipe,
			"wipePolicy": cfg.RemoteWipePolicy,
			"revokedAt":  now,
		}); err == nil {
			// Best-effort realtime notification; desktop clients also fail-closed on next API/heartbeat request.
			_ = realtime.PublishUser(ctx, w.rt, accountID, "sync.client_revoked", payload)
		}
	}
	return nil
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.sync.store requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID))
	return StoreOutputs{
		Store: st,
		Wiper: offboardWiper{st: st, rt: in.Realtime, runtimeCfg: in.RuntimeCfg},
	}, nil
}

type HTTPInputs struct {
	Store         api.Store
	Engine        api.SyncEngine
	Blobs         api.BlobUploader
	PATIssuer     api.PATIssuer
	ProfileCards  api.ProfileCards
	SpaceLookup   api.SpaceLookup
	Realtime      realtime.Publisher
	Guard         httpapi.Guard
	Responder     transport.Responder
	PermCheck     httpapi.PlatformPermCheck
	Audit         audit.Recorder
	Admission     admission.Policy
	Clock         clock.Source
	Random        io.Reader
	DLP           httpapi.DLPEvaluator
	ACL           httpapi.ACLEvaluator
	PeerExtractor geoip.PeerExtractor
	RuntimeCfg    runtimecfg.Reader
	SafeHTTP      httpapi.HTTPDoer
	Routes        transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	var resolver *httpapi.ReleaseResolver
	if in.SafeHTTP != nil {
		resolver = httpapi.NewReleaseResolver(in.SafeHTTP)
	}
	return httpapi.Handlers{
		Store:         in.Store,
		Engine:        in.Engine,
		Blobs:         in.Blobs,
		PATIssuer:     in.PATIssuer,
		ProfileCards:  in.ProfileCards,
		SpaceLookup:   in.SpaceLookup,
		Realtime:      in.Realtime,
		Guard:         in.Guard,
		Responder:     in.Responder,
		PermCheck:     in.PermCheck,
		Audit:         in.Audit,
		Admission:     in.Admission,
		Clock:         in.Clock,
		Random:        in.Random,
		DLP:           in.DLP,
		ACL:           in.ACL,
		PeerExtractor: in.PeerExtractor,
		RuntimeCfg:    in.RuntimeCfg,
		SafeHTTP:      in.SafeHTTP,
		Releases:      resolver,
	}.Register(in.Routes)
}

type CleanupInputs struct {
	Router     datastore.Router
	Clock      clock.Source
	Realtime   realtime.Publisher
	RuntimeCfg runtimecfg.Reader
	Cleanup    content.CleanupSink
}

type softDeleteSyncPolicy struct {
	RevokeSyncClients     bool `json:"softDeleteRevokeSyncClients"`
	RemoteWipeSyncClients bool `json:"softDeleteRemoteWipeSyncClients"`
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil {
		return errors.New("domains.sync.cleanup requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID))
	wiper := offboardWiper{st: st, rt: in.Realtime, runtimeCfg: in.RuntimeCfg}
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID: "sync",
		OnSoftDelete: func(ctx context.Context, accountID string) error {
			def := softDeleteSyncPolicy{RevokeSyncClients: true, RemoteWipeSyncClients: false}
			pol, _, err := runtimecfg.Load(ctx, in.RuntimeCfg, "security.login", def)
			if err != nil {
				pol = def
			}
			if !pol.RevokeSyncClients {
				return nil
			}
			return wiper.WipeAllClientsForAccount(ctx, accountID, pol.RemoteWipeSyncClients, clock.Now(in.Clock).UnixMilli())
		},
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			return wiper.WipeAllClientsForAccount(ctx, accountID, false, clock.Now(in.Clock).UnixMilli())
		},
		PurgeAccount: func(ctx context.Context, accountID string) error {
			if err := wiper.WipeAllClientsForAccount(ctx, accountID, true, clock.Now(in.Clock).UnixMilli()); err != nil {
				return err
			}
			return st.PurgeAccountClients(ctx, accountID)
		},
		InspectImpact: func(ctx context.Context, accountID string) (content.AccountImpact, error) {
			clients, err := st.ListClientsForAccount(ctx, accountID, false)
			if err != nil {
				return content.AccountImpact{}, err
			}
			return content.AccountImpact{
				Domain: "sync",
				Counts: map[string]int64{"syncClients": int64(len(clients))},
			}, nil
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil {
		return errors.New("domains.sync.index-inspections requires datastore router")
	}
	return in.Out.AddInspection(syncmaint.Inspection(in.Router.For(store.OwnerID)))
}
