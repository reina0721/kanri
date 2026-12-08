package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// SurfaceChange classifies one difference between baseline and current surface locks.
type SurfaceChange struct {
	Surface  string `json:"surface"`  // http-route | openapi | config | storage-descriptor | storage-driver | persistence-model
	Kind     string `json:"kind"`     // added | removed | modified
	Breaking bool   `json:"breaking"` // true when an existing wire/config/storage/persistence contract shrinks or mutates
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
}

// DiffReport summarizes all changes between two SurfaceLock snapshots.
type DiffReport struct {
	Equal         bool            `json:"equal"`
	HasBreaking   bool            `json:"hasBreaking"`
	BreakingCount int             `json:"breakingCount"`
	AdditiveCount int             `json:"additiveCount"`
	Changes       []SurfaceChange `json:"changes,omitempty"`
}

// DiffSurface compares before (committed lock) with after (live source scan).
func DiffSurface(before, after SurfaceLock) DiffReport {
	var changes []SurfaceChange

	// 1. HTTP routes
	beforeRoutes := map[string]RouteSurface{}
	for _, r := range before.HTTPRoutes {
		beforeRoutes[r.Route] = r
	}
	afterRoutes := map[string]RouteSurface{}
	for _, r := range after.HTTPRoutes {
		afterRoutes[r.Route] = r
	}
	for route, br := range beforeRoutes {
		if _, ok := afterRoutes[route]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "http-route",
				Kind:     "removed",
				Breaking: true,
				Subject:  route,
				Detail:   fmt.Sprintf("HTTP route %q (owner %s) was removed", route, br.Leaf),
			})
		}
	}
	for route, ar := range afterRoutes {
		if _, ok := beforeRoutes[route]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "http-route",
				Kind:     "added",
				Breaking: false,
				Subject:  route,
				Detail:   fmt.Sprintf("HTTP route %q added in %s", route, ar.Leaf),
			})
		}
	}

	// 2. OpenAPI digests
	beforeOA := map[string]string{}
	for _, o := range before.OpenAPIFiles {
		beforeOA[o.Leaf] = o.SHA256
	}
	afterOA := map[string]string{}
	for _, o := range after.OpenAPIFiles {
		afterOA[o.Leaf] = o.SHA256
	}
	for leaf, oldSum := range beforeOA {
		newSum, ok := afterOA[leaf]
		if !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "openapi",
				Kind:     "removed",
				Breaking: true,
				Subject:  leaf,
				Detail:   fmt.Sprintf("openapi.yaml removed from %s", leaf),
			})
		} else if oldSum != newSum {
			changes = append(changes, SurfaceChange{
				Surface:  "openapi",
				Kind:     "modified",
				Breaking: false,
				Subject:  leaf,
				Detail:   fmt.Sprintf("openapi.yaml modified in %s", leaf),
			})
		}
	}
	for leaf := range afterOA {
		if _, ok := beforeOA[leaf]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "openapi",
				Kind:     "added",
				Breaking: false,
				Subject:  leaf,
				Detail:   fmt.Sprintf("openapi.yaml added in %s", leaf),
			})
		}
	}

	// 3. Config keys
	beforeCfg := map[string][]string{}
	for _, c := range before.ConfigUnits {
		beforeCfg[c.Unit] = c.Keys
	}
	afterCfg := map[string][]string{}
	for _, c := range after.ConfigUnits {
		afterCfg[c.Unit] = c.Keys
	}
	for unit, oldKeys := range beforeCfg {
		newKeys, ok := afterCfg[unit]
		if !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "config",
				Kind:     "removed",
				Breaking: true,
				Subject:  unit,
				Detail:   fmt.Sprintf("config unit %q removed (keys: %v)", unit, oldKeys),
			})
			continue
		}
		for _, k := range oldKeys {
			if !slices.Contains(newKeys, k) {
				changes = append(changes, SurfaceChange{
					Surface:  "config",
					Kind:     "removed",
					Breaking: true,
					Subject:  unit + ":" + k,
					Detail:   fmt.Sprintf("config key %q removed from unit %q", k, unit),
				})
			}
		}
		for _, k := range newKeys {
			if !slices.Contains(oldKeys, k) {
				changes = append(changes, SurfaceChange{
					Surface:  "config",
					Kind:     "added",
					Breaking: false,
					Subject:  unit + ":" + k,
					Detail:   fmt.Sprintf("config key %q added to unit %q", k, unit),
				})
			}
		}
	}
	for unit, newKeys := range afterCfg {
		if _, ok := beforeCfg[unit]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "config",
				Kind:     "added",
				Breaking: false,
				Subject:  unit,
				Detail:   fmt.Sprintf("config unit %q added (keys: %v)", unit, newKeys),
			})
		}
	}

	// 4. Storage descriptors (storage.descriptors@1)
	changes = append(changes, diffSlotSurface("storage-descriptor", "storage.descriptors", before.StorageDescriptors, after.StorageDescriptors)...)

	// 5. Storage drivers (storage.drivers@1)
	changes = append(changes, diffSlotSurface("storage-driver", "storage.drivers", before.StorageDrivers, after.StorageDrivers)...)

	// 6. Persisted datastore models (ds / internal store json tags)
	beforeModels := map[string]PersistenceModelSurface{}
	for _, m := range before.PersistenceModels {
		beforeModels[m.Pkg+"."+m.Struct] = m
	}
	afterModels := map[string]PersistenceModelSurface{}
	for _, m := range after.PersistenceModels {
		afterModels[m.Pkg+"."+m.Struct] = m
	}
	for id, oldM := range beforeModels {
		newM, ok := afterModels[id]
		if !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "persistence-model",
				Kind:     "removed",
				Breaking: true,
				Subject:  id,
				Detail:   fmt.Sprintf("persisted struct %q removed (fields: %v)", id, oldM.Fields),
			})
			continue
		}
		for _, f := range oldM.Fields {
			if !slices.Contains(newM.Fields, f) {
				changes = append(changes, SurfaceChange{
					Surface:  "persistence-model",
					Kind:     "removed",
					Breaking: true,
					Subject:  id + "." + f,
					Detail:   fmt.Sprintf("persisted field %q removed or renamed on %s", f, id),
				})
			}
		}
		for _, f := range newM.Fields {
			if !slices.Contains(oldM.Fields, f) {
				changes = append(changes, SurfaceChange{
					Surface:  "persistence-model",
					Kind:     "added",
					Breaking: false,
					Subject:  id + "." + f,
					Detail:   fmt.Sprintf("persisted field %q added on %s", f, id),
				})
			}
		}
	}
	for id, newM := range afterModels {
		if _, ok := beforeModels[id]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  "persistence-model",
				Kind:     "added",
				Breaking: false,
				Subject:  id,
				Detail:   fmt.Sprintf("persisted struct %q added (fields: %v)", id, newM.Fields),
			})
		}
	}

	slices.SortFunc(changes, func(a, b SurfaceChange) int {
		if c := strings.Compare(a.Surface, b.Surface); c != 0 {
			return c
		}
		if c := strings.Compare(a.Subject, b.Subject); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})

	rep := DiffReport{
		Equal:   len(changes) == 0,
		Changes: changes,
	}
	for _, ch := range changes {
		if ch.Breaking {
			rep.HasBreaking = true
			rep.BreakingCount++
		} else {
			rep.AdditiveCount++
		}
	}
	return rep
}

