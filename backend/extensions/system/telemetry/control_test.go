package telemetry

import (
	"io"
	"log/slog"
	"testing"
)

func TestControlTargetsOnlyTheSelectedLogger(t *testing.T) {
	var target unitSink
	bound, err := BindManaged(LoggerInputs{Units: &target, Level: slog.LevelWarn})
	logger, binding := bound.Logger, bound.LevelBinding
	if err != nil {
		t.Fatal(err)
	}
	foreign := slog.New(slog.NewJSONHandler(io.Discard, nil))
	for _, b := range []*LevelBinding{nil, binding} {
		if apply, _, ok := b.BindLevel(foreign); ok || apply != nil {
			t.Fatal("unselected logger obtained an actuator")
		}
	}
	apply, initial, ok := binding.BindLevel(logger)
	if !ok || initial != slog.LevelWarn || apply(slog.LevelDebug) != nil || !logger.Enabled(t.Context(), slog.LevelDebug) || foreign.Enabled(t.Context(), slog.LevelDebug) {
		t.Fatal("actuator paired to wrong logger")
	}
}
