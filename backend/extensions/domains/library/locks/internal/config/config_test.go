package config

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

type stubReader struct {
	raw   map[string][]byte
	found bool
}

func (r stubReader) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	b, ok := r.raw[namespace]
	if !ok {
		return nil, 0, false, nil
	}
	return b, 1, true, nil
}

func TestLoadCheckoutLockSettingsAndLegacyPayloadCompat(t *testing.T) {
	d := Defaults()
	if !d.LocksEnabled || d.DefaultLockTTLMinutes != 30 || d.MaxLockTTLMinutes != 480 {
		t.Fatalf("unexpected defaults: %+v", d)
	}

	// Nil reader falls back cleanly to defaults.
	if got := Load(t.Context(), nil); got != d {
		t.Fatalf("Load(nil) = %+v, want %+v", got, d)
	}

	// Legacy persisted library.collab JSON with retired CRDT keys still loads active lock settings cleanly.
	legacyJSON := `{
		"locksEnabled": false,
		"defaultLockTtlMinutes": 45,
		"maxLockTtlMinutes": 240,
		"collabEnabled": true,
		"archiveIntervalSeconds": 300,
		"maxRoomParticipants": 32,
		"maxUpdateHistoryEntries": 2000,
		"collabFlushIntervalMs": 400,
		"collabHeartbeatSeconds": 25,
		"allowedOrigins": ["https://example.test"]
	}`
	got := Load(t.Context(), stubReader{raw: map[string][]byte{Namespace: []byte(legacyJSON)}})
	if got.LocksEnabled || got.DefaultLockTTLMinutes != 45 || got.MaxLockTTLMinutes != 240 {
		t.Fatalf("Load(legacy) = %+v, want {false 45 240}", got)
	}

	// Out-of-range TTL values fall back while preserving MaxLockTTLMinutes >= DefaultLockTTLMinutes.
	clamped := Load(t.Context(), stubReader{raw: map[string][]byte{
		Namespace: []byte(`{"locksEnabled":true,"defaultLockTtlMinutes":720,"maxLockTtlMinutes":100}`),
	}})
	if clamped.DefaultLockTTLMinutes != 720 || clamped.MaxLockTTLMinutes != 720 {
		t.Fatalf("Load(max<default) = %+v, want default=720 max=720", clamped)
	}

	outOfBounds := Load(t.Context(), stubReader{raw: map[string][]byte{
		Namespace: []byte(`{"locksEnabled":true,"defaultLockTtlMinutes":0,"maxLockTtlMinutes":99999}`),
	}})
	if outOfBounds.DefaultLockTTLMinutes != d.DefaultLockTTLMinutes || outOfBounds.MaxLockTTLMinutes != d.MaxLockTTLMinutes {
		t.Fatalf("Load(outOfBounds) = %+v, want defaults %+v", outOfBounds, d)
	}
}

func TestSchemaExcludesRetiredCollabEngineFields(t *testing.T) {
	spec := Schema()
	if spec.Namespace != Namespace || spec.Owner != "domains.locks" {
		t.Fatalf("Schema() namespace=%q owner=%q, want %q / %q", spec.Namespace, spec.Owner, Namespace, "domains.locks")
	}

	keys := make([]string, 0, len(spec.Fields))
	for _, f := range spec.Fields {
		keys = append(keys, f.Key)
		if f.DescriptionKey != "" {
			t.Errorf("field %q unexpectedly references DescriptionKey %q", f.Key, f.DescriptionKey)
		}
	}

	wantPresent := []string{"locksEnabled", "defaultLockTtlMinutes", "maxLockTtlMinutes"}
	for _, k := range wantPresent {
		if !slices.Contains(keys, k) {
			t.Errorf("Schema() missing expected key %q (have %v)", k, keys)
		}
	}

	retired := []string{
		"collabEnabled",
		"archiveIntervalSeconds",
		"maxRoomParticipants",
		"maxUpdateHistoryEntries",
		"collabFlushIntervalMs",
		"collabHeartbeatSeconds",
		"allowedOrigins",
	}
	for _, k := range retired {
		if slices.Contains(keys, k) {
			t.Errorf("Schema() still contains retired CRDT collab key %q", k)
		}
	}

	var _ runtimecfg.SchemaSpec = spec
}
