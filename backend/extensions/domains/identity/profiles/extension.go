// Package profiles owns employee/user display profiles, username reservations,
// UI/editor preferences, and card caching for Kanri.
package profiles

import (
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/httpapi"
	pmaint "github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetups(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}

type SeedInputs struct {
	Database dbconn.Connection
}

type SeedOutputs struct {
	Seed api.Registration
}

func RegisterSeed(in SeedInputs) (out SeedOutputs, err error) {
	return SeedOutputs{Seed: store.Registration{Database: in.Database}}, nil
}

type NamesInputs struct {
	Database dbconn.Connection
}

type NamesOutputs struct {
	Names          api.Names
	UsernameLookup api.UsernameLookup
}

func RegisterNames(in NamesInputs) (out NamesOutputs, err error) {
	ns := store.NameStore{Database: in.Database}
	return NamesOutputs{Names: ns, UsernameLookup: ns}, nil
}

type PublicInputs struct {
	Database dbconn.Connection
	Cache    hotcache.Factory
	Clock    clock.Source
}

type PublicOutputs struct {
	Cards           api.Cards
	Preferences     api.Preferences
	CardInvalidator api.CardInvalidator
}

func BindPublic(in PublicInputs) (out PublicOutputs, err error) {
	ps, err := store.NewPublicStore(in.Database, in.Cache, in.Clock)
	if err != nil {
		return PublicOutputs{}, err
	}
	return PublicOutputs{Cards: ps, Preferences: ps, CardInvalidator: ps}, nil
}

type OperationsInputs struct {
	Database dbconn.Connection
	Accounts store.AccountsDirectory
	Cards    api.CardInvalidator
	Clock    clock.Source
}

type OperationsOutputs struct {
	Operations api.Store
	IPRegion   api.ActiveRegionRecorder
}

func BindOperations(in OperationsInputs) (out OperationsOutputs, err error) {
	ops := &store.OperationsStore{
		Database:    in.Database,
		Accounts:    in.Accounts,
		Invalidator: in.Cards,
		Clock:       in.Clock,
	}
	return OperationsOutputs{Operations: ops, IPRegion: ops}, nil
}

type HTTPInputs struct {
	Routes     transport.Routes
	Operations api.Store
	Names      api.Names
	Decisions  httpapi.Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	Clock      clock.Source
}

func BindRoutes(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Operations,
		Names:     in.Names,
		Guard:     in.Decisions,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(pmaint.Inspection(in.Connection))
}

type CleanupInputs struct {
	Database dbconn.Connection
	Cards    api.CardInvalidator
	Clock    clock.Source
	Out      content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	hook := store.CleanupHook{
		Database:    in.Database,
		Invalidator: in.Cards,
		Clock:       in.Clock,
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               hook.HookID(),
		AnonymizeAccount: hook.AnonymizeAccount,
	})
}
