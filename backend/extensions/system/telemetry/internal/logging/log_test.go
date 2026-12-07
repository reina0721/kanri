package logging

import (
	"errors"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"log/slog"
	"testing"
)

type local map[string]string

func (v local) Lookup(key string) (string, bool) { s, ok := v[key]; return s, ok }
func TestLevelPreservesLegacyAcceptedValues(t *testing.T) {
	for raw, want := range map[string]slog.Level{"": slog.LevelInfo, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError, "debug": slog.LevelDebug} {
		l, err := Level(t.Context(), local{"LOG_LEVEL": raw})
		if err != nil || l != want {
			t.Fatalf("%q: %v %v", raw, l, err)
		}
	}
	_, err := Level(t.Context(), local{"LOG_LEVEL": "sample-invalid"})
	if field, ok := errors.AsType[*configport.FieldError](err); !ok || field.Field != "LOG_LEVEL" {
		t.Fatalf("field error %v", err)
	}
}
