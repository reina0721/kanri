// Package spigraph builds the static SPI capability and contribution dependency
// graph across release profiles and computes minimal verification closures.
package spigraph

import (
	"fmt"
	"maps"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// ImpactClass categorizes the architectural blast radius of a change set
// strictly from the microkernel's static SPI/assemble dependency graph.
type ImpactClass string

const (
	ImpactNone     ImpactClass = "none"
	ImpactClassI   ImpactClass = "class-1"
	ImpactClassII  ImpactClass = "class-2"
	ImpactClassIII ImpactClass = "class-3"
	ImpactBaseL3   ImpactClass = "base-l3"
)

// SlotContribution describes a passive slot edge contributed by a leaf into a
// receiver host within a specific release profile.
type SlotContribution struct {
	Leaf     string `json:"leaf"`
	Unit     string `json:"unit"`
	Slot     string `json:"slot"`
	HostUnit string `json:"hostUnit,omitempty"`
	HostLeaf string `json:"hostLeaf,omitempty"`
	Profile  string `json:"profile"`
}

// ImpactPlan is the deterministic, minimal complete verification plan computed
// for a set of changed paths or extension leaves.
type ImpactPlan struct {
	Class            ImpactClass        `json:"class"`
	Reasons          []string           `json:"reasons"`
	ChangedFiles     []string           `json:"changedFiles,omitempty"`
	ChangedLeaves    []string           `json:"changedLeaves,omitempty"`
	DownstreamLeaves []string           `json:"downstreamLeaves,omitempty"`
	AffectedProfiles []string           `json:"affectedProfiles,omitempty"`
	SlotLinks        []SlotContribution `json:"slotLinks,omitempty"`
	NeedOpenAPICheck bool               `json:"needOpenAPICheck"`
	UnitTestPkgs     []string           `json:"unitTestPkgs,omitempty"`
	CompatStaticRun  string             `json:"compatStaticRun,omitempty"`
	CompatMongoRun   string             `json:"compatMongoRun,omitempty"`
	RemovalLeafNames []string           `json:"removalLeafNames,omitempty"`
}

// Topology holds the resolved static capability and contribution graphs across
// all release profiles discovered in a backend module root.
type Topology struct {
	LeafManifests map[string]spi.Manifest
	UnitToLeaf    map[string]string
	Profiles      map[string]spi.Profile
	Resolutions   map[string]assemble.Resolution
	LeafProfiles  map[string][]string
	Consumers     map[string][]string
	SlotEdges     map[string][]SlotContribution
}

// LoadTopology scans extension manifests and release profiles under the backend
// module root and resolves every profile using assemble.Resolve.
func LoadTopology(root string) (*Topology, error) {
	manifests := map[string]spi.Manifest{}
	for _, pattern := range []string{"extensions/*/*/extension.json", "extensions/domains/*/*/extension.json"} {
		files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, fmt.Errorf("glob %s: %w", pattern, err)
		}
		for _, file := range files {
			var ext manifestfile.ExtensionFile
			if err := manifestfile.Read(file, &ext); err != nil {
				return nil, fmt.Errorf("read %s: %w", file, err)
			}
			if ext.Build != "" {
				continue
			}
			relDir, err := filepath.Rel(root, filepath.Dir(file))
			if err != nil {
				return nil, err
			}
			manifests[filepath.ToSlash(relDir)] = ext.Manifest
		}
	}

	profileFiles, err := filepath.Glob(filepath.Join(root, "extensions", "catalog", "*", "profile.json"))
	if err != nil {
		return nil, fmt.Errorf("glob profiles: %w", err)
	}
	var profiles []spi.Profile
	for _, file := range profileFiles {
		var p spi.Profile
		if err := manifestfile.Read(file, &p); err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		profiles = append(profiles, p)
	}
	return BuildTopology(manifests, profiles)
}

