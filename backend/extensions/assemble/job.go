package assemble

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
)

// RunOnce executes all selected Start steps, including any one-shot work, and drains.
func RunOnce(ctx context.Context, catalog Catalog, diagnostics io.Writer) error {
	return runJob(ctx, catalog, diagnostics, false)
}

// Supervise waits for a process signal or critical task failure before draining.
func Supervise(ctx context.Context, catalog Catalog, diagnostics io.Writer) error {
	return runJob(ctx, catalog, diagnostics, true)
}

func runJob(ctx context.Context, catalog Catalog, diagnostics io.Writer, supervised bool) (err error) {
	phase := "assemble"
	defer func() {
		if err == nil || diagnostics == nil {
			return
		}
		fields := []slog.Attr{slog.String("profile", catalog.Profile.ID), slog.String("phase", phase)}
		if ids := MissingSelectedUnits(err); len(ids) > 0 {
			fields = append(fields, slog.Any("missing_units", ids))
		}
		if owner, field, ok := ConfigurationLocation(err); ok {
			fields = append(fields, slog.String("owner", owner))
			if field != "" {
				fields = append(fields, slog.String("field", field))
			}
		}
		slog.New(slog.NewJSONHandler(diagnostics, nil)).LogAttrs(context.Background(), slog.LevelError, "maintenance failed", fields...)
	}()
	plan, err := Build(ctx, catalog, nil)
	if err != nil {
		return err
	}
	phase = "host"
	app, err := host.New(plan, host.Options{})
	if err != nil {
		return err
	}
	phase = "run"
	if err = app.Start(ctx); err != nil {
		return err
	}
	cause := ctx.Err()
	if supervised {
		cause = app.Wait(ctx)
	}
	if cause == nil || !supervised {
		phase = "stop"
	}
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	return errors.Join(cause, app.Stop(drain))
}
