package acl

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/store"
)

const (
	expiredRulesCleanupJobID   = "acl.expired-rules-cleanup"
	expiredRulesCleanupJobKind = "acl.expired-rules-cleanup"
)

type WorkerInputs struct {
	Router     datastore.Router
	Broker     realtime.Broker
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Audit      audit.Recorder
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterWorker(in WorkerInputs) error {
	if in.Router == nil {
		return errors.New("domains.acl.worker requires datastore router")
	}
	if in.Handlers == nil || in.Schedules == nil {
		return errors.New("domains.acl.worker requires job handler and schedule sinks")
	}
	rs, err := store.NewWithBroker(in.Router.For(store.OwnerID), nil, nil, nil, in.Broker, in.Clock)
	if err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    expiredRulesCleanupJobID,
		Queue: jobs.QueueGeneral,
		Kind:  expiredRulesCleanupJobKind,
		Lease: 2 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			pol := cfgpkg.Load(ctx, in.RuntimeCfg)
			if !pol.ExpiredRuleCleanupEnabled {
				if job.SetResult != nil {
					_ = job.SetResult(ctx, map[string]any{"skipped": true, "removedRules": int64(0)})
				}
				return nil
			}
			now := clock.Now(in.Clock).UnixMilli()
			removed, err := rs.PurgeExpiredRules(ctx, now)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"removedRules": removed})
			}
			if removed > 0 && in.Audit != nil {
				_ = audit.Emit(ctx, in.Audit, audit.Event{
					Action:  audit.Define("acl.expired_rules.swept"),
					Actor:   audit.Ref("system", "acl-worker"),
					Object:  audit.Ref("acl", "expired-rules"),
					Outcome: audit.Succeeded,
				})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       expiredRulesCleanupJobID,
		Queue:    jobs.QueueGeneral,
		Kind:     expiredRulesCleanupJobKind,
		Interval: time.Duration(cfgpkg.DefaultPolicy().ExpiredRuleCleanupIntervalMinutes) * time.Minute,
		IntervalProvider: func(ctx context.Context) time.Duration {
			pol := cfgpkg.Load(ctx, in.RuntimeCfg)
			mins := pol.ExpiredRuleCleanupIntervalMinutes
			if mins < 5 {
				mins = 5
			}
			return time.Duration(mins) * time.Minute
		},
	})
}