func diffSlotSurface(surface, slotLabel string, before, after []SlotSurface) []SurfaceChange {
	var changes []SurfaceChange
	beforeMap := map[string][]string{}
	for _, s := range before {
		beforeMap[s.Unit] = s.IDs
	}
	afterMap := map[string][]string{}
	for _, s := range after {
		afterMap[s.Unit] = s.IDs
	}
	for unit, oldIDs := range beforeMap {
		newIDs, ok := afterMap[unit]
		if !ok {
			changes = append(changes, SurfaceChange{
				Surface:  surface,
				Kind:     "removed",
				Breaking: true,
				Subject:  unit,
				Detail:   fmt.Sprintf("%s unit %q removed", slotLabel, unit),
			})
			continue
		}
		for _, id := range oldIDs {
			if !slices.Contains(newIDs, id) {
				changes = append(changes, SurfaceChange{
					Surface:  surface,
					Kind:     "removed",
					Breaking: true,
					Subject:  unit + ":" + id,
					Detail:   fmt.Sprintf("%s ID %q removed from %q", slotLabel, id, unit),
				})
			}
		}
		for _, id := range newIDs {
			if !slices.Contains(oldIDs, id) {
				changes = append(changes, SurfaceChange{
					Surface:  surface,
					Kind:     "added",
					Breaking: false,
					Subject:  unit + ":" + id,
					Detail:   fmt.Sprintf("%s ID %q added to %q", slotLabel, id, unit),
				})
			}
		}
	}
	for unit, newIDs := range afterMap {
		if _, ok := beforeMap[unit]; !ok {
			changes = append(changes, SurfaceChange{
				Surface:  surface,
				Kind:     "added",
				Breaking: false,
				Subject:  unit,
				Detail:   fmt.Sprintf("%s unit %q added (%v)", slotLabel, unit, newIDs),
			})
		}
	}
	return changes
}

// ValidateUpgradeGuide enforces the bounded <=500-word 3-section contract on an
// upgrade/compatibility guide acknowledging a breaking contract or persisted schema change.
func ValidateUpgradeGuide(guidePath string) error {
	raw, err := os.ReadFile(guidePath)
	if err != nil {
		return fmt.Errorf("read upgrade guide %s: %w", guidePath, err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, heading := range []string{"## 变更", "## 迁移", "## 回切与双向兼容"} {
		if !strings.Contains(text, heading) {
			return fmt.Errorf("upgrade guide %s missing required section %q", guidePath, heading)
		}
	}
	words := len(strings.Fields(text))
	if words > 500 || len([]rune(text)) > 2500 {
		return fmt.Errorf("upgrade guide %s exceeds concise budget (%d whitespace tokens / %d runes; max 500 tokens / 2500 runes)", guidePath, words, len([]rune(text)))
	}
	return nil
}
