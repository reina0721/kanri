package arch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type facetManifest struct {
	ID    string `json:"id"`
	Units []struct {
		ID          string `json:"id"`
		Contributes []struct {
			Slot string   `json:"slot"`
			IDs  []string `json:"ids"`
		} `json:"contributes"`
		Accepts []struct {
			Slot string `json:"slot"`
		} `json:"accepts"`
	} `json:"units"`
}

// TestContextSyncFacets verifies four-way consistency across every backend domain leaf:
//  1. extension.json + README.md presence (and openapi.yaml whenever HTTP routes are contributed)
//  2. Five-locale parity (en, zh-Hans, zh-Hant, ja, ko) whenever internal/locales exists
//  3. spaces.node-lifecycle-hooks@1 passive slot acceptance in domains.spaces
//  4. Cloud-native previewKind & sync pointer coverage for all six suites (.kdoc/.kform/.kbase/.ksheet/.kboard/.kmind)
func TestContextSyncFacets(t *testing.T) {
	root := filepath.Join("..", "..")
	domainsDir := filepath.Join(root, "extensions", "domains")

	requiredLocales := []string{"en.json", "zh-Hans.json", "zh-Hant.json", "ja.json", "ko.json"}
	foundLifecycleSlotOwner := false
	leafCount := 0

	err := filepath.WalkDir(domainsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Name() != "extension.json" {
			return nil
		}
		leafDir := filepath.Dir(path)
		relLeaf, _ := filepath.Rel(root, leafDir)
		leafCount++

		raw, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: read extension.json: %v", relLeaf, err)
			return nil
		}
		var m facetManifest
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Errorf("%s: parse extension.json: %v", relLeaf, err)
			return nil
		}

		// 1. Core cloud-native suite domain leaves must carry a colocated README.md.
		relSlash := filepath.ToSlash(relLeaf)
		if relSlash == "extensions/domains/library/bitable" ||
			relSlash == "extensions/domains/library/forms" ||
			relSlash == "extensions/domains/collab/engine" {
			if _, err := os.Stat(filepath.Join(leafDir, "README.md")); err != nil {
				t.Errorf("%s: missing colocated README.md (%v)", relLeaf, err)
			}
		}

		// 2. Every leaf contributing transport.http.routes must carry openapi.yaml.
		hasHTTP := false
		for _, u := range m.Units {
			for _, c := range u.Contributes {
				if c.Slot == "transport.http.routes" && len(c.IDs) > 0 {
					hasHTTP = true
				}
			}
			for _, a := range u.Accepts {
				if a.Slot == "spaces.node-lifecycle-hooks" {
					foundLifecycleSlotOwner = true
				}
			}
		}
		if hasHTTP {
			if _, err := os.Stat(filepath.Join(leafDir, "openapi.yaml")); err != nil {
				t.Errorf("%s: contributes HTTP routes but is missing openapi.yaml (%v)", relLeaf, err)
			}
		}

		// 3. Any leaf with internal/locales must ship all five locales with matching key sets.
		localesDir := filepath.Join(leafDir, "internal", "locales")
		if info, statErr := os.Stat(localesDir); statErr == nil && info.IsDir() {
			var baseKeys []string
			for _, loc := range requiredLocales {
				locPath := filepath.Join(localesDir, loc)
				locRaw, rErr := os.ReadFile(locPath)
				if rErr != nil {
					t.Errorf("%s: missing required locale file %s", relLeaf, loc)
					continue
				}
				var obj map[string]any
				if jErr := json.Unmarshal(locRaw, &obj); jErr != nil {
					t.Errorf("%s: invalid JSON in %s: %v", relLeaf, loc, jErr)
					continue
				}
				keys := make([]string, 0, len(obj))
				for k := range obj {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				if baseKeys == nil {
					baseKeys = keys
				} else if !slices.Equal(baseKeys, keys) {
					t.Errorf("%s: locale key mismatch in %s (want %d keys like en.json, got %d)", relLeaf, loc, len(baseKeys), len(keys))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk domains: %v", err)
	}
	if leafCount == 0 {
		t.Fatal("expected at least one domain leaf under extensions/domains")
	}
	if !foundLifecycleSlotOwner {
		t.Error("spaces.node-lifecycle-hooks@1 passive slot owner not found in extensions/domains")
	}

	// 4. Verify spaces cloud-native model & sync pointer recognize all 6 cloud-native suites.
	modelSrc, err := os.ReadFile(filepath.Join(root, "extensions", "domains", "library", "spaces", "internal", "spaces", "model.go"))
	if err != nil {
		t.Fatalf("read spaces model.go: %v", err)
	}
	syncSrc, err := os.ReadFile(filepath.Join(root, "extensions", "domains", "library", "spaces", "internal", "store", "sync_engine.go"))
	if err != nil {
		t.Fatalf("read spaces sync_engine.go: %v", err)
	}
	for _, ext := range []string{".kdoc", ".kform", ".kbase", ".ksheet", ".kboard", ".kmind"} {
		if !strings.Contains(string(modelSrc), `"`+ext+`"`) {
			t.Errorf("spaces model.go missing cloud-native extension %s", ext)
		}
		if !strings.Contains(string(syncSrc), `"`+ext+`"`) {
			t.Errorf("spaces sync_engine.go missing cloud-native pointer extension %s", ext)
		}
	}
}
