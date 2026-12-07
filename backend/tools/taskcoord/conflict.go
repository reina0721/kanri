package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/tools/internal/spigraph"
)

// ConflictFinding describes one physical or semantic collision between tasks.
type ConflictFinding struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"` // "error" | "warning"
	OtherTask  string `json:"otherTask,omitempty"`
	Detail     string `json:"detail"`
	Resolution string `json:"resolution"`
}

// CheckReport is the machine-readable verdict returned by `taskcoord check`.
type CheckReport struct {
	OK                  bool              `json:"ok"`
	RecommendedStrategy string            `json:"recommendedStrategy"`
	ActiveTasks         int               `json:"activeTasks"`
	Findings            []ConflictFinding `json:"findings,omitempty"`
}

func isActiveStatus(status string) bool {
	return status == StatusInProgress || status == StatusCheckpoint
}

func pathsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func isGlobalHotspot(repoRel string) bool {
	switch {
	case repoRel == "backend/go.mod" || repoRel == "backend/go.sum":
		return true
	case strings.HasPrefix(repoRel, "backend/extensions/catalog/") &&
		(strings.HasSuffix(repoRel, "/profile.json") || strings.HasSuffix(repoRel, "/catalog_gen.go")):
		return true
	case repoRel == "backend/docs/specs/surface-lock.json":
		return true
	case repoRel == "backend/tests/compat/route_inventory_test.go" || repoRel == "backend/tests/compat/setup_order_test.go":
		return true
	default:
		return false
	}
}

