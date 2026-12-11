// Package notifications owns in-app notification inbox, user channel preferences,
// push device subscriptions, enterprise IM bot channels, and async multi-channel dispatch.
package notifications

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/httpapi"
	nmaint "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.notifications.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.notifications.schema requires runtimecfg schema sink")
	}
	if err := in.Schemas.AddSchema(cfgpkg.Schema()); err != nil {
		return err
	}
	return in.Schemas.AddSchema(cfgpkg.PushSchema())
}

type PushBridgeInputs struct {
	RuntimeCfg runtimecfg.Reader
	Providers  push.SettingsProviderSink
}

func RegisterPushBridge(in PushBridgeInputs) error {
	if in.Providers == nil {
		return errors.New("domains.notifications.push-bridge requires push settings provider sink")
	}
	return in.Providers.AddSettingsProvider(push.SettingsProvider{
		ID: "notifications-push",
		Load: func(ctx context.Context) (push.RuntimeSettings, bool, error) {
			if in.RuntimeCfg == nil {
				return push.RuntimeSettings{}, false, nil
			}
			s := cfgpkg.LoadPush(ctx, in.RuntimeCfg)
			return cfgpkg.ToPushRuntimeSettings(s), true, nil
		},
	})
}

type StoreInputs struct {
	Router     datastore.Router
	Realtime   realtime.Publisher
	Mail       store.MailDelivery
	Push       push.Delivery
	Accounts   store.AccountDirectory
	UserPrefs  store.UserPrefsReader
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Cipher     secrets.EnvelopeCipher
	Clock      clock.Source
}

type StoreOutputs struct {
	Store      api.Store
	Dispatcher api.Dispatcher
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.notifications.store requires datastore router")
	}
	st := store.New(store.Deps{
		Handle:     in.Router.For(store.OwnerID),
		Realtime:   in.Realtime,
		Mail:       in.Mail,
		Push:       in.Push,
		Accounts:   in.Accounts,
		UserPrefs:  in.UserPrefs,
		Enqueuer:   in.Enqueuer,
		RuntimeCfg: in.RuntimeCfg,
		Cipher:     in.Cipher,
		Clock:      in.Clock,
	})
	return StoreOutputs{
		Store:      st,
		Dispatcher: st,
	}, nil
}

type HTTPInputs struct {
	Routes      transport.Routes
	Rotators    secrets.EnvelopeRotatorSink
	Store       api.Store
	Guard       httpapi.Guard
	Responder   transport.Responder
	RuntimeCfg  runtimecfg.Reader
	ConfigStore httpapi.RuntimeConfigStore
	Clock       clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Rotators != nil {
		if rot, ok := in.Store.(interface {
			RotateEnvelopes(context.Context) (secrets.RotationResult, error)
		}); ok {
			if err := in.Rotators.AddRotator(secrets.EnvelopeRotator{
				ID:     "notifications-im",
				Rotate: rot.RotateEnvelopes,
			}); err != nil {
				return err
			}
		}
	}
	return httpapi.Handlers{
		Store:       in.Store,
		Guard:       in.Guard,
		Responder:   in.Responder,
		RuntimeCfg:  in.RuntimeCfg,
		ConfigStore: in.ConfigStore,
		Clock:       in.Clock,
	}.Register(in.Routes)
}

type WorkerInputs struct {
	Store      api.Store
	RuntimeCfg runtimecfg.Reader
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Store == nil || in.Handlers == nil {
		return errors.New("domains.notifications.worker requires store and job handler sink")
	}
	st, ok := in.Store.(*store.Store)
	if !ok {
		return nil
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "notifications.deliver-email",
		Queue: jobs.QueueGeneral,
		Kind:  "notifications.deliver-email",
		Lease: time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			return st.DeliverEmailJob(ctx, job.Payload)
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "notifications.deliver-push",
		Queue: jobs.QueueGeneral,
		Kind:  "notifications.deliver-push",
		Lease: time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			return st.DeliverPushJob(ctx, job)
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "notifications.deliver-im",
		Queue: jobs.QueueGeneral,
		Kind:  "notifications.deliver-im",
		Lease: time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			return st.DeliverIMJob(ctx, job.Payload)
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "notifications.cleanup-sweep",
		Queue: jobs.QueueGeneral,
		Kind:  "notifications.cleanup-sweep",
		Lease: 5 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			rep, err := st.RunCleanupSweep(ctx)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				if rErr := job.SetResult(ctx, map[string]any{
					"expiredDeleted":  rep.ExpiredDeleted,
					"overflowDeleted": rep.OverflowDeleted,
				}); rErr != nil {
					// Best-effort job result telemetry after sweep already succeeded.
					_ = rErr
				}
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "notifications.digest-sweep",
		Queue: jobs.QueueGeneral,
		Kind:  "notifications.digest-sweep",
		Lease: 5 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			rep, err := st.RunDigestSweep(ctx)
			if job.SetResult != nil {
				if rErr := job.SetResult(ctx, map[string]any{
					"sentEmails":        rep.SentEmails,
					"itemsFlushed":      rep.ItemsFlushed,
					"skippedQuietHours": rep.SkippedQuietHours,
					"skippedNotDue":     rep.SkippedNotDue,
					"failed":            rep.Failed,
				}); rErr != nil {
					// Best-effort job result telemetry for digest sweep.
					_ = rErr
				}
			}
			return err
		},
	}); err != nil {
		return err
	}
	if in.Schedules != nil {
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "notifications.cleanup-sweep-schedule",
			Queue:    jobs.QueueGeneral,
			Kind:     "notifications.cleanup-sweep",
			Interval: 6 * time.Hour,
		}); err != nil {
			return err
		}
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "notifications.digest-sweep-schedule",
			Queue:    jobs.QueueGeneral,
			Kind:     "notifications.digest-sweep",
			Interval: time.Hour,
			IntervalProvider: func(ctx context.Context) time.Duration {
				cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
				return time.Duration(cfg.DigestIntervalMinutes) * time.Minute
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

type CleanupInputs struct {
	Store api.Store
	Hooks content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Store == nil || in.Hooks == nil {
		return errors.New("domains.notifications.cleanup requires store and cleanup sink")
	}
	return in.Hooks.AddCleanupHook(content.CleanupHook{
		ID: "notifications",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			return in.Store.CleanupAccount(ctx, accountID)
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.notifications.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(nmaint.Inspection(in.Router.For(store.OwnerID)))
}
