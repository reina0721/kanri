package arch_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestCatalogStorageAndBlobUsesParity enforces that every domain unit in serverfull
// contributing storage.descriptors@1 or blobs.uses@1 is also registered in asyncworker
// (preventing silent two-phase blob GC deletion or skipped /storage migrations), and every
// serverfull domain unit contributing storage.descriptors@1 or maintenance.inspect@1 is
// registered in datamaintain.
func TestCatalogStorageAndBlobUsesParity(t *testing.T) {
	root := projectRoot(t)
	readProfile := func(profile string) map[string]bool {
		t.Helper()
		var choice struct {
			Selected []string `json:"selected"`
		}
		data, err := os.ReadFile(filepath.Join(root, "extensions/catalog", profile, "profile.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &choice); err != nil {
			t.Fatal(err)
		}
		set := make(map[string]bool, len(choice.Selected))
		for _, id := range choice.Selected {
			set[id] = true
		}
		return set
	}

	serverfull := readProfile("serverfull")
	asyncworker := readProfile("asyncworker")
	datamaintain := readProfile("datamaintain")

	type unitManifest struct {
		ID          string `json:"id"`
		Contributes []struct {
			Slot string `json:"slot"`
		} `json:"contributes"`
	}

	// Units scoped strictly to HTTP-only or interactive auth/token domains that do not run
	// inside asyncworker or datamaintain are explicitly enumerated here so any new domain leaf
	// fails closed by default.
	asyncWorkerSetupExempt := map[string]bool{
		"domains.invitations.setup":  true,
		"domains.passkeys.setup":     true,
		"domains.pats.setup":         true,
		"domains.sync.setup":         true,
		"domains.systemupdate.setup": true,
		"domains.verification.setup": true,
	}
	dataMaintainSetupExempt := map[string]bool{
		"domains.ai.setup":            true,
		"domains.auditquery.setup":    true,
		"domains.cluster.setup":       true,
		"domains.federation.setup":    true,
		"domains.passkeys.setup":      true,
		"domains.pats.setup":          true,
		"domains.runtimeconfig.setup": true,
		"domains.storageadmin.setup":  true,
	}

	var missingAsyncBlobUses []string
	var missingAsyncSetup []string
	var missingMaintainSetup []string
	var missingMaintainInspect []string

	err := filepath.WalkDir(filepath.Join(root, "extensions/domains"), func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.Name() != "extension.json" {
			return nil
		}
		data, rErr := os.ReadFile(file)
		if rErr != nil {
			return rErr
		}
		var manifest struct {
			Units []unitManifest `json:"units"`
		}
		if uErr := json.Unmarshal(data, &manifest); uErr != nil {
			return uErr
		}
		for _, unit := range manifest.Units {
			if !serverfull[unit.ID] {
				continue
			}
			for _, contrib := range unit.Contributes {
				switch contrib.Slot {
				case "blobs.uses":
					if !asyncworker[unit.ID] {
						missingAsyncBlobUses = append(missingAsyncBlobUses, unit.ID)
					}
				case "storage.descriptors":
					if !asyncworker[unit.ID] && !asyncWorkerSetupExempt[unit.ID] {
						missingAsyncSetup = append(missingAsyncSetup, unit.ID)
					}
					if !datamaintain[unit.ID] && !dataMaintainSetupExempt[unit.ID] {
						missingMaintainSetup = append(missingMaintainSetup, unit.ID)
					}
				case "maintenance.inspect":
					if !datamaintain[unit.ID] {
						missingMaintainInspect = append(missingMaintainInspect, unit.ID)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(missingAsyncBlobUses)
	slices.Sort(missingAsyncSetup)
	slices.Sort(missingMaintainSetup)
	slices.Sort(missingMaintainInspect)

	if len(missingAsyncBlobUses) > 0 {
		t.Errorf("serverfull blobs.uses@1 units missing from asyncworker (risk of orphan GC deleting live attachments): %v", missingAsyncBlobUses)
	}
	if len(missingAsyncSetup) > 0 {
		t.Errorf("serverfull storage.descriptors@1 units missing from asyncworker (risk of skipped /storage migrations): %v", missingAsyncSetup)
	}
	if len(missingMaintainSetup) > 0 {
		t.Errorf("serverfull storage.descriptors@1 units missing from datamaintain: %v", missingMaintainSetup)
	}
	if len(missingMaintainInspect) > 0 {
		t.Errorf("serverfull maintenance.inspect@1 units missing from datamaintain: %v", missingMaintainInspect)
	}
}
