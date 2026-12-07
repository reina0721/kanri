package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/internal/spigraph"
)

func buildTestTopology(t *testing.T) *spigraph.Topology {
	t.Helper()
	ver1 := spi.Version{Major: 1, Minor: 0}
	span1 := spi.Span{Major: 1, MinMinor: 0, MaxMinor: 0}
	manifests := map[string]spi.Manifest{
		"extensions/domains/identity/accounts": {
			Format: 2, ID: "domains.accounts", SPI: span1,
			Units: []spi.Declaration{{
				ID: "domains.accounts.http", Register: "Register",
				Requires: []spi.Need{{Name: "vanity.id-policy", Range: span1, Optional: true, Fallback: "empty", To: "In.Policy"}},
				Provides: []spi.Capability{{Name: "accounts.directory", Version: ver1, From: "Out"}},
			}},
		},
		"extensions/domains/video/videos": {
			Format: 2, ID: "domains.videos", SPI: span1,
			Units: []spi.Declaration{{
				ID: "domains.videos.http", Register: "Register",
				Requires: []spi.Need{{Name: "vanity.id-policy", Range: span1, Optional: true, Fallback: "empty", To: "In.Policy"}},
			}},
		},
		"extensions/domains/site/atmosphere": {
			Format: 2, ID: "domains.atmosphere", SPI: span1,
			Units: []spi.Declaration{{
				ID: "domains.atmosphere.http", Register: "Register",
				Requires: []spi.Need{{Name: "accounts.directory", Range: span1, To: "In.Accounts"}},
			}},
		},
		"extensions/domains/community/vanity": {
			Format: 2, ID: "domains.vanity", SPI: span1,
			Units: []spi.Declaration{{
				ID: "domains.vanity.policy", Register: "RegisterPolicy",
				Provides: []spi.Capability{{Name: "vanity.id-policy", Version: ver1, From: "Policy"}},
			}},
		},
	}
	profiles := []spi.Profile{{
		Format: 1, ID: "serverfull",
		Selected: []string{
			"domains.accounts.http",
			"domains.videos.http",
			"domains.atmosphere.http",
			"domains.vanity.policy",
		},
	}}
	top, err := spigraph.BuildTopology(manifests, profiles)
	if err != nil {
		t.Fatal(err)
	}
	return top
}

func hasFindingCode(r CheckReport, code string) bool {
	return slices.ContainsFunc(r.Findings, func(f ConflictFinding) bool { return f.Code == code })
}

