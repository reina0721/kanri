// Package auditstore owns confirmed audit facts and the independent durable retry journal.
package auditstore

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/auditstore/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Connection = dbconn.Connection

type Inputs struct {
	Units      spi.UnitSink
	Settings   Settings
	Connection Connection
	Logger     *slog.Logger
	Observer   telemetry.Observer
	Clock      clock.Source
}

type SinkOutputs struct {
	Sink   audit.Sink
	Reader audit.Reader
}

func BindClock(in Inputs) (out SinkOutputs, err error) {
	storage := store.NewWithClock(in.Settings, in.Logger, in.Observer, in.Clock)
	unit := host.Unit{ID: "system.auditstore.sink"}
	if in.Settings.Database != "" {
		unit.InitBudget = 12 * time.Second
		unit.Init = func(ctx context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			if in.Connection == nil || in.Logger == nil {
				return errors.New("audit storage dependencies unavailable")
			}
			if err := storage.Open(ctx, in.Connection); err != nil {
				return err
			}
			if err := resources.Defer("audit journal", func(context.Context) error { return storage.Close() }); err != nil {
				return errors.Join(err, storage.Close())
			}
			return nil
		}
		unit.Start = func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
			if err := tasks.Go("audit journal writer", false, storage.RunJournal); err != nil {
				return err
			}
			return tasks.Go("audit replay", false, storage.Run)
		}
	}
	if err := in.Units.Add(unit); err != nil {
		return SinkOutputs{}, err
	}
	return SinkOutputs{Sink: storage, Reader: storage}, nil
}
