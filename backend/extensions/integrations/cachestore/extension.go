// Package cachestore provides a vendor-neutral cross-replica L2 cache adapter.
package cachestore

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/integrations/cachestore/internal/probe"
	storeimpl "github.com/reina0721/kanri/backend/extensions/integrations/cachestore/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = storeimpl.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return storeimpl.Load(ctx, s)
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	Gates    dependency.Factory
}

func Bind(in Inputs) (store cache.RemoteStore, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "cache.remote"}, dependency.Policy{})
	if err != nil {
		return nil, err
	}
	st := storeimpl.New(in.Settings, gate)
	if in.Units != nil {
		unit := host.Unit{
			ID: "integrations.cachestore.remote",
			Init: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
				if err := st.Open(ctx); err != nil {
					return err
				}
				if err := res.Defer("remote cache store", func(context.Context) error {
					return st.Close()
				}); err != nil {
					return errors.Join(err, st.Close())
				}
				return nil
			},
		}
		if err := in.Units.Add(unit); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// RegisterSetupProbe provides the cache connectivity tester used during Setup Mode.
func RegisterSetupProbe() (tester setup.CacheTester, err error) {
	return probe.New(), nil
}

type MemoryDriverInputs struct {
	Drivers storage.DriverSink
}

// RegisterMemoryDriver contributes the in-process memory cache driver to "storage.drivers@1".
func RegisterMemoryDriver(in MemoryDriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.cachestore.driver-memory requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(storeimpl.NewMemoryDriverFactory())
}

type RemoteDriverInputs struct {
	Drivers storage.DriverSink
	Gates   dependency.Factory
}

// RegisterRemoteDriver contributes the external distributed cache & rate-limit driver to "storage.drivers@1".
func RegisterRemoteDriver(in RemoteDriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.cachestore.driver-remote requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(storeimpl.NewRedisDriverFactory(in.Gates))
}
