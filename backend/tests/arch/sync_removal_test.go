package arch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func writeRemovalFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func writeRemovalProfile(f *archiveFixture, id string, selected []string) {
	f.t.Helper()
	sorted := slices.Clone(selected)
	slices.Sort(sorted)
	b, err := json.MarshalIndent(spi.Profile{Format: 1, ID: id, Selected: sorted}, "", "  ")
	if err != nil {
		f.t.Fatal(err)
	}
	writeRemovalFile(f.t, filepath.Join(f.dir, "extensions/catalog", id, "profile.json"), append(b, '\n'))
}

func regenerateRemovalProfile(f *archiveFixture, id string) {
	f.t.Helper()
	old, err := filepath.Glob(filepath.Join(f.dir, "extensions/catalog", id, "*_gen.go"))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, path := range old {
		f.remove("extensions/catalog/" + id + "/" + filepath.Base(path))
	}
	f.catalog("generate", id, 0)
}

// TestSyncDesktopPhysicalRemoval proves Kanri's leaf independence invariant:
// physically deleting extensions/domains/sync/desktop and removing domains.sync.*
// from serverfull regenerates, passes extcatalog check, and cold-builds cleanly
// with zero remaining references or embedded strings from the deleted leaf.
func TestSyncDesktopPhysicalRemoval(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping physical removal cold-build test in -short mode")
	}
	f := platformCheckout(t, "sync-desktop-removal")
	f.remove("extensions/domains/sync/desktop")

	profPath := filepath.Join(f.dir, "extensions/catalog/serverfull/profile.json")
	raw, err := os.ReadFile(profPath)
	if err != nil {
		t.Fatal(err)
	}
	var prof spi.Profile
	if err := json.Unmarshal(raw, &prof); err != nil {
		t.Fatal(err)
	}
	filtered := make([]string, 0, len(prof.Selected))
	for _, id := range prof.Selected {
		if strings.HasPrefix(id, "domains.sync.") {
			continue
		}
		filtered = append(filtered, id)
	}
	writeRemovalProfile(f, "serverfull", filtered)
	regenerateRemovalProfile(f, "serverfull")
	f.catalog("check", "serverfull", 0)

	genBytes, err := os.ReadFile(filepath.Join(f.dir, "extensions/catalog/serverfull/catalog_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(genBytes), "domains/sync/desktop") {
		t.Fatal("generated serverfull catalog still contains residue referencing domains/sync/desktop")
	}
	f.command("build server without sync/desktop", "go", []string{"build", "./cmd/server"}, 0)
}
