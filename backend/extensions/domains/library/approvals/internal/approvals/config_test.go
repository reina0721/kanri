package approvals

import (
	"context"
	"testing"
)

type stubRawCfg string

func (r stubRawCfg) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return []byte(r), 1, true, nil
}

func TestRemindCooldownMinutesSchemaAndLoadSettings(t *testing.T) {
	schema := Schema()
	if schema.Namespace != Namespace {
		t.Fatalf("schema namespace = %q, want %q", schema.Namespace, Namespace)
	}
	found := false
	for _, f := range schema.Fields {
		if f.Key == "remindCooldownMinutes" {
			found = true
			if f.Default != 60 || f.Min == nil || *f.Min != 1 || f.Max == nil || *f.Max != 1440 || !f.HotReload {
				t.Fatalf("unexpected remindCooldownMinutes field spec: %+v", f)
			}
			if f.DescriptionKey != "approvals.cfg_remind_cooldown_minutes" {
				t.Fatalf("unexpected descriptionKey: %q", f.DescriptionKey)
			}
		}
	}
	if !found {
		t.Fatal("remindCooldownMinutes missing from Schema()")
	}

	def := LoadSettings(t.Context(), nil)
	if def.RemindCooldownMinutes != 60 {
		t.Fatalf("default RemindCooldownMinutes = %d, want 60", def.RemindCooldownMinutes)
	}

	custom := LoadSettings(t.Context(), stubRawCfg(`{"remindCooldownMinutes":15}`))
	if custom.RemindCooldownMinutes != 15 {
		t.Fatalf("custom RemindCooldownMinutes = %d, want 15", custom.RemindCooldownMinutes)
	}

	tooLow := LoadSettings(t.Context(), stubRawCfg(`{"remindCooldownMinutes":0}`))
	if tooLow.RemindCooldownMinutes != 60 {
		t.Fatalf("out-of-range low RemindCooldownMinutes = %d, want fallback 60", tooLow.RemindCooldownMinutes)
	}

	tooHigh := LoadSettings(t.Context(), stubRawCfg(`{"remindCooldownMinutes":2000}`))
	if tooHigh.RemindCooldownMinutes != 60 {
		t.Fatalf("out-of-range high RemindCooldownMinutes = %d, want fallback 60", tooHigh.RemindCooldownMinutes)
	}
}
