// Package geoip provides a vendor-neutral offline IP geolocation lookup adapter.
package geoip

import (
	"context"
	"errors"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	geoipcontract "github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/integrations/geoip/internal/mmdb"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = mmdb.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return mmdb.Load(ctx, s)
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	Gates    dependency.Factory
}

func Bind(in Inputs) (lookup geoipcontract.Lookup, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "geoip.lookup"}, dependency.Policy{})
	if err != nil {
		return nil, err
	}
	reader := mmdb.New(in.Settings.MMDBPath)
	if in.Units != nil {
		unit := host.Unit{
			ID: "integrations.geoip.lookup",
			Init: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
				callCtx, finish, err := dependency.Begin(ctx, gate)
				if err != nil {
					return err
				}
				openErr := reader.Open(callCtx)
				finish(openErr != nil)
				if openErr != nil {
					return openErr
				}
				if err := res.Defer("geoip database", func(context.Context) error {
					return reader.Close()
				}); err != nil {
					return errors.Join(err, reader.Close())
				}
				return nil
			},
		}
		if err := in.Units.Add(unit); err != nil {
			return nil, err
		}
	}
	return reader, nil
}
