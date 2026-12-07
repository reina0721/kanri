// Package pubsub provides a vendor-neutral cross-instance message broker adapter.
package pubsub

import (
	"context"
	"errors"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	brokerimpl "github.com/reina0721/kanri/backend/extensions/integrations/pubsub/internal/broker"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = brokerimpl.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return brokerimpl.Load(ctx, s)
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	Gates    dependency.Factory
}

func Bind(in Inputs) (broker realtime.Broker, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "realtime.broker"}, dependency.Policy{})
	if err != nil {
		return nil, err
	}
	b := brokerimpl.New(in.Settings, gate)
	if in.Units != nil {
		unit := host.Unit{
			ID: "integrations.pubsub.broker",
			Init: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
				if err := b.Open(ctx); err != nil {
					return err
				}
				if err := res.Defer("pubsub broker", func(closeCtx context.Context) error {
					return b.Close(closeCtx)
				}); err != nil {
					return errors.Join(err, b.Close(ctx))
				}
				return nil
			},
			Quiesce: b.Quiesce,
		}
		if err := in.Units.Add(unit); err != nil {
			return nil, err
		}
	}
	return b, nil
}

type MemoryDriverInputs struct {
	Drivers storage.DriverSink
}

type DriverInputs struct {
	Drivers storage.DriverSink
	Gates   dependency.Factory
}

func RegisterMemoryDriver(in MemoryDriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.pubsub.driver-memory requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(brokerimpl.NewDriverFactory(brokerimpl.DriverMemory, nil))
}

func RegisterRemoteDriver(in DriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.pubsub.driver-remote requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(brokerimpl.NewDriverFactory(brokerimpl.DriverRedis, in.Gates))
}

func RegisterStreamDriver(in DriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.pubsub.driver-stream requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(brokerimpl.NewDriverFactory(brokerimpl.DriverNATS, in.Gates))
}
