package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RepoLayout holds resolved Git paths for the current checkout and shared repository.
type RepoLayout struct {
	CheckoutRoot string
	CommonGitDir string
	MainRoot     string
}

func gitTrim(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// ResolveRepoLayout resolves the current checkout root, shared $GIT_COMMON_DIR, and main checkout root.
func ResolveRepoLayout(startDir string) (RepoLayout, error) {
	top, err := gitTrim(startDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return RepoLayout{}, codedf("WORKTREE_NOT_GIT_REPO", "resolve checkout root: %v", err)
	}
	top, err = filepath.EvalSymlinks(top)
	if err != nil {
		return RepoLayout{}, err
	}

	commonRaw, err := gitTrim(top, "rev-parse", "--git-common-dir")
	if err != nil {
		return RepoLayout{}, err
	}
	if !filepath.IsAbs(commonRaw) {
		commonRaw = filepath.Join(top, commonRaw)
	}
	commonDir, err := filepath.EvalSymlinks(commonRaw)
	if err != nil {
		return RepoLayout{}, err
	}

	// For non-bare repositories, the parent of $GIT_COMMON_DIR (.git) is the primary checkout root.
	mainRoot := top
	if filepath.Base(commonDir) == ".git" {
		mainRoot = filepath.Dir(commonDir)
	}
	return RepoLayout{
		CheckoutRoot: top,
		CommonGitDir: commonDir,
		MainRoot:     mainRoot,
	}, nil
}

// MaterializeAgentsFile copies AGENTS.md as a regular file (never a symlink) into targetRoot.
// Source precedence: mainRoot/AGENTS.md -> targetRoot/.agents/templates/AGENTS.md -> mainRoot/.agents/templates/AGENTS.md.
func MaterializeAgentsFile(mainRoot, targetRoot string, force bool) (string, error) {
	dest := filepath.Join(targetRoot, "AGENTS.md")
	if info, err := os.Lstat(dest); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", codedf("AGENTS_SYMLINK_FORBIDDEN", "%s is a symlink; use a regular file to preserve doccheck containment and Windows portability", dest)
		}
		if !force {
			return dest, nil
		}
	}

	candidates := []string{
		filepath.Join(mainRoot, "AGENTS.md"),
		filepath.Join(targetRoot, ".agents", "templates", "AGENTS.md"),
		filepath.Join(mainRoot, ".agents", "templates", "AGENTS.md"),
	}
	var srcPath string
	var content []byte
	for _, cand := range candidates {
		info, err := os.Lstat(cand)
		if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		data, err := os.ReadFile(cand)
		if err == nil && len(data) > 0 {
			srcPath = cand
			content = data
			break
		}
	}
	if srcPath == "" {
		return "", codedf("AGENTS_TEMPLATE_MISSING", "no AGENTS.md or .agents/templates/AGENTS.md found")
	}
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	if err := os.WriteFile(dest, content, 0644); err != nil {
		return "", err
	}
	return srcPath, nil
}

// WorktreeResult reports a created or inspected worktree checkout.
type WorktreeResult struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	Branch       string `json:"branch"`
	BaseCommit   string `json:"baseCommit,omitempty"`
	AgentsSource string `json:"agentsSource,omitempty"`
}

// CreateWorktree allocates <mainRoot>/.agents/worktrees/<id> on a dedicated branch,
// enables git rerere, and copies a regular checkout-local AGENTS.md.
func CreateWorktree(layout RepoLayout, id, fromRef, branch string) (WorktreeResult, error) {
	if !validTaskID.MatchString(id) {
		return WorktreeResult{}, codedf("WORKTREE_INVALID_ARGUMENT", "worktree id %q must be kebab-case", id)
	}
	if fromRef == "" {
		fromRef = "HEAD"
	}
	if branch == "" {
		branch = "task/" + id
	}

	baseCommit, err := gitTrim(layout.CheckoutRoot, "rev-parse", "--verify", fromRef+"^{commit}")
	if err != nil {
		return WorktreeResult{}, codedf("WORKTREE_INVALID_BASE", "cannot resolve base commit %q: %v", fromRef, err)
	}

	poolDir := filepath.Join(layout.MainRoot, ".agents", "worktrees")
	createdPool := false
	if _, statErr := os.Stat(poolDir); os.IsNotExist(statErr) {
		createdPool = true
	}
	if err := os.MkdirAll(poolDir, 0755); err != nil {
		return WorktreeResult{}, err
	}
	ignoreFile := filepath.Join(poolDir, ".gitignore")
	if createdPool {
		_ = os.WriteFile(ignoreFile, []byte("*\n"), 0644) // Best-effort local ignore marker when pool directory is newly created.
	} else if _, statErr := os.Stat(ignoreFile); os.IsNotExist(statErr) {
		_ = os.WriteFile(ignoreFile, []byte("*\n"), 0644) // Ensure untracked worktree contents stay ignored in older checkouts.
	}

	wtPath := filepath.Join(poolDir, id)
	if _, err := os.Lstat(wtPath); err == nil {
		return WorktreeResult{}, codedf("WORKTREE_ALREADY_EXISTS", "worktree path %s already exists", wtPath)
	}

	if _, err := gitTrim(layout.MainRoot, "worktree", "add", "-b", branch, wtPath, baseCommit); err != nil {
		return WorktreeResult{}, codedf("WORKTREE_COMMAND_FAILED", "%v", err)
	}

	// Enable conflict resolution reuse (rerere) without autoUpdate so replayed resolutions are still reviewed before staging.
	if _, err := gitTrim(wtPath, "config", "rerere.enabled", "true"); err != nil {
		return WorktreeResult{}, codedf("WORKTREE_CONFIG_FAILED", "%v", err)
	}

	src, agentsErr := MaterializeAgentsFile(layout.MainRoot, wtPath, false)
	if agentsErr != nil {
		// Non-fatal if repo does not yet ship .agents/templates/AGENTS.md on baseRef; surface empty source.
		src = ""
	}

	return WorktreeResult{
		ID:           id,
		Path:         filepath.ToSlash(wtPath),
		Branch:       branch,
		BaseCommit:   baseCommit,
		AgentsSource: filepath.ToSlash(src),
	}, nil
}