// BuildTopology builds an in-memory dependency and contribution topology from
// explicit manifests and profiles.
func BuildTopology(manifests map[string]spi.Manifest, profiles []spi.Profile) (*Topology, error) {
	t := &Topology{
		LeafManifests: maps.Clone(manifests),
		UnitToLeaf:    map[string]string{},
		Profiles:      map[string]spi.Profile{},
		Resolutions:   map[string]assemble.Resolution{},
		LeafProfiles:  map[string][]string{},
		Consumers:     map[string][]string{},
		SlotEdges:     map[string][]SlotContribution{},
	}
	allManifests := make([]spi.Manifest, 0, len(manifests))
	for _, leafDir := range slices.Sorted(maps.Keys(manifests)) {
		m := manifests[leafDir]
		allManifests = append(allManifests, m)
		for _, u := range m.Units {
			t.UnitToLeaf[u.ID] = leafDir
		}
	}

	sortedProfiles := slices.Clone(profiles)
	slices.SortFunc(sortedProfiles, func(a, b spi.Profile) int { return strings.Compare(a.ID, b.ID) })

	leafProfSet := map[string]map[string]bool{}
	consumerSet := map[string]map[string]bool{}
	for _, p := range sortedProfiles {
		t.Profiles[p.ID] = p
		res, err := assemble.Resolve(p, allManifests)
		if err != nil {
			return nil, fmt.Errorf("resolve profile %s: %w", p.ID, err)
		}
		t.Resolutions[p.ID] = res

		for unitID, decl := range res.Units {
			leafDir := t.UnitToLeaf[unitID]
			if leafDir == "" {
				continue
			}
			if leafProfSet[leafDir] == nil {
				leafProfSet[leafDir] = map[string]bool{}
			}
			leafProfSet[leafDir][p.ID] = true

			for _, providerUnit := range res.Providers[unitID] {
				providerLeaf := t.UnitToLeaf[providerUnit]
				if providerLeaf == "" || providerLeaf == leafDir {
					continue
				}
				if consumerSet[providerLeaf] == nil {
					consumerSet[providerLeaf] = map[string]bool{}
				}
				consumerSet[providerLeaf][leafDir] = true
			}

			for _, contrib := range decl.Contributes {
				slotKey := fmt.Sprintf("%s@%d", contrib.Slot, contrib.Major)
				hostUnit := res.Hosts[slotKey]
				t.SlotEdges[leafDir] = append(t.SlotEdges[leafDir], SlotContribution{
					Leaf:     leafDir,
					Unit:     unitID,
					Slot:     slotKey,
					HostUnit: hostUnit,
					HostLeaf: t.UnitToLeaf[hostUnit],
					Profile:  p.ID,
				})
			}
		}
	}

	for leafDir, set := range leafProfSet {
		t.LeafProfiles[leafDir] = slices.Sorted(maps.Keys(set))
	}
	for providerLeaf, set := range consumerSet {
		t.Consumers[providerLeaf] = slices.Sorted(maps.Keys(set))
	}
	return t, nil
}

// TransitiveConsumers returns all sorted transitive consumer leaves of seeds.
func (t *Topology) TransitiveConsumers(seeds []string) []string {
	seedSet := map[string]bool{}
	visited := map[string]bool{}
	var queue []string
	for _, s := range seeds {
		seedSet[s] = true
		if !visited[s] {
			visited[s] = true
			queue = append(queue, s)
		}
	}
	downstream := map[string]bool{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, consumer := range t.Consumers[cur] {
			if !seedSet[consumer] {
				downstream[consumer] = true
			}
			if !visited[consumer] {
				visited[consumer] = true
				queue = append(queue, consumer)
			}
		}
	}
	return slices.Sorted(maps.Keys(downstream))
}

