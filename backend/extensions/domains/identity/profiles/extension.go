// Package profiles owns employee/user display profiles, username reservations,
// UI/editor preferences, and card caching for Kanri.
package profiles

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/httpapi"
	pmaint "github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetups(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.profiles.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SeedInputs struct {
	Router datastore.Router
}

type SeedOutputs struct {
	Seed api.Registration
}

func RegisterSeed(in SeedInputs) (out SeedOutputs, err error) {
	if in.Router == nil {
		return SeedOutputs{}, errors.New("domains.profiles.seed requires datastore router")
	}
	return SeedOutputs{Seed: store.Registration{Handle: in.Router.For(store.OwnerID)}}, nil
}

type NamesInputs struct {
	Router datastore.Router
}

type NamesOutputs struct {
	Names          api.Names
	UsernameLookup api.UsernameLookup
}

func RegisterNames(in NamesInputs) (out NamesOutputs, err error) {
	if in.Router == nil {
		return NamesOutputs{}, errors.New("domains.profiles.names requires datastore router")
	}
	ns := store.NameStore{Handle: in.Router.For(store.OwnerID)}
	return NamesOutputs{Names: ns, UsernameLookup: ns}, nil
}

type PublicInputs struct {
	Units  spi.UnitSink
	Router datastore.Router
	Cache  hotcache.Factory
	Clock  clock.Source
	Broker realtime.Broker
}

type PublicOutputs struct {
	Cards           api.Cards
	Preferences     api.Preferences
	CardInvalidator api.CardInvalidator
}

func BindPublic(in PublicInputs) (out PublicOutputs, err error) {
	if in.Router == nil {
		return PublicOutputs{}, errors.New("domains.profiles.public requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	ps, err := store.NewPublicStoreWithBroker(handle, in.Cache, in.Clock, in.Broker)
	if err != nil {
		return PublicOutputs{}, err
	}
	handle.OnSwitch(ps.PurgeCaches)
	if in.Units != nil && in.Broker != nil {
		if err := in.Units.Add(ps.Unit("domains.profiles.public")); err != nil {
			return PublicOutputs{}, err
		}
	}
	return PublicOutputs{Cards: ps, Preferences: ps, CardInvalidator: ps}, nil
}

type OperationsInputs struct {
	Router        datastore.Router
	Accounts      store.AccountsDirectory
	AccountStatus store.AccountStatusDirectory
	Teams         store.TeamsMembership
	UserRoles     store.RBACUserRoles
	Cards         api.CardInvalidator
	Clock         clock.Source
}

type OperationsOutputs struct {
	Operations api.Store
	IPRegion   api.ActiveRegionRecorder
}

func BindOperations(in OperationsInputs) (out OperationsOutputs, err error) {
	if in.Router == nil {
		return OperationsOutputs{}, errors.New("domains.profiles.operations requires datastore router")
	}
	ops := &store.OperationsStore{
		Handle:        in.Router.For(store.OwnerID),
		Accounts:      in.Accounts,
		AccountStatus: in.AccountStatus,
		Teams:         in.Teams,
		UserRoles:     in.UserRoles,
		Invalidator:   in.Cards,
		Clock:         in.Clock,
	}
	return OperationsOutputs{Operations: ops, IPRegion: ops}, nil
}

type HTTPInputs struct {
	Routes     transport.Routes
	Operations api.Store
	Names      api.Names
	Cards      api.Cards
	BlobRouter objectstore.Router
	RuntimeCfg runtimecfg.Reader
	Decisions  httpapi.Guard
	PermCheck  httpapi.PlatformPermCheck
	Responder  transport.Responder
	Audit       audit.Recorder
	Admission   admission.Policy
	Clock       clock.Source
	RealtimeHub interface{ ActiveConnections() int }
}

func BindRoutes(in HTTPInputs) (out api.MeProvider, err error) {
	var presence httpapi.PresenceReader
	if p, ok := in.RealtimeHub.(httpapi.PresenceReader); ok {
		presence = p
	}
	h := httpapi.Handlers{
		Store:      in.Operations,
		Names:      in.Names,
		Cards:      in.Cards,
		BlobRouter: in.BlobRouter,
		RuntimeCfg: in.RuntimeCfg,
		Guard:      in.Decisions,
		PermCheck:  in.PermCheck,
		Responder:  in.Responder,
		Audit:      in.Audit,
		Admission:  in.Admission,
		Clock:      in.Clock,
		Presence:   presence,
	}
	if err := h.Register(in.Routes); err != nil {
		return nil, err
	}
	return h, nil
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil {
		return errors.New("domains.profiles.index-inspections requires datastore router")
	}
	return in.Out.AddInspection(pmaint.Inspection(in.Router.For(store.OwnerID)))
}

type CleanupInputs struct {
	Router     datastore.Router
	BlobRouter objectstore.Router
	Cards      api.CardInvalidator
	Clock      clock.Source
	Out        content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil {
		return errors.New("domains.profiles.cleanup requires datastore router")
	}
	hook := store.CleanupHook{
		Handle:      in.Router.For(store.OwnerID),
		BlobRouter:  in.BlobRouter,
		Invalidator: in.Cards,
		Clock:       in.Clock,
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               hook.HookID(),
		AnonymizeAccount: hook.AnonymizeAccount,
		PurgeAccount:     hook.PurgeAccount,
	})
}
