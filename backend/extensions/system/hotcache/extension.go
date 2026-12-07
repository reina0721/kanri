// Package hotcache provides an instance-local bounded L1 cache and singleflight
// factory integrated with host shutdown and observability metrics.
package hotcache

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	cacheport "github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/hotcache/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = store.Settings

func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	return store.LoadSettings(ctx, section)
}

type FactoryInputs struct {
	Units    spi.UnitSink
	Settings Settings
	Clock    clock.Source
	Observer telemetry.Observer
}

type FactoryOutputs struct {
	Factory cacheport.Factory
}

func BindFactory(in FactoryInputs) (result FactoryOutputs, err error) {
	f := store.NewFactory(in.Settings, in.Clock, in.Observer)
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "system.hotcache.factory",
			Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
				return resources.Defer("hotcache", f.Close)
			},
			Quiesce: f.Close,
		}); err != nil {
			return FactoryOutputs{}, err
		}
	}
	return FactoryOutputs{Factory: f}, nil
}