func TestBoardCompareAndSwapAndDependencies(t *testing.T) {
	dir := t.TempDir()
	store := NewBoardStore(dir)

	base, err := store.UpsertTask(TaskRecord{
		ID:          "arch-seam",
		Mode:        ModeRefactor,
		Status:      StatusPending,
		WriteScopes: []string{"backend/contracts"},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if base.Revision != 1 {
		t.Fatalf("revision = %d, want 1", base.Revision)
	}

	// Stale revision must be rejected.
	if _, err := store.UpsertTask(base, 99); err == nil || !strings.Contains(err.Error(), "TASK_STALE_REVISION") {
		t.Fatalf("expected TASK_STALE_REVISION, got %v", err)
	}

	// Claiming a dependent task while upstream is still pending must fail with TASK_BLOCKED.
	_, err = store.UpsertTask(TaskRecord{
		ID:          "ext-feature",
		Mode:        ModeExtension,
		Status:      StatusInProgress,
		DependsOn:   []string{"arch-seam"},
		WriteScopes: []string{"backend/extensions/domains/site/atmosphere"},
	}, 0)
	if err == nil || !strings.Contains(err.Error(), "TASK_BLOCKED") {
		t.Fatalf("expected TASK_BLOCKED while upstream pending, got %v", err)
	}

	// Advance upstream to checkpoint, then dependent task may start.
	base.Status = StatusCheckpoint
	base, err = store.UpsertTask(base, base.Revision)
	if err != nil {
		t.Fatal(err)
	}
	ext, err := store.UpsertTask(TaskRecord{
		ID:          "ext-feature",
		Mode:        ModeExtension,
		Status:      StatusInProgress,
		DependsOn:   []string{"arch-seam"},
		WriteScopes: []string{"backend/extensions/domains/site/atmosphere"},
	}, 0)
	if err != nil {
		t.Fatalf("expected stacked claim to succeed after checkpoint, got %v", err)
	}

	// Cycle rejection: upstream cannot depend on its own child.
	base.DependsOn = []string{ext.ID}
	if _, err := store.UpsertTask(base, base.Revision); err == nil || !strings.Contains(err.Error(), "TASK_CYCLE") {
		t.Fatalf("expected TASK_CYCLE, got %v", err)
	}
}

func TestConflictMatrixScenarios(t *testing.T) {
	top := buildTestTopology(t)

	t.Run("scenario 1A: orthogonal kernel refactor with frozen contracts + leaf extension passes", func(t *testing.T) {
		board := BoardFile{
			Schema: 1,
			Tasks: []TaskRecord{{
				ID:           "arch-host",
				Mode:         ModeRefactor,
				Status:       StatusInProgress,
				WriteScopes:  []string{"backend/kernel/host"},
				FrozenScopes: []string{"backend/contracts"},
			}},
		}
		cand := TaskRecord{
			ID:          "ext-atmosphere",
			Mode:        ModeExtension,
			Status:      StatusInProgress,
			WriteScopes: []string{"backend/extensions/domains/site/atmosphere"},
		}
		rep := EvaluateConflicts(cand, nil, board, top)
		if !rep.OK || rep.RecommendedStrategy != "orthogonal-parallel" {
			t.Fatalf("expected orthogonal-parallel OK, got %+v", rep)
		}
	})

	t.Run("scenario 1B negative control: unstacked contract refactor + extension triggers SPI_SEAM_COLLISION", func(t *testing.T) {
		board := BoardFile{
			Schema: 1,
			Tasks: []TaskRecord{{
				ID:          "arch-contracts",
				Mode:        ModeRefactor,
				Status:      StatusInProgress,
				WriteScopes: []string{"backend/contracts/transport"},
			}},
		}
		cand := TaskRecord{
			ID:          "ext-atmosphere",
			Mode:        ModeExtension,
			Status:      StatusInProgress,
			WriteScopes: []string{"backend/extensions/domains/site/atmosphere"},
		}
		rep := EvaluateConflicts(cand, nil, board, top)
		if rep.OK || !hasFindingCode(rep, "SPI_SEAM_COLLISION") || rep.RecommendedStrategy != "seam-first-stacked" {
			t.Fatalf("expected SPI_SEAM_COLLISION with seam-first-stacked, got %+v", rep)
		}
	})

	t.Run("scenario 1B transitive provider seam collision with zero file overlap, resolved by stacking", func(t *testing.T) {
		board := BoardFile{
			Schema: 1,
			Tasks: []TaskRecord{{
				ID:          "refactor-vanity",
				Mode:        ModeRefactor,
				Status:      StatusCheckpoint,
				WriteScopes: []string{"backend/extensions/domains/community/vanity"},
			}},
		}
		// atmosphere transitively consumes vanity -> accounts -> atmosphere!
		unstacked := TaskRecord{
			ID:          "ext-atmosphere",
			Mode:        ModeExtension,
			Status:      StatusInProgress,
			WriteScopes: []string{"backend/extensions/domains/site/atmosphere"},
		}
		rep := EvaluateConflicts(unstacked, nil, board, top)
		if rep.OK || !hasFindingCode(rep, "SPI_SEAM_COLLISION") {
			t.Fatalf("expected transitive SPI_SEAM_COLLISION, got %+v", rep)
		}

		// Stacking onto refactor-vanity resolves the collision.
		stacked := unstacked
		stacked.DependsOn = []string{"refactor-vanity"}
		repStacked := EvaluateConflicts(stacked, nil, board, top)
		if !repStacked.OK || repStacked.RecommendedStrategy != "stacked-branches" {
			t.Fatalf("expected stacked-branches OK, got %+v", repStacked)
		}
	})

	t.Run("scenario 2C: dual horizontal domain refactors blocked unless one enters survey mode", func(t *testing.T) {
		board := BoardFile{
			Schema: 1,
			Tasks: []TaskRecord{{
				ID:          "refactor-errors",
				Mode:        ModeRefactor,
				Status:      StatusInProgress,
				WriteScopes: []string{"backend/extensions/domains/identity/accounts", "backend/extensions/domains/video/videos"},
			}},
		}
		second := TaskRecord{
			ID:          "refactor-logging",
			Mode:        ModeRefactor,
			Status:      StatusInProgress,
			WriteScopes: []string{"backend/extensions/domains/site/atmosphere", "backend/extensions/domains/community/vanity"},
		}
		rep := EvaluateConflicts(second, nil, board, top)
		if rep.OK || !hasFindingCode(rep, "DUAL_HORIZONTAL_REFACTOR") {
			t.Fatalf("expected DUAL_HORIZONTAL_REFACTOR error, got %+v", rep)
		}

		second.Mode = ModeSurvey
		repSurvey := EvaluateConflicts(second, nil, board, top)
		if !repSurvey.OK {
			t.Fatalf("expected survey mode to pass without write collision, got %+v", repSurvey)
		}
	})
}

func TestWorktreeLifecycleAndSharedBoardIntegration(t *testing.T) {
	repo := t.TempDir()
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	runGit(repo, "init", "--quiet")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("/AGENTS.md\n/.agents/worktrees/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "backend"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "backend", ".gitignore"), []byte("/.cache/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tmplDir := filepath.Join(repo, ".agents", "templates")
	if err := os.MkdirAll(tmplDir, 0755); err != nil {
		t.Fatal(err)
	}
	wantAgents := "# Test Constitution\n"
	if err := os.WriteFile(filepath.Join(tmplDir, "AGENTS.md"), []byte(wantAgents), 0644); err != nil {
		t.Fatal(err)
	}
	runGit(repo, "add", ".gitignore", "backend/.gitignore", ".agents/templates/AGENTS.md")
	runGit(repo, "-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-qm", "init")

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{
		"worktree", "create",
		"-repo", repo,
		"-id", "ext-votes",
		"-mode", "extension",
		"-write", "backend/extensions/domains/video/votes",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("worktree create failed (%d): %s", code, stderr.String())
	}

	var created WorktreeResult
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	wtPath := filepath.FromSlash(created.Path)

	// Verify AGENTS.md is copied as a regular file and ignored by git status.
	info, err := os.Lstat(filepath.Join(wtPath, "AGENTS.md"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("expected regular AGENTS.md in worktree, got info=%v err=%v", info, err)
	}
	gotAgents, _ := os.ReadFile(filepath.Join(wtPath, "AGENTS.md"))
	if string(gotAgents) != wantAgents {
		t.Fatalf("AGENTS.md content = %q, want %q", string(gotAgents), wantAgents)
	}
	rerereVal, err := gitTrim(wtPath, "config", "--get", "rerere.enabled")
	if err != nil || rerereVal != "true" {
		t.Fatalf("expected rerere.enabled=true in worktree, got %q (%v)", rerereVal, err)
	}
	porcelain, err := gitTrim(wtPath, "status", "--porcelain")
	if err != nil || porcelain != "" {
		t.Fatalf("expected clean git status in worktree, got %q (%v)", porcelain, err)
	}

	// Verify board in $GIT_COMMON_DIR is visible when queried from INSIDE the linked worktree.
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"list", "-repo", wtPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("list from worktree failed: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), `"id": "ext-votes"`) {
		t.Fatalf("expected shared board task visible from worktree, got %s", stdout.String())
	}

	// Negative control: removing while task is still in_progress must fail.
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"worktree", "remove", "-repo", repo, "-id", "ext-votes"}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "WORKTREE_TASK_ACTIVE") {
		t.Fatalf("expected WORKTREE_TASK_ACTIVE, got code=%d stderr=%s", code, stderr.String())
	}

	// Complete task, create an untracked file to verify WORKTREE_DIRTY negative control, then clean and remove.
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"complete", "-repo", repo, "-id", "ext-votes", "-rev", "1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("complete failed: %s", stderr.String())
	}
	dirtyFile := filepath.Join(wtPath, "untracked.txt")
	if err := os.WriteFile(dirtyFile, []byte("dirty"), 0644); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := runCLI([]string{"worktree", "remove", "-repo", repo, "-id", "ext-votes"}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "WORKTREE_DIRTY") {
		t.Fatalf("expected WORKTREE_DIRTY, got code=%d stderr=%s", code, stderr.String())
	}
	if err := os.Remove(dirtyFile); err != nil {
		t.Fatal(err)
	}

	// Simulate read-only Go GOMODCACHE files under ignored backend/.cache/modules/ (Windows worktree remove regression).
	roModDir := filepath.Join(wtPath, "backend", ".cache", "modules", "example.com", "mod@v1.0.0")
	if err := os.MkdirAll(roModDir, 0755); err != nil {
		t.Fatal(err)
	}
	roModFile := filepath.Join(roModDir, "mod.go")
	if err := os.WriteFile(roModFile, []byte("package mod\n"), 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roModFile, 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roModDir, 0555); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"worktree", "remove", "-repo", repo, "-id", "ext-votes"}, &stdout, &stderr); code != 0 {
		t.Fatalf("clean worktree remove with read-only backend/.cache failed: %s", stderr.String())
	}
	if _, err := os.Lstat(wtPath); !os.IsNotExist(err) {
		t.Fatalf("expected worktree directory %s to be completely removed, got err=%v", wtPath, err)
	}
	// Branch must be preserved after worktree removal.
	if _, err := gitTrim(repo, "rev-parse", "--verify", "refs/heads/task/ext-votes"); err != nil {
		t.Fatalf("expected branch task/ext-votes to be preserved after worktree remove: %v", err)
	}
}
