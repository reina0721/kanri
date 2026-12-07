package compat_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// TestServerfullDatabaseSetupContributionsAreCompleteAndUnique verifies open-ended
// database.setup invariants without locking a closed-world list of domain names:
//  1. Every selected database.setup contribution ID is unique and hosted by system.database.pool.
//  2. Core baseline setups (accounts, assets, rbac, video-management) remain present.
//  3. Any domain leaf on disk that has at least one unit selected in serverfull AND declares
//     a database.setup contributor unit must also have that setup unit selected in serverfull.
func TestServerfullDatabaseSetupContributionsAreCompleteAndUnique(t *testing.T) {
	catalog := serverfull.Catalog()
	graph, err := assemble.Resolve(catalog.Profile, catalog.Manifests)
	if err != nil {
		t.Fatal(err)
	}
	if got := graph.Hosts["database.setup@1"]; got != "system.database.pool" {
		t.Fatalf("database.setup@1 host = %q, want system.database.pool", got)
	}
	selected := make(map[string]bool, len(catalog.Profile.Selected))
	for _, id := range catalog.Profile.Selected {
		selected[id] = true
	}

	seen := map[string]string{}
	var got []string
	for id, u := range graph.Units {
		for _, c := range u.Contributes {
			if c.Slot != "database.setup" {
				continue
			}
			for _, setupID := range c.IDs {
				if prev, dup := seen[setupID]; dup {
					t.Errorf("duplicate database.setup contribution %q from both %s and %s", setupID, prev, id)
				}
				seen[setupID] = id
				got = append(got, setupID)
			}
		}
	}
	for _, baseline := range []string{"accounts", "rbac", "teams", "blobs", "acl", "spaces", "sync"} {
		if seen[baseline] == "" {
			t.Errorf("serverfull missing baseline database.setup contribution %q (got %v)", baseline, got)
		}
	}

	manifests, err := filepath.Glob(filepath.Join("..", "..", "extensions", "domains", "*", "*", "extension.json"))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("discover domain manifests: %v", err)
	}
	for _, path := range manifests {
		var m spi.Manifest
		if err := manifestfile.Read(path, &m); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		leafSelected := false
		var setupUnits []string
		for _, u := range m.Units {
			if selected[u.ID] {
				leafSelected = true
			}
			for _, c := range u.Contributes {
				if c.Slot == "database.setup" {
					setupUnits = append(setupUnits, u.ID)
				}
			}
		}
		if !leafSelected {
			continue
		}
		for _, setupUnit := range setupUnits {
			if !selected[setupUnit] {
				t.Errorf("%s is selected in serverfull but omits its declared database.setup unit %s", filepath.ToSlash(path), setupUnit)
			}
		}
	}
	slices.Sort(got)
	t.Logf("verified %d unique database.setup contributions across selected serverfull domain leaves", len(got))
}
