// Command surfacecheck maintains and verifies backend/docs/specs/surface-lock.json
// across HTTP routes, OpenAPI fragments, declared configuration keys,
// storage.descriptors and storage.drivers slots, and persisted datastore record tags.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func runSurfaceCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: surfacecheck <check|record> [-root backend-dir] [-lock path] [-upgrade-guide path]")
		return 2
	}
	mode := args[0]
	if mode != "check" && mode != "record" {
		fmt.Fprintf(stderr, "unknown mode %q (want check or record)\n", mode)
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	fs := flag.NewFlagSet("surfacecheck "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", cwd, "backend module root directory")
	lockPath := fs.String("lock", "", "surface lock file path (default <root>/docs/specs/surface-lock.json)")
	upgradeGuide := fs.String("upgrade-guide", "", "path to upgrade/compatibility guide required when recording breaking changes")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	targetLock := *lockPath
	if targetLock == "" {
		targetLock = filepath.Join(absRoot, "docs", "specs", "surface-lock.json")
	}

	current, err := ScanSurface(absRoot)
	if err != nil {
		fmt.Fprintf(stderr, "SURFACE_SCAN_FAILED: %v\n", err)
		return 1
	}

	var existing SurfaceLock
	hasExisting := false
	if raw, readErr := os.ReadFile(targetLock); readErr == nil {
		if err := json.Unmarshal(raw, &existing); err != nil {
			fmt.Fprintf(stderr, "SURFACE_LOCK_CORRUPT: %s: %v\n", targetLock, err)
			return 1
		}
		hasExisting = true
	} else if !os.IsNotExist(readErr) {
		fmt.Fprintln(stderr, readErr)
		return 1
	}

	if mode == "check" {
		if !hasExisting {
			fmt.Fprintf(stderr, "SURFACE_LOCK_MISSING: %s does not exist; run 'go run ./tools/surfacecheck record' first\n", targetLock)
			return 1
		}
		diff := DiffSurface(existing, current)
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		// Best-effort diagnostic JSON output to CLI stdout; exit status reflects diff.Equal.
		_ = enc.Encode(diff)
		if !diff.Equal {
			if diff.HasBreaking {
				fmt.Fprintf(stderr, "BREAKING_SURFACE_DRIFT: %d breaking and %d additive change(s) detected against %s; write an upgrade guide under backend/docs/changelog/upgrades/ and run 'surfacecheck record -upgrade-guide <file>'\n",
					diff.BreakingCount, diff.AdditiveCount, targetLock)
			} else {
				fmt.Fprintf(stderr, "SURFACE_DRIFT: %d additive/modified change(s) detected against %s; refresh with 'go run ./tools/surfacecheck record'\n",
					diff.AdditiveCount, targetLock)
			}
			return 1
		}
		return 0
	}

	// mode == "record"
	if hasExisting {
		diff := DiffSurface(existing, current)
		if diff.HasBreaking {
			if *upgradeGuide == "" {
				enc := json.NewEncoder(stderr)
				enc.SetIndent("", "  ")
				// Best-effort diagnostic diff printout before returning non-zero exit code.
				_ = enc.Encode(diff)
				fmt.Fprintln(stderr, "BREAKING_SURFACE_CHANGE: recording breaking removals/renames requires -upgrade-guide backend/docs/changelog/upgrades/<vX-topic>.md")
				return 1
			}
			if err := ValidateUpgradeGuide(*upgradeGuide); err != nil {
				fmt.Fprintf(stderr, "INVALID_UPGRADE_GUIDE: %v\n", err)
				return 1
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(targetLock), 0755); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	encoded, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(targetLock, encoded, 0644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	// Best-effort summary JSON output after surface lock file has been written.
	_ = enc.Encode(map[string]any{
		"recorded":           filepath.ToSlash(targetLock),
		"schema":             current.Schema,
		"httpRoutes":         len(current.HTTPRoutes),
		"configUnits":        len(current.ConfigUnits),
		"storageDescriptors": len(current.StorageDescriptors),
		"storageDrivers":     len(current.StorageDrivers),
		"persistenceModels":  len(current.PersistenceModels),
	})
	return 0
}

func main() {
	os.Exit(runSurfaceCLI(os.Args[1:], os.Stdout, os.Stderr))
}
