// Package teams owns company departments, project groups, hierarchical team
// trees, and cached account-to-team membership resolution.
package teams

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/httpapi"
	tmaint "github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetup(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}

type StoreInputs struct {
	Database     dbconn.Connection
	Transactions transaction.Transactor
	Cache        hotcache.Factory
	Clock        clock.Source
}

type StoreOutputs struct {
	Store      api.Store
	Membership api.Membership
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	st, err := store.New(in.Database, in.Transactions, in.Cache, in.Clock)
	if err != nil {
		return StoreOutputs{}, err
	}
	return StoreOutputs{Store: st, Membership: st}, nil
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
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(tmaint.Inspection(in.Connection))
}

type CleanupInputs struct {
	Store api.Store
	Out   content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID: "teams",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			return in.Store.CleanupAccount(ctx, accountID, clock.Now(nil).UnixMilli())
		},
	})
}
