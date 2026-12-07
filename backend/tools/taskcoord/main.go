// Command taskcoord manages isolated Git worktrees, the shared $GIT_COMMON_DIR
// CAS task board, checkout-local AGENTS.md materialization, and SPI-graph-aware
// multi-task conflict preflight checks.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/reina0721/kanri/backend/tools/internal/spigraph"
)

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func resolveBackendRoot(checkoutRoot string) string {
	cand := filepath.Join(checkoutRoot, "backend")
	if st, err := os.Stat(filepath.Join(cand, "go.mod")); err == nil && !st.IsDir() {
		return cand
	}
	return checkoutRoot
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: taskcoord <check|claim|update|complete|release|list|init-agents|worktree> [flags]")
		return 2
	}
	sub := args[0]
	rest := args[1:]

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	switch sub {
	case "init-agents":
		fs := flag.NewFlagSet("taskcoord init-agents", flag.ContinueOnError)
		fs.SetOutput(stderr)
		repoDir := fs.String("repo", cwd, "target checkout directory")
		force := fs.Bool("force", false, "overwrite existing regular AGENTS.md")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		layout, err := ResolveRepoLayout(*repoDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		src, err := MaterializeAgentsFile(layout.MainRoot, layout.CheckoutRoot, *force)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		_ = writeJSON(stdout, map[string]string{
			"checkout": filepath.ToSlash(layout.CheckoutRoot),
			"source":   filepath.ToSlash(src),
		})
		return 0

	case "list":
		fs := flag.NewFlagSet("taskcoord list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		repoDir := fs.String("repo", cwd, "repository directory")
		statusFilter := fs.String("status", "", "optional status filter")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		layout, err := ResolveRepoLayout(*repoDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		bf, err := NewBoardStore(layout.CommonGitDir).Load()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		var tasks []TaskRecord
		for _, t := range bf.Tasks {
			if *statusFilter == "" || t.Status == *statusFilter {
				tasks = append(tasks, t)
			}
		}
		_ = writeJSON(stdout, map[string]any{"tasks": tasks})
		return 0

	case "claim", "update":
		fs := flag.NewFlagSet("taskcoord "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		repoDir := fs.String("repo", cwd, "repository directory")
		id := fs.String("id", "", "kebab-case task identifier (required)")
		rev := fs.Int("rev", 0, "expected current revision (0 to create new task)")
		mode := fs.String("mode", string(ModeExtension), "task mode: refactor | extension | survey")
		status := fs.String("status", StatusInProgress, "task status: pending | in_progress | checkpoint | blocked | completed")
		branch := fs.String("branch", "", "git branch name")
		baseRef := fs.String("base", "HEAD", "base git ref")
		depends := fs.String("depends", "", "comma-separated upstream task IDs for stacked branches")
		writeScopes := fs.String("write", "", "comma-separated repo-relative write scope prefixes")
		frozenScopes := fs.String("frozen", "", "comma-separated repo-relative frozen scope prefixes")
		seams := fs.String("seams", "", "comma-separated capability@major or contract targets")
		wtPath := fs.String("worktree", "", "associated worktree path")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		if strings.TrimSpace(*id) == "" {
			fmt.Fprintln(stderr, "-id is required")
			return 2
		}
		layout, err := ResolveRepoLayout(*repoDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		store := NewBoardStore(layout.CommonGitDir)
		rec := TaskRecord{
			ID:           strings.TrimSpace(*id),
			Mode:         TaskMode(strings.TrimSpace(*mode)),
			Status:       strings.TrimSpace(*status),
			Branch:       strings.TrimSpace(*branch),
			BaseRef:      strings.TrimSpace(*baseRef),
			DependsOn:    splitCSV(*depends),
			WorktreePath: strings.TrimSpace(*wtPath),
			WriteScopes:  splitCSV(*writeScopes),
			FrozenScopes: splitCSV(*frozenScopes),
			SeamTargets:  splitCSV(*seams),
		}
		if sub == "update" && *rev <= 0 {
			fmt.Fprintln(stderr, "taskcoord update requires positive -rev for compare-and-swap safety")
			return 2
		}
		saved, err := store.UpsertTask(rec, *rev)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		_ = writeJSON(stdout, saved)
		return 0

	case "complete", "release":
		fs := flag.NewFlagSet("taskcoord "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		repoDir := fs.String("repo", cwd, "repository directory")
		id := fs.String("id", "", "task identifier (required)")
		rev := fs.Int("rev", 0, "expected current revision (required)")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		if *id == "" || *rev <= 0 {
			fmt.Fprintln(stderr, "-id and positive -rev are required")
			return 2
		}
		layout, err := ResolveRepoLayout(*repoDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		store := NewBoardStore(layout.CommonGitDir)
		bf, err := store.Load()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		var existing *TaskRecord
		for i := range bf.Tasks {
			if bf.Tasks[i].ID == *id {
				existing = &bf.Tasks[i]
				break
			}
		}
		if existing == nil {
			fmt.Fprintf(stderr, "TASK_NOT_FOUND: task %q not found\n", *id)
			return 1
		}
		next := *existing
		if sub == "complete" {
			next.Status = StatusCompleted
		} else {
			next.Status = StatusPending
			next.WorktreePath = ""
		}
		saved, err := store.UpsertTask(next, *rev)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		_ = writeJSON(stdout, saved)
		return 0

	case "check":
		fs := flag.NewFlagSet("taskcoord check", flag.ContinueOnError)
		fs.SetOutput(stderr)
		repoDir := fs.String("repo", cwd, "repository directory")
		id := fs.String("id", "candidate", "task id to evaluate (uses board entry if already registered)")
		mode := fs.String("mode", "", "override task mode: refactor | extension | survey")
		depends := fs.String("depends", "", "comma-separated upstream task IDs")
		writeScopes := fs.String("write", "", "comma-separated repo-relative write scope prefixes")
		frozenScopes := fs.String("frozen", "", "comma-separated repo-relative frozen scope prefixes")
		seams := fs.String("seams", "", "comma-separated seam targets")
		gitBase := fs.String("git-base", "HEAD", "git base ref for live checkout diff inspection")
		noLiveDiff := fs.Bool("no-live-diff", false, "skip git diff inspection of current checkout")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		layout, err := ResolveRepoLayout(*repoDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		bf, err := NewBoardStore(layout.CommonGitDir).Load()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}

		cand := TaskRecord{
			ID:     strings.TrimSpace(*id),
			Mode:   ModeExtension,
			Status: StatusInProgress,
		}
		for _, t := range bf.Tasks {
			if t.ID == cand.ID {
				cand = t
				break
			}
		}
		if *mode != "" {
			cand.Mode = TaskMode(strings.TrimSpace(*mode))
		}
		if err := validateMode(cand.Mode); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		if *depends != "" {
			cand.DependsOn = splitCSV(*depends)
		}
		if *writeScopes != "" {
			if cand.WriteScopes, err = NormalizeScopes(splitCSV(*writeScopes)); err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
		}
		if *frozenScopes != "" {
			if cand.FrozenScopes, err = NormalizeScopes(splitCSV(*frozenScopes)); err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
		}
		if *seams != "" {
			cand.SeamTargets = compactSortedStrings(splitCSV(*seams))
		}

		var livePaths []string
		if !*noLiveDiff {
			if changed, diffErr := spigraph.GitChangedFiles(layout.CheckoutRoot, *gitBase); diffErr == nil {
				livePaths = changed
			}
		}

		backendRoot := resolveBackendRoot(layout.CheckoutRoot)
		top, _ := spigraph.LoadTopology(backendRoot) // Optional in synthetic repos without backend/extensions.

		report := EvaluateConflicts(cand, livePaths, bf, top)
		_ = writeJSON(stdout, report)
		if !report.OK {
			return 1
		}
		return 0

	case "worktree":
		if len(rest) == 0 {
			fmt.Fprintln(stderr, "usage: taskcoord worktree <create|remove|list> [flags]")
			return 2
		}
		wtSub := rest[0]
		wtArgs := rest[1:]
		switch wtSub {
		case "create":
			fs := flag.NewFlagSet("taskcoord worktree create", flag.ContinueOnError)
			fs.SetOutput(stderr)
			repoDir := fs.String("repo", cwd, "repository directory")
			id := fs.String("id", "", "kebab-case worktree & task identifier (required)")
			from := fs.String("from", "HEAD", "base commit or ref")
			branch := fs.String("branch", "", "branch name (default task/<id>)")
			mode := fs.String("mode", "", "optional task mode to claim on board (refactor|extension|survey)")
			depends := fs.String("depends", "", "comma-separated upstream task IDs")
			writeScopes := fs.String("write", "", "comma-separated repo-relative write scopes")
			frozenScopes := fs.String("frozen", "", "comma-separated repo-relative frozen scopes")
			seams := fs.String("seams", "", "comma-separated seam targets")
			if err := fs.Parse(wtArgs); err != nil {
				return 2
			}
			if *id == "" {
				fmt.Fprintln(stderr, "-id is required")
				return 2
			}
			layout, err := ResolveRepoLayout(*repoDir)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			store := NewBoardStore(layout.CommonGitDir)

			// If claiming on board, preflight conflict & dependency rules BEFORE creating git branch/directory.
			if *mode != "" {
				ws, err := NormalizeScopes(splitCSV(*writeScopes))
				if err != nil {
					fmt.Fprintln(stderr, err)
					return 2
				}
				fr, err := NormalizeScopes(splitCSV(*frozenScopes))
				if err != nil {
					fmt.Fprintln(stderr, err)
					return 2
				}
				bf, err := store.Load()
				if err != nil {
					fmt.Fprintln(stderr, err)
					return 1
				}
				cand := TaskRecord{
					ID:           *id,
					Mode:         TaskMode(*mode),
					Status:       StatusInProgress,
					DependsOn:    splitCSV(*depends),
					WriteScopes:  ws,
					FrozenScopes: fr,
					SeamTargets:  compactSortedStrings(splitCSV(*seams)),
				}
				top, _ := spigraph.LoadTopology(resolveBackendRoot(layout.CheckoutRoot))
				if report := EvaluateConflicts(cand, nil, bf, top); !report.OK {
					_ = writeJSON(stderr, report)
					return 1
				}
			}

			res, err := CreateWorktree(layout, *id, *from, *branch)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if *mode != "" {
				_, err = store.UpsertTask(TaskRecord{
					ID:           *id,
					Mode:         TaskMode(*mode),
					Status:       StatusInProgress,
					Branch:       res.Branch,
					BaseRef:      res.BaseCommit,
					DependsOn:    splitCSV(*depends),
					WorktreePath: res.Path,
					WriteScopes:  splitCSV(*writeScopes),
					FrozenScopes: splitCSV(*frozenScopes),
					SeamTargets:  splitCSV(*seams),
				}, 0)
				if err != nil {
					fmt.Fprintf(stderr, "worktree created at %s, but board claim failed: %v\n", res.Path, err)
					return 1
				}
			}
			_ = writeJSON(stdout, res)
			return 0

		case "remove":
			fs := flag.NewFlagSet("taskcoord worktree remove", flag.ContinueOnError)
			fs.SetOutput(stderr)
			repoDir := fs.String("repo", cwd, "repository directory")
			id := fs.String("id", "", "worktree id (required)")
			if err := fs.Parse(wtArgs); err != nil {
				return 2
			}
			if *id == "" {
				fmt.Fprintln(stderr, "-id is required")
				return 2
			}
			layout, err := ResolveRepoLayout(*repoDir)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if err := RemoveWorktree(layout, NewBoardStore(layout.CommonGitDir), *id); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			_ = writeJSON(stdout, map[string]string{"removed": *id})
			return 0

		case "list":
			fs := flag.NewFlagSet("taskcoord worktree list", flag.ContinueOnError)
			fs.SetOutput(stderr)
			repoDir := fs.String("repo", cwd, "repository directory")
			if err := fs.Parse(wtArgs); err != nil {
				return 2
			}
			layout, err := ResolveRepoLayout(*repoDir)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			out, err := gitTrim(layout.MainRoot, "worktree", "list", "--porcelain")
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			fmt.Fprintln(stdout, out)
			return 0

		default:
			fmt.Fprintf(stderr, "unknown worktree subcommand %q\n", wtSub)
			return 2
		}
	default:
		fmt.Fprintf(stderr, "unknown taskcoord subcommand %q\n", sub)
		return 2
	}
}

func main() {
	code := runCLI(os.Args[1:], os.Stdout, os.Stderr)
	var cerr *CoordError
	_ = errors.As(nil, &cerr)
	os.Exit(code)
}
