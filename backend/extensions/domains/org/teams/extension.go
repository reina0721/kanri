// Package teams owns company departments, project groups, hierarchical team
// trees, and cached account-to-team membership resolution.
package teams

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/httpapi"
	tmaint "github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.teams.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Units  spi.UnitSink
	Router datastore.Router
	Cache  hotcache.Factory
	Clock  clock.Source
	Broker realtime.Broker
}

type StoreOutputs struct {
	Store          api.Store
	Membership     api.Membership
	DirectorySync  api.DirectorySync
	MemberAssigner api.MemberAssigner
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.teams.store requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	st, err := store.NewWithBroker(handle, in.Cache, in.Clock, in.Broker)
	if err != nil {
		return StoreOutputs{}, err
	}
	handle.OnSwitch(st.PurgeCaches)
	if in.Units != nil && in.Broker != nil {
		if err := in.Units.Add(st.Unit("domains.teams.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{Store: st, Membership: st, DirectorySync: st, MemberAssigner: st}, nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Guard     httpapi.Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.teams.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(tmaint.Inspection(in.Router.For(store.OwnerID)))
}

type CleanupInputs struct {
	Store api.Store
	Out   content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	cleanup := func(ctx context.Context, accountID string) error {
		return in.Store.CleanupAccount(ctx, accountID, clock.Now(nil).UnixMilli())
	}
	var inspect func(ctx context.Context, accountID string) (content.AccountImpact, error)
	if counter, ok := in.Store.(interface {
		CountAccountTeams(ctx context.Context, accountID string) (int64, error)
	}); ok {
		inspect = func(ctx context.Context, accountID string) (content.AccountImpact, error) {
			cnt, err := counter.CountAccountTeams(ctx, accountID)
			if err != nil {
				return content.AccountImpact{}, err
			}
			return content.AccountImpact{
				Domain: "teams",
				Counts: map[string]int64{"teamCount": cnt},
			}, nil
		}
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               "teams",
		AnonymizeAccount: cleanup,
		PurgeAccount:     cleanup,
		InspectImpact:    inspect,
	})
}
