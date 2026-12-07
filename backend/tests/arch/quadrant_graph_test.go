package arch_test

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

type gateUnit struct {
	owner, file, manifest string
	spi.Declaration
}
type gateInventory struct {
	units    map[string]gateUnit
	all      []gateUnit
	profiles []spi.Profile
}

func readGateInventory(t *testing.T, root string) gateInventory {
	t.Helper()
	g := gateInventory{units: map[string]gateUnit{}}
	for _, pattern := range []string{"extensions/*/*/extension.json", "extensions/domains/*/*/extension.json", "extensions/catalog/*/profile.json"} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			rel, err := filepath.Rel(root, file)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(file) == "profile.json" {
				var p spi.Profile
				if err := manifestfile.Read(file, &p); err != nil {
					t.Fatal(err)
				}
				g.profiles = append(g.profiles, p)
				continue
			}
			var manifest manifestfile.ExtensionFile
			if err := manifestfile.Read(file, &manifest); err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			owner := strings.TrimSuffix(rel, "/extension.json")
			for _, d := range manifest.Units {
				u := gateUnit{owner: owner, file: rel, manifest: manifest.ID, Declaration: d}
				g.all = append(g.all, u)
				g.units[d.ID] = u
			}
		}
	}
	return g
}

func (g gateInventory) declarations() []gateUnit {
	if g.all != nil {
		return g.all
	}
	var out []gateUnit
	for _, v := range g.units {
		out = append(out, v)
	}
	return out
}

func (g gateInventory) selectedOwners(t *testing.T, ms []spi.Manifest) map[string]gateUnit {
	t.Helper()
	owners := map[string]gateUnit{}
	for _, m := range ms {
		for _, d := range m.Units {
			var found []gateUnit
			for _, u := range g.declarations() {
				if u.ID == d.ID && u.manifest == m.ID && u.Register == d.Register {
					found = append(found, u)
				}
			}
			if len(found) > 1 {
				found = slices.DeleteFunc(found, func(u gateUnit) bool { return !reflect.DeepEqual(u.Declaration, d) })
			}
			if len(found) != 1 {
				t.Fatalf("selected %s/%s: ambiguous physical declarations %v", m.ID, d.ID, found)
			}
			owners[d.ID] = found[0]
		}
	}
	return owners
}

func quadrant(owner string) int {
	parts := strings.Split(owner, "/")
	if len(parts) < 3 || parts[0] != "extensions" {
		return -1
	}
	switch parts[1] {
	case "system":
		return 0
	case "integrations":
		return 1
	case "platform":
		return 2
	case "domains":
		return 3
	}
	return -1
}
func activeDirection(profile string, consumer, provider gateUnit, key string) string {
	from, to := quadrant(consumer.owner), quadrant(provider.owner)
	if from >= 0 && to >= 0 && from >= to {
		return ""
	}
	return fmt.Sprintf("%s: profile=%s owner=%s symbol=%s unit=%s requires %s -> %s (%s); bind an owner-neutral port or collect a passive contribution at the receiver", consumer.file, profile, consumer.owner, consumer.Register, consumer.ID, key, provider.ID, provider.owner)
}
func keyMajor(name string, major uint16) string { return fmt.Sprintf("%s@%d", name, major) }

