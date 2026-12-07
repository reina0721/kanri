package main

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestProfilesDiscoverEveryCatalogDirectory(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "extensions", "catalog")
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := profiles(root); err == nil {
		t.Fatal("expected an empty catalog to fail verification")
	}
	for _, name := range []string{"worker", "serverfull", "minimal"} {
		if err := os.Mkdir(filepath.Join(directory, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "README.md"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	got, err := profiles(root)
	if err != nil || !slices.Equal(got, []string{"minimal", "serverfull", "worker"}) {
		t.Fatalf("discovered %v: %v", got, err)
	}
}

func TestPrepareConcurrentCheckout(t *testing.T) {
	root := t.TempDir()
	for _, module := range []string{".", "kernel", "contracts"} {
		dir := filepath.Join(root, module)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.test/check\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			if err := prepare(root); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	data, err := os.ReadFile(filepath.Join(root, ".cache", "go.work"))
	if err != nil || string(data) != workspace {
		t.Fatalf("workspace content %q: %v", data, err)
	}
}
