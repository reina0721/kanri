package emit

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestManagedPublicationAndReadOnlyCheck(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	text := Marker + "\n// extcatalog profile p; input sha256:" + strings.Repeat("0", 64) + "\n\npackage p\n"
	files := map[string][]byte{"catalog_gen.go": []byte(text)}
	if err := Reconcile(dir, cache, "p", files, true); err == nil {
		t.Fatal("check accepted missing file")
	}
	if err := Reconcile(dir, cache, "p", files, false); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "catalog_gen.go")
	bad := []byte(text + "// changed\n")
	if err := os.WriteFile(target, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Reconcile(dir, cache, "p", files, true); err == nil {
		t.Fatal("check accepted hand changes")
	}
	after, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(bad, after) {
		t.Fatal("check changed source")
	}
	extra := filepath.Join(dir, "catalog_orphan_gen.go")
	if err := os.WriteFile(extra, []byte("package p\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Reconcile(dir, cache, "p", files, false); err == nil {
		t.Fatal("generator accepted an impersonated managed source")
	}
	if _, err := os.Stat(extra); err != nil {
		t.Fatal("generator deleted unverified code")
	}
}

func TestConcurrentPublicationIsSerialized(t *testing.T) {
	cache := t.TempDir()
	var mu sync.Mutex
	active := 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			unlock, err := Lock(ctx, cache)
			if err != nil {
				t.Error(err)
				return
			}
			defer unlock()
			mu.Lock()
			active++
			if active != 1 {
				t.Error("two active publishers")
			}
			mu.Unlock()
			time.Sleep(3 * time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
		})
	}
	wg.Wait()
}