func declaredDirections(g gateInventory) []string {
	var issues []string
	providers := map[string][]gateUnit{}
	for _, u := range g.declarations() {
		for _, v := range u.Provides {
			k := keyMajor(v.Name, v.Version.Major)
			providers[k] = append(providers[k], u)
		}
	}
	for _, u := range g.declarations() {
		for _, n := range u.Requires {
			k := keyMajor(n.Name, n.Range.Major)
			for _, p := range providers[k] {
				for _, v := range p.Provides {
					if v.Name != n.Name || v.Version.Major != n.Range.Major || v.Version.Minor < n.Range.MinMinor || v.Version.Minor > n.Range.MaxMinor {
						continue
					}
					if issue := activeDirection("declared", u, p, k); issue != "" {
						issues = append(issues, issue)
					}
				}
			}
		}
	}
	// Dormant declarations also need a possible receiver and an explicit
	// lifecycle predecessor. Optional predecessors can be absent from a product.
	slots := map[string]bool{}
	for _, u := range g.declarations() {
		for _, h := range u.Accepts {
			slots[keyMajor(h.Slot, h.Major)] = true
		}
	}
	for _, u := range g.declarations() {
		for _, c := range u.Contributes {
			k := keyMajor(c.Slot, c.Major)
			if !slots[k] {
				issues = append(issues, fmt.Sprintf("%s: owner=%s symbol=%s contributes %s with no declared receiver", u.file, u.owner, u.Register, k))
			}
		}
		for _, a := range u.After {
			if _, ok := g.units[a]; !ok {
				issues = append(issues, fmt.Sprintf("%s: owner=%s symbol=%s after %s with no declared unit", u.file, u.owner, u.Register, a))
			}
		}
		for _, a := range u.AfterIfSelected {
			if _, ok := g.units[a]; !ok {
				issues = append(issues, fmt.Sprintf("%s: owner=%s symbol=%s afterIfSelected %s with no declared unit", u.file, u.owner, u.Register, a))
			}
		}
	}
	slices.Sort(issues)
	return slices.Compact(issues)
}

type gateEdge struct{ kind, from, to, key string }

func selectedDirections(profile spi.Profile, units map[string]gateUnit, plan assemble.Resolution) ([]gateEdge, []string) {
	var edges []gateEdge
	var issues []string
	add := func(kind, from, to, key string) { edges = append(edges, gateEdge{kind, from, to, key}) }
	for id, d := range plan.Units {
		u := units[id]
		for _, n := range d.Requires {
			k := keyMajor(n.Name, n.Range.Major)
			provider := plan.Providers[id][k]
			if provider == "" {
				if !n.Optional {
					issues = append(issues, fmt.Sprintf("%s: %s %s mandatory %s is unresolved", u.file, profile.ID, id, k))
				}
				add("optional-empty", id, "", k)
				continue
			}
			add("requires", id, provider, k)
			if issue := activeDirection(profile.ID, u, units[provider], k); issue != "" {
				issues = append(issues, issue)
			}
		}
		for _, slot := range d.Contributes {
			k := keyMajor(slot.Slot, slot.Major)
			receiver := plan.Hosts[k]
			add("contributes", id, receiver, k)
			if receiver == "" {
				issues = append(issues, fmt.Sprintf("%s: %s %s has no receiver for %s", u.file, profile.ID, id, k))
			}
		}
		for _, after := range d.After {
			add("after", id, after, "")
		}
		for _, after := range d.AfterIfSelected {
			if _, ok := plan.Units[after]; ok {
				add("afterIfSelected", id, after, "")
			}
		}
	}
	for _, e := range edges {
		var required bool
		switch e.kind {
		case "requires", "after", "afterIfSelected":
			required = true
		case "contributes":
			for _, s := range units[e.to].Accepts {
				if keyMajor(s.Slot, s.Major) == e.key {
					required = s.AfterContributors
					break
				}
			}
		}
		if !required {
			continue
		}
		before, after := e.to, e.from
		if e.kind == "contributes" {
			before, after = e.from, e.to
		}
		if before == after {
			continue
		}
		if !slices.ContainsFunc(plan.Edges, func(x host.Edge) bool { return x.From == before && x.To == after }) {
			issues = append(issues, fmt.Sprintf("%s: profile=%s %s %s -> %s key=%s missing lifecycle edge", units[e.from].file, profile.ID, e.kind, e.from, e.to, e.key))
		}
	}
	slices.Sort(issues)
	return edges, issues
}

