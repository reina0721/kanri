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
}
