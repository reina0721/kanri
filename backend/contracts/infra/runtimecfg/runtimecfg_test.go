package runtimecfg_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

type stubReader struct {
	data    map[string][]byte
	version int64
}

func (s stubReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	b, ok := s.data[ns]
	return b, s.version, ok, nil
}

type stubFlags struct {
	res runtimecfg.FlagResult
}

func (s stubFlags) Evaluate(_ context.Context, _ string, _ runtimecfg.FlagSubject) (runtimecfg.FlagResult, error) {
	return s.res, nil
}

func TestLoadOverlaysDefaults(t *testing.T) {
	type cfg struct {
		MaxItems int    `json:"maxItems"`
		Mode     string `json:"mode"`
	}
	defaults := cfg{MaxItems: 50, Mode: "auto"}
	got, ver, err := runtimecfg.Load(context.Background(), nil, "demo", defaults)
	if err != nil || ver != 0 || got != defaults {
		t.Fatalf("nil reader: got=%+v ver=%d err=%v", got, ver, err)
	}
	r := stubReader{data: map[string][]byte{"demo": []byte(`{"maxItems":120}`)}, version: 3}
	got, ver, err = runtimecfg.Load(context.Background(), r, "demo", defaults)
	if err != nil || ver != 3 || got.MaxItems != 120 || got.Mode != "auto" {
		t.Fatalf("overlay: got=%+v ver=%d err=%v", got, ver, err)
	}
}

func TestIsEnabledHelper(t *testing.T) {
	if !runtimecfg.IsEnabled(context.Background(), nil, "k", runtimecfg.FlagSubject{}, true) {
		t.Fatal("expected default true when evaluator nil")
	}
	ev := stubFlags{res: runtimecfg.FlagResult{Key: "k", Enabled: false, Reason: "kill_switch", KillSwitched: true}}
	if runtimecfg.IsEnabled(context.Background(), ev, "k", runtimecfg.FlagSubject{}, true) {
		t.Fatal("expected false from kill_switch")
	}
	nf := stubFlags{res: runtimecfg.FlagResult{Key: "k", Enabled: false, Reason: "not_found"}}
	if !runtimecfg.IsEnabled(context.Background(), nf, "k", runtimecfg.FlagSubject{}, true) {
		t.Fatal("expected fallback to default on not_found")
	}
}
