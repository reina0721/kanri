package telemetry

import (
	"context"
	"log/slog"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type section string

func (v section) Lookup(key string) (string, bool) { return string(v), key == "LOG_LEVEL" }
func TestRegisteredLoggersAreIndependent(t *testing.T) {
	lvl, err := Load(t.Context(), section("warn"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := Register(lvl)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Register(slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || a.Enabled(context.Background(), slog.LevelInfo) || !b.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("instance level leaked")
	}
}

type unitSink struct{ unit host.Unit }

func (s *unitSink) Add(u host.Unit) error { s.unit = u; return nil }

func TestInitSealsLabelsWithoutHTTPAndPreservesLoggerCapability(t *testing.T) {
	var sink unitSink
	ports, err := BindManaged(LoggerInputs{Units: &sink, Level: slog.LevelInfo})
	log := ports.Logger
	if err != nil || log == nil || sink.unit.ID != "system.telemetry.logger" || sink.unit.Init == nil {
		t.Fatal("missing logger binding or lifecycle", err)
	}
	if err := sink.unit.Init(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	reg := log.Handler().(interface{ RegisterOperations([]operation.Info) error })
	if err := reg.RegisterOperations([]operation.Info{{Owner: "request", Name: "request data"}}); err == nil {
		t.Fatal("late labels accepted after standalone logger initialization")
	}
	if _, ok := log.Handler().(interface{ SetLevel(slog.Level) error }); ok {
		t.Fatal("consumer logger exposed the owner level control")
	}
}
