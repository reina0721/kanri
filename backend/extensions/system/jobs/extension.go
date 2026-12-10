// Package jobs binds the durable background job queue, worker pools, and recurring scheduler.
package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	jobsport "github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/store"
	"github.com/reina0721/kanri/backend/extensions/system/jobs/internal/worker"
)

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
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("system.jobs.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type routedBroker struct {
	router realtime.Router
	owner  string
}

func (b routedBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	if br := b.router.For(b.owner); br != nil {
		return br.Publish(ctx, channel, payload)
	}
	return nil
}

func (b routedBroker) Subscribe(ctx context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	if br := b.router.For(b.owner); br != nil {
		return br.Subscribe(ctx, channel, handler)
	}
	return func() {}, nil
}

func resolveBroker(router realtime.Router) realtime.Broker {
	if router == nil {
		return nil
	}
	return routedBroker{router: router, owner: store.OwnerID}
}

type EnqueuerInputs struct {
	Router datastore.Router
	Clock  clock.Source
	PubSub realtime.Router
}

func BindEnqueuer(in EnqueuerInputs) (enqueuer jobsport.Enqueuer, err error) {
	if in.Router == nil {
		return nil, errors.New("system.jobs.enqueuer requires datastore router")
	}
	return store.NewWithBroker(in.Router.For(store.OwnerID), in.Clock, resolveBroker(in.PubSub)), nil
}

type InspectorInputs struct {
	Router datastore.Router
	Clock  clock.Source
	PubSub realtime.Router
}

func BindInspector(in InspectorInputs) (inspector jobsport.Inspector, err error) {
	if in.Router == nil {
		return nil, errors.New("system.jobs.inspector requires datastore router")
	}
	return store.NewWithBroker(in.Router.For(store.OwnerID), in.Clock, resolveBroker(in.PubSub)), nil
}

type GeneralWorkerInputs struct {
	Units     spi.UnitSink
	Settings  GeneralSettings
	Router    datastore.Router
	Clock     clock.Source
	PubSub    realtime.Router
	Logger    *slog.Logger
	Observer  telemetry.Observer
	Handlers  *Handlers
	Schedules *Schedules
}

func BindGeneralWorker(in GeneralWorkerInputs) error {
	if in.Units == nil || in.Router == nil {
		return errors.New("system.jobs.general-worker requires unit sink and datastore router")
	}
	broker := resolveBroker(in.PubSub)
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.general-worker",
			Queue:        jobsport.QueueGeneral,
			Enabled:      in.Settings.Enabled,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
			Broker:       broker,
		},
		store.NewWithBroker(in.Router.For(store.OwnerID), in.Clock, broker),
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
	Units    spi.UnitSink
	Settings MediaSettings
	Router   datastore.Router
	Clock    clock.Source
	PubSub   realtime.Router
	Logger   *slog.Logger
	Observer telemetry.Observer
	Handlers *Handlers
}

func BindMediaWorker(in MediaWorkerInputs) error {
	if in.Units == nil || in.Router == nil {
		return errors.New("system.jobs.media-worker requires unit sink and datastore router")
	}
	broker := resolveBroker(in.PubSub)
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.media-worker",
			Queue:        jobsport.QueueMedia,
			Enabled:      true,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
			Broker:       broker,
		},
		store.NewWithBroker(in.Router.For(store.OwnerID), in.Clock, broker),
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
	Units     spi.UnitSink
	Settings  HeavySettings
	Router    datastore.Router
	Clock     clock.Source
	PubSub    realtime.Router
	Logger    *slog.Logger
	Observer  telemetry.Observer
	Handlers  *Handlers
	Schedules *Schedules
}

func BindHeavyWorker(in HeavyWorkerInputs) error {
	if in.Units == nil || in.Router == nil {
		return errors.New("system.jobs.heavy-worker requires unit sink and datastore router")
	}
	broker := resolveBroker(in.PubSub)
	unit, err := worker.Unit(
		worker.Options{
			UnitID:       "system.jobs.heavy-worker",
			Queue:        jobsport.QueueHeavy,
			Enabled:      in.Settings.Enabled,
			Concurrency:  in.Settings.Concurrency,
			PollInterval: in.Settings.PollInterval,
			Broker:       broker,
		},
		store.NewWithBroker(in.Router.For(store.OwnerID), in.Clock, broker),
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
