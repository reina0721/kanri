// Package ratestore provides a vendor-neutral cross-replica rate-limit store adapter.
package ratestore

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/spi"
	storeimpl "github.com/reina0721/kanri/backend/extensions/integrations/ratestore/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// ErrDisabled signals that no remote rate-limit backend is configured, allowing
// callers to fall back cleanly to an instance-local limiter.
var ErrDisabled = storeimpl.ErrDisabled

type Settings = storeimpl.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return storeimpl.Load(ctx, s)
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	Gates    dependency.Factory
}

func Bind(in Inputs) (store admission.DistributedStore, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "admission.store"}, dependency.Policy{})
	if err != nil {
		return nil, err
	}
	st := storeimpl.New(in.Settings, gate)
	if in.Units != nil {
		unit := host.Unit{
			ID: "integrations.ratestore.store",
			Init: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
				if err := st.Open(ctx); err != nil {
					return err
				}
				if err := res.Defer("distributed rate store", func(context.Context) error {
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
