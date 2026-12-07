// Package jobs binds the durable background job queue, worker pools, and recurring scheduler.
package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	jobsport "github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/store"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/worker"
)

type Connection = dbconn.Connection
type GeneralSettings = worker.GeneralSettings
type MediaSettings = worker.MediaSettings
type HeavySettings = worker.HeavySettings
type Handlers = worker.Handlers
type Schedules = worker.Schedules

func NewHandlers() *Handlers   { return worker.NewHandlers() }
func NewSchedules() *Schedules { return worker.NewSchedules() }

func LoadGeneralSettings(ctx context.Context, section configport.Section) (GeneralSettings, error) {
	return worker.LoadGeneralSettings(ctx, section)
}

func LoadMediaSettings(ctx context.Context, section configport.Section) (MediaSettings, error) {
	return worker.LoadMediaSettings(ctx, section)
}

func LoadHeavySettings(ctx context.Context, section configport.Section) (HeavySettings, error) {
	return worker.LoadHeavySettings(ctx, section)
}

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetup(in SetupInputs) error {
	if in.Setups == nil {
		return errors.New("system.jobs.setup requires database setup receiver")
	}
	return in.Setups.AddSetup(store.Preparation())
}

type EnqueuerInputs struct {
	Connection Connection
	Clock      clock.Source
}

func BindEnqueuer(in EnqueuerInputs) (enqueuer jobsport.Enqueuer, err error) {
	if in.Connection == nil {
		return nil, errors.New("system.jobs.enqueuer requires database connection")
	}
	return store.New(in.Connection, in.Clock), nil
}

type GeneralWorkerInputs struct {
	Units      spi.UnitSink
	Settings   GeneralSettings
	Connection Connection
	Clock      clock.Source
	Logger     *slog.Logger
	Observer   telemetry.Observer
	Handlers   *Handlers
	Schedules  *Schedules
}

func BindGeneralWorker(in GeneralWorkerInputs) error {
	if in.Units == nil || in.Connection == nil {
		return errors.New("system.jobs.general-worker requires unit sink and database connection")
	}
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.general-worker",
			Queue:        jobsport.QueueGeneral,
			Enabled:      in.Settings.Enabled,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
		},
		store.New(in.Connection, in.Clock),
		in.Handlers,
		in.Schedules,
		in.Clock,
		in.Logger,
		in.Observer,
	)
	if err != nil {
		return err
	}
	return in.Units.Add(unit)
}

type MediaWorkerInputs struct {
	Units      spi.UnitSink
	Settings   MediaSettings
	Connection Connection
	Clock      clock.Source
	Logger     *slog.Logger
	Observer   telemetry.Observer
	Handlers   *Handlers
}

func BindMediaWorker(in MediaWorkerInputs) error {
	if in.Units == nil || in.Connection == nil {
		return errors.New("system.jobs.media-worker requires unit sink and database connection")
	}
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.media-worker",
			Queue:        jobsport.QueueMedia,
			Enabled:      true,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
		},
		store.New(in.Connection, in.Clock),
		in.Handlers,
		nil,
		in.Clock,
		in.Logger,
		in.Observer,
	)
	if err != nil {
		return err
	}
	return in.Units.Add(unit)
}

type HeavyWorkerInputs struct {
	Units      spi.UnitSink
	Settings   HeavySettings
	Connection Connection
	Clock      clock.Source
	Logger     *slog.Logger
	Observer   telemetry.Observer
	Handlers   *Handlers
	Schedules  *Schedules
}

func BindHeavyWorker(in HeavyWorkerInputs) error {
	if in.Units == nil || in.Connection == nil {
		return errors.New("system.jobs.heavy-worker requires unit sink and database connection")
	}
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.heavy-worker",
			Queue:        jobsport.QueueHeavy,
			Enabled:      in.Settings.Enabled,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
		},
		store.New(in.Connection, in.Clock),
		in.Handlers,
		in.Schedules,
		in.Clock,
		in.Logger,
		in.Observer,
	)
	if err != nil {
		return err
	}
	return in.Units.Add(unit)
}
