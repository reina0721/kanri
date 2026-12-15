// Package feedback owns user feedback submission, attachment management, and admin triage.
package feedback

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/httpapi"
	fmaint "github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.feedback.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.feedback.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

type PermissionSink interface {
	AddPermission(PermissionSpec) error
}

type PermissionInputs struct {
	Permissions PermissionSink
}

func RegisterPermissions(in PermissionInputs) error {
	if in.Permissions == nil {
		return errors.New("domains.feedback.permissions requires rbac permission sink")
	}
	for _, spec := range []PermissionSpec{
		{
			Code:        httpapi.PermFeedbackRead,
			Category:    "collaboration",
			Description: "Inspect user feedback tickets, replies, and attachments",
		},
		{
			Code:        httpapi.PermFeedbackWrite,
			Category:    "collaboration",
			Description: "Triage, reply to, update, and delete user feedback tickets",
		},
	} {
		if err := in.Permissions.AddPermission(spec); err != nil {
			return err
		}
	}
	return nil
}

type StoreInputs struct {
	Router        datastore.Router
	Blobs         store.BlobStore
	BlobGrants    store.BlobGrants
	Notifications store.NotificationDispatcher
	PermHolders   store.PermissionHolders
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

type StoreOutputs struct {
	Store   api.Store
	Summary api.SummaryProvider
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.feedback.store requires datastore router")
	}
	st := store.New(store.Deps{
		Handle:        in.Router.For(store.OwnerID),
		Blobs:         in.Blobs,
		BlobGrants:    in.BlobGrants,
		Notifications: in.Notifications,
		PermHolders:   in.PermHolders,
		Events:        in.Events,
		RuntimeCfg:    in.RuntimeCfg,
		Clock:         in.Clock,
	})
	return StoreOutputs{
		Store:   st,
		Summary: st,
	}, nil
}

type HTTPInputs struct {
	Routes       transport.Routes
	Store        api.Store
	Guard        httpapi.Guard
	Responder    transport.Responder
	Audit        audit.Recorder
	ProfileCards httpapi.ProfileCards
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:        in.Store,
		Guard:        in.Guard,
		Responder:    in.Responder,
		Audit:        in.Audit,
		ProfileCards: in.ProfileCards,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Store     api.Store
	Clock     clock.Source
	BlobUses  objectstore.BlobUsageSink
	Handlers  jobs.HandlerSink
	Schedules jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil || in.BlobUses == nil {
		return errors.New("domains.feedback.worker requires store and blob usage sink")
	}
	if err := in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "feedback",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Store.ReferencedBlobHashes(ctx)
		},
	}); err != nil {
		return err
	}
	if in.Handlers != nil {
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "feedback.retention-sweep",
			Queue: jobs.QueueGeneral,
			Kind:  "feedback.retention-sweep",
			Lease: 5 * time.Minute,
			Handle: func(ctx context.Context, job jobs.JobContext) error {
				res, err := in.Store.RunRetentionSweep(ctx, clock.Now(in.Clock).UTC().UnixMilli())
				if err != nil {
					return err
				}
				if job.SetResult != nil {
					_ = job.SetResult(ctx, map[string]any{
						"deletedTickets": res.DeletedTickets,
						"deletedReplies": res.DeletedReplies,
					})
				}
				return nil
			},
		}); err != nil {
			return err
		}
	}
	if in.Schedules != nil {
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "feedback-retention-sweep-schedule",
			Queue:    jobs.QueueGeneral,
			Kind:     "feedback.retention-sweep",
			Interval: 24 * time.Hour,
		}); err != nil {
			return err
		}
	}
	return nil
}

type CleanupInputs struct {
	Store api.Store
	Out   content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Store == nil || in.Out == nil {
		return errors.New("domains.feedback.cleanup requires store and cleanup sink")
	}
	cleanup := func(ctx context.Context, accountID string) error {
		return in.Store.CleanupAccount(ctx, accountID)
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               "feedback",
		AnonymizeAccount: cleanup,
		PurgeAccount:     cleanup,
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.feedback.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(fmaint.Inspection(in.Router.For(store.OwnerID)))
}
