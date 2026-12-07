package serverfull

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// Run starts the full profile, waits for cancellation or a host fault, then drains it.
func Run(ctx context.Context) error {
	return RunWithDiagnostics(ctx, nil)
}

// RunWithDiagnostics also reports one terminal failure to the command's
// writer, even if configuration prevented the instance logger from starting.
func RunWithDiagnostics(ctx context.Context, diagnostics io.Writer) (err error) {
	phase := "assemble"
	defer func() {
		if err != nil && diagnostics != nil {
			reportFailure(diagnostics, phase, err)
		}
	}()
	plan, err := assemble.Build(ctx, Catalog(), nil)
	if err != nil {
		return err
	}
	phase = "host"
	application, err := host.New(plan, host.Options{})
	if err != nil {
		return err
	}
	phase = "start"
	startup, finishStartup := context.WithTimeout(ctx, startupTimeout(plan))
	err = application.Start(startup)
	finishStartup()
	if err != nil {
		return err
	}
	cause := application.Wait(ctx)
	phase = "stop"
	if cause != nil {
		phase = "run"
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	return errors.Join(cause, application.Stop(shutdown))
}

func reportFailure(w io.Writer, phase string, err error) {
	attrs := []slog.Attr{slog.String("profile", "serverfull"), slog.String("phase", phase)}
	if ids := assemble.MissingSelectedUnits(err); len(ids) > 0 {
		attrs = append(attrs, slog.Any("missing_units", ids))
	}
	if owner, field, ok := assemble.ConfigurationLocation(err); ok {
		attrs = append(attrs, slog.String("owner", owner))
		if field != "" {
			attrs = append(attrs, slog.String("field", field))
		}
	}
	logger := slog.New(slog.NewJSONHandler(w, nil))
	logger.LogAttrs(context.Background(), slog.LevelError, "server stopped", attrs...)
}

// The full site reserves fifteen seconds for setup outside the owners' budgets.
func startupTimeout(plan host.Plan) time.Duration {
	total := 15 * time.Second
	for _, unit := range plan.Units {
		if unit.InitBudget > math.MaxInt64-total {
			return math.MaxInt64
		}
		total += max(0, unit.InitBudget)
	}
	return total
}
