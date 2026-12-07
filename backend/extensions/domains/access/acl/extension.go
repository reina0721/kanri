// Package acl owns fine-grained space, folder, and file access control rules,
// inheritance barriers, implicit path traversal, permission presets, and diagnostics.
package acl

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/httpapi"
	amaint "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/store"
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
	Teams        store.TeamsMembership
	Cache        hotcache.Factory
	Realtime     realtime.Publisher
	Clock        clock.Source
}

type StoreOutputs struct {
	Store     api.Store
	Evaluator api.Evaluator
	Lifecycle api.SpaceLifecycle
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	st, err := store.New(in.Database, in.Transactions, in.Teams, in.Cache, in.Realtime, in.Clock)
	if err != nil {
		return StoreOutputs{}, err
	}
	return StoreOutputs{Store: st, Evaluator: st, Lifecycle: st}, nil
}

type HTTPInputs struct {
	Routes     transport.Routes
	Store      api.Store
	Evaluator  api.Evaluator
	NodeLookup httpapi.NodeLookup
	PermCheck  httpapi.PlatformPermCheck
	Guard      httpapi.Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	Clock      clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:      in.Store,
		Evaluator:  in.Evaluator,
		NodeLookup: in.NodeLookup,
		PermCheck:  in.PermCheck,
		Guard:      in.Guard,
		Responder:  in.Responder,
		Audit:      in.Audit,
		Admission:  in.Admission,
		Clock:      in.Clock,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(amaint.Inspection(in.Connection))
}

type CleanupInputs struct {
	Store api.Store
	Out   content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID: "acl",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			_, err := in.Store.RevokeDirectRulesForAccount(ctx, accountID, clock.Now(nil).UnixMilli())
			return err
		},
	})
}
