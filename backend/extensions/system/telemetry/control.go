package telemetry

import (
	"context"
	"log/slog"
	"os"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/telemetry/internal/logging"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// LevelBinding ties the policy and startup level to one selected logger. It
// is instance-bound. A foreign logger cannot acquire a level actuator.
type LevelBinding struct {
	output *logging.Output
	base   slog.Level
	logger *slog.Logger
}

type LoggerInputs struct {
	Units spi.UnitSink
	Level slog.Level
}

type LoggerOutputs struct {
	Logger       *slog.Logger
	LevelBinding *LevelBinding
	LogInspector telemetry.LogInspector
}

func BindManaged(in LoggerInputs) (result LoggerOutputs, err error) {
	output := logging.New(os.Stdout, in.Level)
	err = in.Units.Add(host.Unit{ID: "system.telemetry.logger", Init: func(context.Context, host.ResourceScope, host.TaskScope) error {
		output.FreezeOperations()
		return nil
	}})
	if err != nil {
		return LoggerOutputs{}, err
	}
	logger := output.Logger()
	return LoggerOutputs{
		Logger:       logger,
		LevelBinding: &LevelBinding{output: output, base: in.Level, logger: logger},
		LogInspector: output.Inspector(),
	}, nil
}

// BindLevel grants an actuator only for the logger paired with this selection.
func (b *LevelBinding) BindLevel(logger *slog.Logger) (func(slog.Level) error, slog.Level, bool) {
	if b == nil || b.logger != logger || b.output == nil {
		return nil, 0, false
	}
	return b.output.SetLevel, b.base, true
}