func TestQuadrantRequirementsAndContributions(t *testing.T) {
	root := projectRoot(t)
	g := readGateInventory(t, root)
	tool := filepath.Join(t.TempDir(), exeName("extcatalog"))
	goOutput(t, root, "build", "-o", tool, "./tools/extcatalog")
	for _, issue := range declaredDirections(g) {
		t.Error(issue)
	}
	for _, p := range g.profiles {
		t.Run(p.ID, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), tool, "describe", "-root", root, "-profile", p.ID)
			cmd.Dir, cmd.Env = root, testcheckout.BuildEnv()
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("describe: %v: %s", err, output)
			}
			var manifests []spi.Manifest
			if err = json.Unmarshal(output, &manifests); err != nil {
				t.Fatal(err)
			}
			selected := g.selectedOwners(t, manifests)
			plan, err := assemble.Resolve(p, manifests)
			if err != nil {
				t.Fatal(err)
			}
			edges, issues := selectedDirections(p, selected, plan)
			for _, issue := range issues {
				t.Error(issue)
			}
			kinds := map[string]int{}
			for _, e := range edges {
				kinds[e.kind]++
			}
			t.Logf("selected %d units, edge counts %v", len(plan.Units), kinds)
		})
	}
}

func TestQuadrantGraphExamples(t *testing.T) {
	// Identity follows the physical owner, even when a misleading unit name is used.
	units := map[string]gateUnit{
		"low":              {owner: "extensions/system/fixture", file: "extensions/system/fixture/extension.json", Declaration: spi.Declaration{ID: "low", Register: "Register", Requires: []spi.Need{{Name: "subject", Range: spi.Span{Major: 1}, Optional: true}}}},
		"system.lookalike": {owner: "extensions/domains/site/proof", file: "extensions/domains/site/proof/extension.json", Declaration: spi.Declaration{ID: "system.lookalike", Register: "Register", Provides: []spi.Capability{{Name: "subject", Version: spi.Version{Major: 1}}}, Contributes: []spi.Contribution{{Slot: "proofs", Major: 1}}}},
	}
	low := units["low"]
	low.Accepts = []spi.Contribution{{Slot: "proofs", Major: 1, AfterContributors: true}}
	units["low"] = low
	g := gateInventory{units: units}
	issues := declaredDirections(g)
	if len(issues) != 1 || !strings.Contains(issues[0], "subject@1") || !strings.Contains(issues[0], low.file) {
		t.Fatalf("dormant optional reversal: %v", issues)
	}
	emptyEdges, emptyIssues := selectedDirections(spi.Profile{ID: "unselected"}, map[string]gateUnit{}, assemble.Resolution{})
	if len(emptyEdges) != 0 || len(emptyIssues) != 0 {
		t.Fatalf("empty profile fabricated a dependency: %v %v", emptyEdges, emptyIssues)
	}
	high := units["system.lookalike"].Declaration
	plan := assemble.Resolution{Units: map[string]spi.Declaration{"low": low.Declaration, high.ID: high}, Providers: map[string]map[string]string{"low": {"subject@1": high.ID}}, Hosts: map[string]string{"proofs@1": "low"}, Edges: []host.Edge{{From: high.ID, To: "low"}}}
	edges, issues := selectedDirections(spi.Profile{ID: "fixture"}, units, plan)
	if len(issues) != 1 || !strings.Contains(issues[0], "requires") || len(edges) != 2 {
		t.Fatalf("distinct passive and active edges: %v %v", edges, issues)
	}
	low.Requires = nil
	low.AfterIfSelected = []string{"absent"}
	plan.Units["low"] = low.Declaration
	edges, issues = selectedDirections(spi.Profile{ID: "passive"}, units, plan)
	if len(issues) != 0 || len(edges) != 1 || edges[0].kind != "contributes" {
		t.Fatalf("passive receiver and unselected ordering: %v %v", edges, issues)
	}
	units["low"] = low
	deadAfterIfSelected := declaredDirections(gateInventory{units: units})
	if len(deadAfterIfSelected) != 1 || !strings.Contains(deadAfterIfSelected[0], "afterIfSelected absent") {
		t.Fatalf("dead afterIfSelected reference not rejected: %v", deadAfterIfSelected)
	}
}
