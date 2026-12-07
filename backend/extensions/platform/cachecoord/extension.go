// Package cachecoord composes local L1 caching (hotcache) with optional remote
// L2 caching and cross-node invalidation over the neutral realtime broker.
package cachecoord

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/platform/cachecoord/internal/tiered"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type FactoryInputs struct {
	Units       spi.UnitSink
	HotCache    hotcache.Factory
	CacheRouter cache.Router
	Remote      cache.RemoteStore
	Broker      realtime.Broker
}

type FactoryOutputs struct {
	Factory cache.TieredFactory
}

func BindFactory(in FactoryInputs) (result FactoryOutputs, err error) {
	f := tiered.NewFactory(tiered.Options{
		L1:          in.HotCache,
		CacheRouter: in.CacheRouter,
		Remote:      in.Remote,
		Broker:      in.Broker,
	})
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "platform.cachecoord.factory",
			Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
				return resources.Defer("cachecoord", f.Close)
			},
			Quiesce: f.Close,
		}); err != nil {
			return FactoryOutputs{}, err
		}
	}
	return FactoryOutputs{Factory: f}, nil
}