// ProvidedCapabilities returns sorted capability names ("name@major") declared by leafDir.
func (t *Topology) ProvidedCapabilities(leafDir string) []string {
	m, ok := t.LeafManifests[leafDir]
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for _, u := range m.Units {
		for _, p := range u.Provides {
			seen[fmt.Sprintf("%s@%d", p.Name, p.Version.Major)] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// RequiredCapabilities returns sorted capability names ("name@major") required by leafDir.
func (t *Topology) RequiredCapabilities(leafDir string) []string {
	m, ok := t.LeafManifests[leafDir]
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for _, u := range m.Units {
		for _, req := range u.Requires {
			seen[fmt.Sprintf("%s@%d", req.Name, req.Range.Major)] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// NormalizeBackendPath converts repo-relative, backend-relative, or Windows paths
// into clean forward-slash paths relative to backend/.
func NormalizeBackendPath(raw string) (string, bool) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", false
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = path.Clean(p)
	if p == "." || strings.HasPrefix(p, "../") {
		return "", false
	}
	if p == "backend" {
		return ".", true
	}
	if strings.HasPrefix(p, "backend/") {
		return strings.TrimPrefix(p, "backend/"), true
	}
	top, _, _ := strings.Cut(p, "/")
	switch top {
	case "kernel", "contracts", "extensions", "cmd", "tools", "tests", "go.mod", "go.sum", "Makefile", "compose.dev.yaml":
		return p, true
	default:
		return "", false
	}
}

// NormalizeLeafFlag turns leaf selectors such as "domains/site/secrets" or
// "backend/extensions/domains/site/secrets" into canonical paths under backend/.
func NormalizeLeafFlag(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "backend/")
	p = path.Clean(p)
	if strings.HasPrefix(p, "domains/") ||
		strings.HasPrefix(p, "integrations/") ||
		strings.HasPrefix(p, "platform/") ||
		strings.HasPrefix(p, "system/") {
		p = "extensions/" + p
	}
	return p
}

// ExtractLeafDir extracts the canonical extension leaf directory from a backend-relative path.
func ExtractLeafDir(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 || parts[0] != "extensions" {
		return ""
	}
	switch parts[1] {
	case "system", "platform", "integrations":
		return strings.Join(parts[:3], "/")
	case "domains":
		if len(parts) >= 4 {
			return strings.Join(parts[:4], "/")
		}
	}
	return ""
}

// IsBasePath reports whether a backend-relative path belongs to a shared foundational layer.
func IsBasePath(rel string) (bool, string) {
	switch {
	case rel == "go.mod" || rel == "go.sum":
		return true, "module dependency manifest changed: " + rel
	case rel == "kernel" || strings.HasPrefix(rel, "kernel/"):
		return true, "shared microkernel changed: " + rel
	case rel == "contracts" || strings.HasPrefix(rel, "contracts/"):
		return true, "shared contracts changed: " + rel
	case rel == "extensions/assemble" || strings.HasPrefix(rel, "extensions/assemble/"):
		return true, "shared assembler changed: " + rel
	case rel == "extensions/internal" || strings.HasPrefix(rel, "extensions/internal/"):
		return true, "shared extension internal package changed: " + rel
	case rel == "extensions/system" || strings.HasPrefix(rel, "extensions/system/"):
		return true, "system quadrant changed: " + rel
	case rel == "extensions/platform" || strings.HasPrefix(rel, "extensions/platform/"):
		return true, "platform quadrant changed: " + rel
	case rel == "cmd" || strings.HasPrefix(rel, "cmd/"):
		return true, "command entrypoint changed: " + rel
	case rel == "tools" || strings.HasPrefix(rel, "tools/"):
		return true, "build/verification toolchain changed: " + rel
	case rel == "tests/support" || strings.HasPrefix(rel, "tests/support/"):
		return true, "shared test support harness changed: " + rel
	}
	if strings.HasPrefix(rel, "extensions/catalog/") {
		base := path.Base(rel)
		if strings.HasSuffix(base, ".go") && base != "catalog_gen.go" && !strings.HasSuffix(base, "_test.go") {
			return true, "catalog host runtime changed: " + rel
		}
	}
	return false, ""
}

func isIgnorableBackendDoc(rel string) bool {
	return strings.HasSuffix(rel, ".md") || rel == ".env.example" || rel == "Makefile" || rel == "compose.dev.yaml"
}

func isCrossCuttingPassiveSlot(slot string) bool {
	switch {
	case strings.HasPrefix(slot, "maintenance."):
		return true
	case strings.HasPrefix(slot, "assets.uses@"):
		return true
	case strings.HasPrefix(slot, "expression.resources@"):
		return true
	case strings.HasPrefix(slot, "transport.http.probes@"):
		return true
	case strings.HasPrefix(slot, "sessionguard."):
		return true
	case strings.HasPrefix(slot, "validation.rules@"):
		return true
	case strings.HasPrefix(slot, "jobs."):
		return true
	case strings.HasPrefix(slot, "dataexport."):
		return true
	case strings.HasPrefix(slot, "accounts.cleanup@"):
		return true
	case strings.HasPrefix(slot, "space.works@"):
		return true
	case strings.HasPrefix(slot, "content.embed-resolvers@"):
		return true
	case strings.HasPrefix(slot, "comments.targets@"):
		return true
	default:
		return false
	}
}

// Analyze derives the exact coupling class and minimal complete Go verification
// plan for the given changed paths or leaf directories.
func (t *Topology) Analyze(rawPaths []string) ImpactPlan {
	plan := ImpactPlan{Class: ImpactNone}

	changedSet := map[string]bool{}
	changedLeafSet := map[string]bool{}
	profileSet := map[string]bool{}
	extraTestPkgs := map[string]bool{}
	var baseReasons []string

	for _, raw := range rawPaths {
		rel, ok := NormalizeBackendPath(raw)
		if !ok || isIgnorableBackendDoc(rel) {
			continue
		}
		changedSet[rel] = true

		if base, reason := IsBasePath(rel); base {
			baseReasons = append(baseReasons, reason)
			continue
		}

		if leafDir := ExtractLeafDir(rel); leafDir != "" {
			changedLeafSet[leafDir] = true
			continue
		}

		if strings.HasPrefix(rel, "extensions/catalog/") {
			parts := strings.Split(rel, "/")
			if len(parts) >= 3 {
				profileSet[parts[2]] = true
				extraTestPkgs["./extensions/catalog/"+parts[2]] = true
			}
			continue
		}

		if strings.HasPrefix(rel, "tests/arch/") {
			plan.Reasons = append(plan.Reasons, "architecture guard test changed: "+rel)
			continue
		}

		if strings.HasPrefix(rel, "tests/compat/") {
			extraTestPkgs["./tests/compat"] = true
			plan.Reasons = append(plan.Reasons, "compat contract test changed: "+rel)
			continue
		}
	}

	plan.ChangedFiles = slices.Sorted(maps.Keys(changedSet))
	if len(plan.ChangedFiles) == 0 {
		plan.Reasons = []string{"no backend Go, manifest, locale, or OpenAPI inputs changed"}
		return plan
	}

	if len(baseReasons) > 0 {
		slices.Sort(baseReasons)
		plan.Class = ImpactBaseL3
		plan.Reasons = slices.Compact(baseReasons)
		plan.AffectedProfiles = slices.Sorted(maps.Keys(t.Profiles))
		return plan
	}

	plan.ChangedLeaves = slices.Sorted(maps.Keys(changedLeafSet))
	plan.DownstreamLeaves = t.TransitiveConsumers(plan.ChangedLeaves)

	allImpactedLeaves := map[string]bool{}
	for l := range changedLeafSet {
		allImpactedLeaves[l] = true
	}
	for _, l := range plan.DownstreamLeaves {
		allImpactedLeaves[l] = true
	}

	pkgSet := maps.Clone(extraTestPkgs)
	slotSeen := map[SlotContribution]bool{}
	hasCrossCuttingSlot := false
	hasAssetContract := false
	removalSet := map[string]bool{}

	for _, l := range slices.Sorted(maps.Keys(allImpactedLeaves)) {
		if _, exists := t.LeafManifests[l]; exists {
			pkgSet["./"+l+"/..."] = true
		}
		for _, prof := range t.LeafProfiles[l] {
			profileSet[prof] = true
			pkgSet["./extensions/catalog/"+prof] = true
		}
		for _, edge := range t.SlotEdges[l] {
			if !slotSeen[edge] {
				slotSeen[edge] = true
				plan.SlotLinks = append(plan.SlotLinks, edge)
			}
			if strings.HasPrefix(edge.Slot, "transport.http.routes@") {
				plan.NeedOpenAPICheck = true
			}
			if strings.HasPrefix(edge.Slot, "assets.uses@") {
				hasAssetContract = true
			}
			if changedLeafSet[l] && isCrossCuttingPassiveSlot(edge.Slot) {
				hasCrossCuttingSlot = true
				if edge.HostLeaf != "" && edge.HostLeaf != l {
					if _, exists := t.LeafManifests[edge.HostLeaf]; exists {
						pkgSet["./"+edge.HostLeaf+"/..."] = true
					}
				}
			}
		}
		if m, ok := t.LeafManifests[l]; ok {
			for _, u := range m.Units {
				for _, c := range u.Contributes {
					if c.Slot == "transport.http.routes" {
						plan.NeedOpenAPICheck = true
					}
				}
				for _, req := range u.Requires {
					if strings.HasPrefix(req.Name, "assets.") || strings.HasPrefix(req.Name, "media.") {
						hasAssetContract = true
					}
				}
				for _, prov := range u.Provides {
					if strings.HasPrefix(prov.Name, "assets.") || strings.HasPrefix(prov.Name, "media.") {
						hasAssetContract = true
					}
				}
			}
		}
	}

	for _, l := range plan.ChangedLeaves {
		if strings.HasPrefix(l, "extensions/domains/") && slices.Contains(t.LeafProfiles[l], "serverfull") {
			removalSet[path.Base(l)] = true
		}
	}
	plan.RemovalLeafNames = slices.Sorted(maps.Keys(removalSet))
	plan.AffectedProfiles = slices.Sorted(maps.Keys(profileSet))
	slices.SortFunc(plan.SlotLinks, func(a, b SlotContribution) int {
		if c := strings.Compare(a.Profile, b.Profile); c != 0 {
			return c
		}
		if c := strings.Compare(a.Leaf, b.Leaf); c != 0 {
			return c
		}
		if c := strings.Compare(a.Slot, b.Slot); c != 0 {
			return c
		}
		return strings.Compare(a.Unit, b.Unit)
	})

	switch {
	case len(plan.DownstreamLeaves) > 0:
		plan.Class = ImpactClassIII
		plan.Reasons = append(plan.Reasons, fmt.Sprintf("changed leaf provides capabilities consumed by downstream leaves: %s", strings.Join(plan.DownstreamLeaves, ", ")))
	case hasCrossCuttingSlot || len(plan.AffectedProfiles) > 1:
		plan.Class = ImpactClassII
		if hasCrossCuttingSlot {
			plan.Reasons = append(plan.Reasons, "changed leaf participates in cross-leaf or offline passive contribution slots")
		}
		if len(plan.AffectedProfiles) > 1 {
			plan.Reasons = append(plan.Reasons, fmt.Sprintf("change spans multiple release profiles: %s", strings.Join(plan.AffectedProfiles, ", ")))
		}
	default:
		plan.Class = ImpactClassI
		if len(plan.ChangedLeaves) > 0 {
			plan.Reasons = append(plan.Reasons, fmt.Sprintf("isolated leaf change with zero downstream consumers: %s", strings.Join(plan.ChangedLeaves, ", ")))
		} else if len(plan.Reasons) == 0 {
			plan.Reasons = append(plan.Reasons, "targeted catalog/test update")
		}
	}

	var staticCompat, mongoCompat []string
	if profileSet["serverfull"] {
		staticCompat = append(staticCompat,
			"TestModernProductInventoryBeforeStartup",
			"TestServerfullDatabaseSetupContributionsAreCompleteAndUnique",
			"TestFullSelectionPreflightsBeforeConfiguration",
			"TestDecentralizedLeafLocaleCatalogsRenderAndFallbackToEnglish",
		)
		if hasAssetContract {
			staticCompat = append(staticCompat, "TestMediaUploadSessionRoutesAndAssetCapabilitiesWiredInServerfull")
		}
		mongoCompat = append(mongoCompat,
			"TestModernRouterCoverage",
			"TestServerfullModernErrorEnvelopeLive",
		)
		if changedLeafSet["extensions/domains/site/secrets"] {
			mongoCompat = append(mongoCompat, "TestServerfullSecretsRejectsCookieOnlyWithCORSIntactLive")
		}
		if hasAssetContract {
			mongoCompat = append(mongoCompat, "TestServerfullUnauthenticatedUploadSessionsReturn401EnvelopeLive")
		}
	}
	if profileSet["datamaintain"] {
		mongoCompat = append(mongoCompat, "TestDataMaintenanceCommandUsesOnlySelectedDatabaseWork")
	}

	if len(staticCompat) > 0 {
		plan.CompatStaticRun = "^(" + strings.Join(staticCompat, "|") + ")$"
	}
	if len(mongoCompat) > 0 {
		plan.CompatMongoRun = "^(" + strings.Join(mongoCompat, "|") + ")$"
	}

	plan.UnitTestPkgs = slices.Sorted(maps.Keys(pkgSet))
	return plan
}

// GitChangedFiles discovers modified, staged, and untracked files relative to gitBase.
func GitChangedFiles(dir, gitBase string) ([]string, error) {
	if gitBase == "" {
		gitBase = "HEAD"
	}
	seen := map[string]bool{}
	addLines := func(out []byte) {
		for line := range strings.SplitSeq(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				seen[trimmed] = true
			}
		}
	}

	diffCmd := exec.Command("git", "diff", "--name-only", gitBase)
	diffCmd.Dir = dir
	diffOut, err := diffCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff --name-only %s: %w", gitBase, err)
	}
	addLines(diffOut)

	untrackedCmd := exec.Command("git", "ls-files", "--others", "--exclude-standard")
	untrackedCmd.Dir = dir
	untrackedOut, err := untrackedCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files --others: %w", err)
	}
	addLines(untrackedOut)

	return slices.Sorted(maps.Keys(seen)), nil
}
