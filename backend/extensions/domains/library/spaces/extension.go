// Package spaces owns Kanri knowledge spaces, stable-ID folder/file trees,
// immutable file versions, line-level text diffs, trash recovery, controlled shares,
// and the atomic desktop sync engine.
package spaces

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/httpapi"
	smaint "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetup(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}

type NodeLookupInputs struct {
	Database dbconn.Connection
}

func BindNodeLookup(in NodeLookupInputs) (out api.NodeLookup, err error) {
	return store.NewNodeLookup(in.Database), nil
}

type StoreInputs struct {
	Database     dbconn.Connection
	Transactions transaction.Transactor
	Blobs        store.BlobStore
	BlobGrants   store.BlobGrants
	ACL          store.ACLEvaluator
	ACLLifecycle store.ACLLifecycle
	Realtime     realtime.Publisher
	Clock        clock.Source
}

type StoreOutputs struct {
	Store      api.Store
	SyncEngine api.SyncEngine
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	st := store.New(in.Database, in.Transactions, in.Blobs, in.BlobGrants, in.ACL, in.ACLLifecycle, in.Realtime, in.Clock)
	return StoreOutputs{Store: st, SyncEngine: st}, nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Guard     httpapi.Guard
	Responder transport.Responder
	PermCheck httpapi.PlatformPermCheck
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		PermCheck: in.PermCheck,
		Guard:     in.Guard,
		Responder: in.Responder,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type MaintenanceOpsInputs struct {
	Database     dbconn.Connection
	ACLLifecycle store.ACLLifecycle
}

func BindMaintenanceOps(in MaintenanceOpsInputs) (out api.MaintenanceOps, err error) {
	return store.NewMaintenanceOps(in.Database, in.ACLLifecycle), nil
}

type WorkerInputs struct {
	Ops       api.MaintenanceOps
	Clock     clock.Source
	BlobUses  objectstore.BlobUsageSink
	Handlers  jobs.HandlerSink
	Schedules jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if err := in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "spaces",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Ops.ReferencedBlobHashes(ctx)
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "spaces.trash-purge",
		Queue: jobs.QueueHeavy,
		Kind:  "spaces.trash-purge",
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, _ jobs.JobContext) error {
			_, err := in.Ops.PurgeExpiredTrash(ctx, clock.Now(in.Clock).UnixMilli())
			return err
		},
	}); err != nil {
		return err
	}
	return in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "spaces.trash-purge-schedule",
		Queue:    jobs.QueueHeavy,
		Kind:     "spaces.trash-purge",
		Interval: 6 * time.Hour,
	})
}

type IndexInspectionInputs struct {
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(smaint.Inspection(in.Connection))
}
