package audit

import (
	"context"
	"log/slog"

	port "github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/platform/audit/internal/logcontrol"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type ControlInputs struct {
	Units    spi.UnitSink
	Binding  logcontrol.Actuator
	Logger   *slog.Logger
	Recorder port.Recorder
	Commands interface{ AddCommand(port.LevelCommand) error }
}

func ContributeLogControl(in ControlInputs) error {
	c := logcontrol.New(in.Binding, in.Logger, in.Recorder)
	if err := in.Units.Add(host.Unit{ID: "platform.audit.log-control", Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
		return resources.Defer("log level", c.Close)
	}}); err != nil {
		return err
	}
	return in.Commands.AddCommand(c)
}