func effectiveWritePaths(task TaskRecord, liveChanged []string) []string {
	seen := map[string]bool{}
	for _, s := range task.WriteScopes {
		seen[s] = true
	}
	for _, f := range liveChanged {
		if norm, err := NormalizeScopePath(f); err == nil {
			seen[norm] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func domainLeavesTouched(paths []string) []string {
	leaves := map[string]bool{}
	broad := false
	for _, p := range paths {
		if p == "backend/extensions/domains" || p == "backend/extensions" || p == "backend" {
			broad = true
			continue
		}
		if rel, ok := spigraph.NormalizeBackendPath(p); ok {
			if l := spigraph.ExtractLeafDir(rel); strings.HasPrefix(l, "extensions/domains/") {
				leaves[l] = true
			} else if strings.HasPrefix(rel, "extensions/domains/") {
				// Group-level prefix such as extensions/domains/video
				leaves[rel] = true
			}
		}
	}
	if broad {
		return []string{"extensions/domains/*", "extensions/domains/**"}
	}
	out := make([]string, 0, len(leaves))
	for k := range leaves {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type seamFootprint struct {
	touchesSharedContracts bool
	touchesBaseLayer       bool
	providerLeavesSeam     map[string]bool
	allLeaves              map[string]bool
	seamTokens             map[string]bool
}

func analyzeFootprint(task TaskRecord, paths []string, top *spigraph.Topology) seamFootprint {
	fp := seamFootprint{
		providerLeavesSeam: map[string]bool{},
		allLeaves:          map[string]bool{},
		seamTokens:         map[string]bool{},
	}
	frozenContracts := isFrozen(task.FrozenScopes, "backend/contracts")

	for _, s := range task.SeamTargets {
		fp.seamTokens[s] = true
	}

	for _, p := range paths {
		rel, ok := spigraph.NormalizeBackendPath(p)
		if !ok {
			continue
		}
		if (rel == "contracts" || strings.HasPrefix(rel, "contracts/") ||
			rel == "extensions/assemble" || strings.HasPrefix(rel, "extensions/assemble/")) && !frozenContracts {
			fp.touchesSharedContracts = true
		}
		if base, _ := spigraph.IsBasePath(rel); base {
			fp.touchesBaseLayer = true
		}
		if leaf := spigraph.ExtractLeafDir(rel); leaf != "" {
			fp.allLeaves[leaf] = true
			// Whole-leaf scope or explicit api/ or extension.json edit may alter provider seam
			// unless frozen by the task.
			isSeamFile := rel == leaf ||
				rel == leaf+"/extension.json" ||
				rel == leaf+"/extension.go" ||
				strings.HasPrefix(rel, leaf+"/api")
			if isSeamFile && !isFrozen(task.FrozenScopes, "backend/"+leaf+"/api") && !isFrozen(task.FrozenScopes, "backend/"+leaf+"/extension.json") {
				fp.providerLeavesSeam[leaf] = true
				if top != nil {
					for _, capName := range top.ProvidedCapabilities(leaf) {
						fp.seamTokens[capName] = true
					}
				}
			}
		}
	}
	return fp
}

func isFrozen(frozenScopes []string, candidateRepoPath string) bool {
	for _, f := range frozenScopes {
		if candidateRepoPath == f || strings.HasPrefix(candidateRepoPath, f+"/") || strings.HasPrefix(f, candidateRepoPath+"/") {
			if f == candidateRepoPath || strings.HasPrefix(candidateRepoPath, f+"/") {
				return true
			}
		}
	}
	return false
}

// EvaluateConflicts checks candidate (plus its live diff paths) against all other active tasks on board.
func EvaluateConflicts(candidate TaskRecord, livePaths []string, board BoardFile, top *spigraph.Topology) CheckReport {
	report := CheckReport{
		OK:                  true,
		RecommendedStrategy: "orthogonal-parallel",
	}

	byID := map[string]TaskRecord{}
	for _, t := range board.Tasks {
		byID[t.ID] = t
	}
	byID[candidate.ID] = candidate

	candPaths := effectiveWritePaths(candidate, livePaths)

	// 1. Self frozen-scope violation check.
	if candidate.Mode != ModeSurvey {
		for _, wp := range candPaths {
			for _, fr := range candidate.FrozenScopes {
				if pathsOverlap(wp, fr) {
					report.Findings = append(report.Findings, ConflictFinding{
						Code:       "FROZEN_VIOLATION",
						Severity:   "error",
						Detail:     fmt.Sprintf("task %q modifies %q which violates its own frozen scope %q", candidate.ID, wp, fr),
						Resolution: "Revert edits inside frozenScopes or explicitly split a seam-first parent branch before changing frozen contracts.",
					})
				}
			}
		}
	}

	candDomains := domainLeavesTouched(candPaths)
	candFP := analyzeFootprint(candidate, candPaths, top)

	for _, other := range board.Tasks {
		if other.ID == candidate.ID || !isActiveStatus(other.Status) {
			continue
		}
		report.ActiveTasks++
		if candidate.Mode == ModeSurvey || other.Mode == ModeSurvey {
			continue
		}

		stacked := hasDependencyPath(byID, candidate.ID, other.ID) || hasDependencyPath(byID, other.ID, candidate.ID)
		otherPaths := effectiveWritePaths(other, nil)

		// 2. Cross-task frozen-scope protection.
		for _, wp := range candPaths {
			for _, fr := range other.FrozenScopes {
				if pathsOverlap(wp, fr) && !stacked {
					report.Findings = append(report.Findings, ConflictFinding{
						Code:       "FROZEN_VIOLATION",
						Severity:   "error",
						OtherTask:  other.ID,
						Detail:     fmt.Sprintf("path %q is frozen by active task %q (%s)", wp, other.ID, fr),
						Resolution: "Coordinate a stacked dependency (-depends " + other.ID + ") or wait until the freezing task completes.",
					})
				}
			}
		}

		// 3. Dual horizontal domain-wide refactor detection.
		otherDomains := domainLeavesTouched(otherPaths)
		if candidate.Mode == ModeRefactor && other.Mode == ModeRefactor && !stacked &&
			len(candDomains) >= 2 && len(otherDomains) >= 2 {
			report.Findings = append(report.Findings, ConflictFinding{
				Code:       "DUAL_HORIZONTAL_REFACTOR",
				Severity:   "error",
				OtherTask:  other.ID,
				Detail:     fmt.Sprintf("both %q (%v) and %q (%v) perform multi-leaf domain refactors concurrently", candidate.ID, candDomains, other.ID, otherDomains),
				Resolution: "Convert one task to read-only -mode=survey until the first lands, or merge into one coordinator session with disjoint subagent fanout.",
			})
		}

		// 4. Physical write-scope & global hotspot overlap.
		for _, cp := range candPaths {
			for _, op := range otherPaths {
				if !pathsOverlap(cp, op) {
					continue
				}
				if isGlobalHotspot(cp) || isGlobalHotspot(op) {
					report.Findings = append(report.Findings, ConflictFinding{
						Code:       "HOTSPOT_CONTENTION",
						Severity:   "warning",
						OtherTask:  other.ID,
						Detail:     fmt.Sprintf("global aggregation hotspot %q <-> %q touched by both %q and %q", cp, op, candidate.ID, other.ID),
						Resolution: "Defer profile.json, catalog_gen.go, and surface-lock.json updates to final integration; never hand-merge catalog_gen.go.",
					})
					continue
				}
				if stacked {
					if other.Status == StatusInProgress {
						report.Findings = append(report.Findings, ConflictFinding{
							Code:       "STACK_UPSTREAM_OVERLAP",
							Severity:   "warning",
							OtherTask:  other.ID,
							Detail:     fmt.Sprintf("stacked task %q overlaps active upstream %q on %q <-> %q", candidate.ID, other.ID, cp, op),
							Resolution: "Wait for upstream task to mark -status=checkpoint on its seam commit, then cascade rebase with rerere.",
						})
					}
				} else {
					report.Findings = append(report.Findings, ConflictFinding{
						Code:       "PATH_OVERLAP",
						Severity:   "error",
						OtherTask:  other.ID,
						Detail:     fmt.Sprintf("unstacked write scope overlap on %q <-> %q with active task %q", cp, op, other.ID),
						Resolution: "Split into disjoint writeScopes or link as a stacked branch (-depends " + other.ID + ").",
					})
				}
			}
		}

		// 5. Semantic SPI capability & contract graph collision (even when physical paths are 100% disjoint!).
		if !stacked {
			otherFP := analyzeFootprint(other, otherPaths, top)
			checkDirectionalSeamCollision(&report, candidate, candFP, other, otherFP, top)
			checkDirectionalSeamCollision(&report, other, otherFP, candidate, candFP, top)
		} else if report.RecommendedStrategy == "orthogonal-parallel" {
			report.RecommendedStrategy = "stacked-branches"
		}
	}

	for _, f := range report.Findings {
		if f.Severity == "error" {
			report.OK = false
			switch f.Code {
			case "DUAL_HORIZONTAL_REFACTOR":
				report.RecommendedStrategy = "single-coordinator-fanout-or-survey-deferral"
			case "SPI_SEAM_COLLISION":
				report.RecommendedStrategy = "seam-first-stacked"
			case "PATH_OVERLAP", "FROZEN_VIOLATION":
				if report.RecommendedStrategy == "orthogonal-parallel" {
					report.RecommendedStrategy = "stacked-branches"
				}
			}
		}
	}
	return report
}

func checkDirectionalSeamCollision(
	report *CheckReport,
	refactorTask TaskRecord, refFP seamFootprint,
	consumerTask TaskRecord, consFP seamFootprint,
	top *spigraph.Topology,
) {
	if refactorTask.Mode != ModeRefactor {
		return
	}
	// Case A: Refactor mutates shared contracts/assembler without freezing contracts, while consumer builds/refactors any leaf.
	if refFP.touchesSharedContracts && (len(consFP.allLeaves) > 0 || consumerTask.Mode == ModeExtension) {
		report.Findings = append(report.Findings, ConflictFinding{
			Code:       "SPI_SEAM_COLLISION",
			Severity:   "error",
			OtherTask:  refactorTask.ID,
			Detail:     fmt.Sprintf("refactor task %q mutates shared contracts/assembler while %q (%s) works on extension leaves without stacking", refactorTask.ID, consumerTask.ID, consumerTask.Mode),
			Resolution: "Extract a thin stack-0-seam commit first and declare -depends " + refactorTask.ID + " (or freeze backend/contracts in " + refactorTask.ID + " if refactor is purely internal).",
		})
		return
	}

	// Case B: Explicit seamTargets overlap (e.g. capability@major or contract package).
	for tok := range refFP.seamTokens {
		if consFP.seamTokens[tok] {
			report.Findings = append(report.Findings, ConflictFinding{
				Code:       "SPI_SEAM_COLLISION",
				Severity:   "error",
				OtherTask:  refactorTask.ID,
				Detail:     fmt.Sprintf("refactor task %q and task %q both target capability/seam %q without stacking", refactorTask.ID, consumerTask.ID, tok),
				Resolution: "Land or checkpoint the seam contract first, then base the consumer branch on it (-depends " + refactorTask.ID + ").",
			})
			return
		}
	}

	// Case C: Topology consumer graph — Refactor mutates a Class-III provider leaf's public seam while Consumer edits a transitive consumer leaf.
	if top != nil && len(refFP.providerLeavesSeam) > 0 && len(consFP.allLeaves) > 0 {
		seeds := make([]string, 0, len(refFP.providerLeavesSeam))
		for l := range refFP.providerLeavesSeam {
			seeds = append(seeds, l)
		}
		downstream := top.TransitiveConsumers(seeds)
		for _, dl := range downstream {
			if consFP.allLeaves[dl] {
				report.Findings = append(report.Findings, ConflictFinding{
					Code:       "SPI_SEAM_COLLISION",
					Severity:   "error",
					OtherTask:  refactorTask.ID,
					Detail:     fmt.Sprintf("refactor task %q touches provider leaf seam (%v) consumed transitively by %q in task %q", refactorTask.ID, seeds, dl, consumerTask.ID),
					Resolution: "Either freeze backend/<provider>/api & extension.json on " + refactorTask.ID + " (internal-only refactor), or stack " + consumerTask.ID + " onto " + refactorTask.ID + "'s seam checkpoint.",
				})
				return
			}
		}
	}
}
