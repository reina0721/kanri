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

// TestServerfullStorageDescriptorsAreCompleteAndUnique verifies open-ended
// storage.descriptors@1 invariants without locking a closed-world list of domain names:
//  1. Every selected storage.descriptors contribution ID is unique and hosted by system.storage.registry.
//  2. Core baseline descriptors remain present.
//  3. Any domain leaf on disk that has at least one unit selected in serverfull AND declares
//     a storage.descriptors contributor unit must also have that setup unit selected in serverfull.
func TestServerfullStorageDescriptorsAreCompleteAndUnique(t *testing.T) {
	catalog := serverfull.Catalog()
	graph, err := assemble.Resolve(catalog.Profile, catalog.Manifests)
	if err != nil {
		t.Fatal(err)
	}
	if got := graph.Hosts["storage.descriptors@1"]; got != "system.storage.registry" {
		t.Fatalf("storage.descriptors@1 host = %q, want system.storage.registry", got)
	}
	if got := graph.Hosts["storage.drivers@1"]; got != "system.storage.drivers" {
		t.Fatalf("storage.drivers@1 host = %q, want system.storage.drivers", got)
	}
	selected := make(map[string]bool, len(catalog.Profile.Selected))
	for _, id := range catalog.Profile.Selected {
		selected[id] = true
	}

	seen := map[string]string{}
	var got []string
	for id, u := range graph.Units {
		for _, c := range u.Contributes {
			if c.Slot != "storage.descriptors" {
				continue
			}
			for _, descID := range c.IDs {
				if prev, dup := seen[descID]; dup {
					t.Errorf("duplicate storage.descriptors contribution %q from both %s and %s", descID, prev, id)
				}
				seen[descID] = id
				got = append(got, descID)
			}
		}
	}
	for _, baseline := range []string{
		"domains.accounts",
		"domains.rbac",
		"domains.teams",
		"domains.blobs",
		"domains.acl",
		"domains.spaces",
		"domains.sync",
		"domains.runtimeconfig",
		"domains.systemupdate",
		"system.jobs",
		"system.auditstore",
	} {
		if seen[baseline] == "" {
			t.Errorf("serverfull missing baseline storage.descriptors contribution %q (got %v)", baseline, got)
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
				if c.Slot == "storage.descriptors" {
					setupUnits = append(setupUnits, u.ID)
				}
			}
		}
		if !leafSelected {
			continue
		}
		for _, setupUnit := range setupUnits {
			if !selected[setupUnit] {
				t.Errorf("%s is selected in serverfull but omits its declared storage.descriptors unit %s", filepath.ToSlash(path), setupUnit)
			}
		}
	}
	slices.Sort(got)
	t.Logf("verified %d unique storage.descriptors contributions across selected serverfull leaves", len(got))
}