// RemoveWorktree safely removes a clean managed worktree under .agents/worktrees/<id> without --force,
// preserving the Git branch and its commits.
func RemoveWorktree(layout RepoLayout, store *BoardStore, id string) error {
	if !validTaskID.MatchString(id) {
		return codedf("WORKTREE_INVALID_ARGUMENT", "worktree id %q must be kebab-case", id)
	}
	poolDir := filepath.Join(layout.MainRoot, ".agents", "worktrees")
	wtPath := filepath.Join(poolDir, id)
	info, err := os.Lstat(wtPath)
	if err != nil {
		return codedf("WORKTREE_NOT_FOUND", "worktree %s does not exist: %v", wtPath, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return codedf("WORKTREE_INVALID_TARGET", "worktree %s is not a regular directory", wtPath)
	}

	if filepath.Clean(layout.CheckoutRoot) == filepath.Clean(wtPath) {
		return codedf("WORKTREE_IN_USE", "cannot remove worktree %q from inside itself", id)
	}

	board, err := store.Load()
	if err != nil {
		return err
	}
	for _, t := range board.Tasks {
		if (t.ID == id || filepath.ToSlash(t.WorktreePath) == filepath.ToSlash(wtPath)) && isActiveStatus(t.Status) {
			return codedf("WORKTREE_TASK_ACTIVE", "task %q is still %s; complete or release it before removing worktree", t.ID, t.Status)
		}
	}

	// Refuse removal if any tracked modification or untracked non-ignored file exists.
	statusOut, err := gitTrim(wtPath, "status", "--porcelain")
	if err != nil {
		return codedf("WORKTREE_COMMAND_FAILED", "%v", err)
	}
	if statusOut != "" {
		return codedf("WORKTREE_DIRTY", "worktree %q has uncommitted or untracked changes:\n%s", id, statusOut)
	}

	// Remove checkout-local ignored AGENTS.md if present so git worktree remove succeeds cleanly without --force.
	localAgents := filepath.Join(wtPath, "AGENTS.md")
	if st, lerr := os.Lstat(localAgents); lerr == nil && st.Mode().IsRegular() {
		_ = removeWithWindowsRetry(localAgents) // Safe: local copy is untracked and ignored by /AGENTS.md.
	}

	// Clear ignored Go module/build cache (backend/.cache) before git worktree remove;
	// Go marks GOMODCACHE files ReadOnly, which causes git worktree remove to fail with Permission denied on Windows.
	if err := removeIgnoredCacheDir(wtPath, "backend/.cache"); err != nil {
		return codedf("WORKTREE_CACHE_CLEANUP_FAILED", "clean ignored cache in %q: %v", id, err)
	}

	if _, err := gitTrim(layout.MainRoot, "worktree", "remove", wtPath); err != nil {
		return codedf("WORKTREE_COMMAND_FAILED", "%v", err)
	}
	return nil
}

func removeIgnoredCacheDir(wtPath, relPath string) error {
	cacheDir := filepath.Join(wtPath, filepath.FromSlash(relPath))
	info, err := os.Lstat(cacheDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}
	// Only remove when Git confirms the directory is ignored and contains zero tracked files.
	if _, err := gitTrim(wtPath, "check-ignore", "-q", strings.TrimSuffix(relPath, "/")+"/"); err != nil {
		return nil
	}
	tracked, err := gitTrim(wtPath, "ls-files", "--", relPath)
	if err != nil || tracked != "" {
		return nil
	}
	if err := filepath.WalkDir(cacheDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		mode := fs.FileMode(0600)
		if d.IsDir() {
			mode = 0700
		}
		return os.Chmod(p, mode)
	}); err != nil {
		return err
	}
	return removeAllWithWindowsRetry(cacheDir)
}
