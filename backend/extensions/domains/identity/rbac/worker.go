package rbac

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

const (
	expiredGrantsCleanupJobID   = "rbac.expired-grants-cleanup"
	expiredGrantsCleanupJobKind = "rbac.expired-grants-cleanup"
)

type WorkerInputs struct {
	Router     datastore.Router
	Cache      store.CacheInvalidator
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Audit      audit.Recorder
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Router == nil {
		return errors.New("domains.rbac.worker requires datastore router")
	}
	if in.Handlers == nil || in.Schedules == nil {
		return errors.New("domains.rbac.worker requires job handler and schedule sinks")
	}
	rb := &store.RBAC{
		Router:     in.Router,
		Handle:     in.Router.For(store.OwnerID),
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
		Cache:      in.Cache,
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    expiredGrantsCleanupJobID,
		Queue: jobs.QueueGeneral,
		Kind:  expiredGrantsCleanupJobKind,
		Lease: 2 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			now := clock.Now(in.Clock).UnixMilli()
			removedUsers, removedTeams, err := rb.SweepExpiredGrants(ctx, now)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{
					"removedUserAssignments": removedUsers,
					"removedTeamBindings":    removedTeams,
				})
			}
			if (removedUsers > 0 || removedTeams > 0) && in.Audit != nil {
				_ = audit.Emit(ctx, in.Audit, audit.Event{
					Action:  audit.Define("rbac.expired_grants.swept"),
					Actor:   audit.Ref("system", "rbac-worker"),
					Object:  audit.Ref("rbac", "expired-grants"),
					Outcome: audit.Succeeded,
				})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       expiredGrantsCleanupJobID,
		Queue:    jobs.QueueGeneral,
		Kind:     expiredGrantsCleanupJobKind,
		Interval: time.Duration(cfgpkg.DefaultPolicy().ExpiredGrantCleanupIntervalHours) * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			pol := cfgpkg.Load(ctx, in.RuntimeCfg)
			hours := pol.ExpiredGrantCleanupIntervalHours
			if hours < 1 {
				hours = 6
			}
			return time.Duration(hours) * time.Hour
		},
	})
}
