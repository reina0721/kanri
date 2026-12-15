package accounts

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/lifecycle"
)

type CleanupHooks = lifecycle.CleanupHooks
type RetentionGuard = lifecycle.RetentionGuard

func NewCleanupHooks() *CleanupHooks {
	return lifecycle.NewCleanupHooks()
}

type LifecycleWorkerInputs struct {
	Credentials  api.CredentialStore
	Audit        audit.Recorder
	Clock        clock.Source
	Retention    RetentionGuard
	RuntimeCfg   runtimecfg.Reader
	CleanupHooks *CleanupHooks
	Handlers     jobs.HandlerSink
	Schedules    jobs.ScheduleSink
}

func RegisterLifecycleWorker(in LifecycleWorkerInputs) (out api.LifecycleExecutor, err error) {
	lmStore, ok := in.Credentials.(api.LifecycleManagerStore)
	if !ok {
		return nil, errors.New("domains.accounts.lifecycle-worker requires lifecycle-capable credential store")
	}
	if in.Handlers == nil || in.Schedules == nil {
		return nil, errors.New("domains.accounts.lifecycle-worker requires job handler and schedule sinks")
	}
	adminStore, _ := in.Credentials.(api.LifecycleAdminStore)
	finalizer := &lifecycle.Finalizer{
		Store:      lmStore,
		AdminStore: adminStore,
		Retention:  in.Retention,
		RuntimeCfg: in.RuntimeCfg,
		Hooks:      in.CleanupHooks.Seal(),
		Audit:      in.Audit,
		Clock:      in.Clock,
	}
	if err := in.Handlers.AddHandler(finalizer.HandlerSpec()); err != nil {
		return nil, err
	}
	if err := in.Schedules.AddSchedule(lifecycle.ScheduleSpec()); err != nil {
		return nil, err
	}
	return finalizer, nil
}
