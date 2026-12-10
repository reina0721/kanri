// Package auditstore owns confirmed audit facts and the independent durable retry journal.
package auditstore

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	storageport "github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/auditstore/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type SetupInputs struct {
	Descriptors storageport.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("system.auditstore.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	Router   datastore.Router
	Logger   *slog.Logger
	Observer telemetry.Observer
	Clock    clock.Source
}

type SinkOutputs struct {
	Sink   audit.Sink
	Reader audit.Reader
}

func BindClock(in Inputs) (out SinkOutputs, err error) {
	st := store.NewWithClock(in.Settings, in.Logger, in.Observer, in.Clock)
	unit := host.Unit{ID: "system.auditstore.sink"}
	if in.Settings.Database != "" {
		unit.InitBudget = 12 * time.Second
		unit.Init = func(ctx context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			if in.Router == nil || in.Logger == nil {
				return errors.New("audit storage dependencies unavailable")
			}
			if err := st.Open(ctx, in.Router.For(store.OwnerID)); err != nil {
				return err
			}
			if err := resources.Defer("audit journal", func(context.Context) error { return st.Close() }); err != nil {
				return errors.Join(err, st.Close())
			}
			return nil
		}
		unit.Start = func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
			if err := tasks.Go("audit journal writer", false, st.RunJournal); err != nil {
				return err
			}
			return tasks.Go("audit replay", false, st.Run)
		}
		unit.Quiesce = st.Quiesce
	}
	if err := in.Units.Add(unit); err != nil {
		return SinkOutputs{}, err
	}
	return SinkOutputs{Sink: st, Reader: st}, nil
}
