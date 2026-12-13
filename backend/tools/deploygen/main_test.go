package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallersAreCurrent(t *testing.T) {
	files, err := render(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: stale installer, run ./tools/go --fast run ./tools/deploygen from backend", path)
		}
	}

	wantBins := map[string]string{
		"backend":          "kanri-linux-$TARGETARCH",
		"realtime-gateway": "realtime-gateway-linux-$TARGETARCH",
		"async-worker":     "async-worker-linux-$TARGETARCH",
		"data-maintenance": "data-maintenance-linux-$TARGETARCH",
		"system-updater":   "system-updater-linux-$TARGETARCH",
	}
	for svc, bin := range wantBins {
		p := filepath.Join("..", "..", "..", "deploy", svc, "Dockerfile")
		content, ok := files[p]
		if !ok {
			t.Fatalf("missing rendered Dockerfile for %s", svc)
		}
		if !bytes.Contains(content, []byte(bin)) {
			t.Errorf("%s: expected Dockerfile to extract %q matching localrelease bundle layout", svc, bin)
		}
	}
}
