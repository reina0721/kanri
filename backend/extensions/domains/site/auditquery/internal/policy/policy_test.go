package policy

import (
	"context"
	"testing"
)

type stubReader struct{ raw []byte }

func (r stubReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != Namespace || len(r.raw) == 0 {
		return nil, 0, false, nil
	}
	return r.raw, 3, true, nil
}

func TestLoadOverlaysCamelCaseConfigAndClamps(t *testing.T) {
	raw := []byte(`{
		"maxPageSize": 250,
		"maxExportRecords": 25000,
		"defaultWindowDays": 14,
		"maxWindowDays": 90
	}`)
	cfg := Load(t.Context(), stubReader{raw: raw})
	if cfg.MaxPageSize != 250 || cfg.MaxExportRecords != 25000 || cfg.DefaultWindowDays != 14 || cfg.MaxWindowDays != 90 {
		t.Fatalf("unexpected overlaid config: %+v", cfg)
	}

	// DefaultWindowDays exceeding MaxWindowDays is clamped to MaxWindowDays.
	clamped := Load(t.Context(), stubReader{raw: []byte(`{"defaultWindowDays": 60, "maxWindowDays": 15}`)})
	if clamped.DefaultWindowDays != 15 || clamped.MaxWindowDays != 15 {
		t.Fatalf("expected defaultWindowDays clamped to maxWindowDays=15, got %+v", clamped)
	}

	// Out-of-bounds values fall back to safe defaults.
	invalid := Load(t.Context(), stubReader{raw: []byte(`{"maxPageSize": 0, "maxExportRecords": 5, "maxWindowDays": 99999}`)})
	def := DefaultConfig()
	if invalid.MaxPageSize != def.MaxPageSize || invalid.MaxExportRecords != def.MaxExportRecords || invalid.MaxWindowDays != def.MaxWindowDays {
		t.Fatalf("expected fallback to defaults %+v, got %+v", def, invalid)
	}

	spec := SchemaSpec()
	if spec.Namespace != Namespace || len(spec.Fields) != 4 {
		t.Fatalf("unexpected schema spec: %+v", spec)
	}
}
