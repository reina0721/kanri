package arch_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type toolASTSpec struct {
	flags    map[string]bool
	literals map[string]bool
}

type toolingSchema struct {
	backendRoot string
	tasks       map[string]bool
	drillFlags  map[string]bool
	tools       map[string]toolASTSpec
}

var (
	forbiddenScriptExts = map[string]bool{
		".ps1": true,
		".cmd": true,
		".bat": true,
		".vbs": true,
		".py":  true,
		".sh":  true,
		".mjs": true,
		".cjs": true,
	}
	allowedRepoScripts = map[string]bool{
		// Standalone Release files generated and checked by tools/deploygen.
		"deploy/backend/deploy.sh":                   true,
		"deploy/console/deploy.sh":                   true,
		"deploy/web/deploy.sh":                       true,
		"backend/tools/go":                           true,
		"backend/tools/doccheck/archive.mjs":         true,
		"backend/tools/doccheck/check.mjs":           true,
		"backend/tools/doccheck/check.test.mjs":      true,
		"backend/tools/doccheck/dependencies.mjs":    true,
		"backend/tools/doccheck/governance.mjs":              true,
		"backend/tools/doccheck/governance.test.mjs":         true,
		// Reusable run_workflow domain fanout orchestration script.
		"backend/tools/workflows/fanout_audit_and_migrate.py": true,
	}
	legacyScriptDocTokenRe = regexp.MustCompile(`\b(?:go\.ps1|run\.ps1|go\.cmd|Taskfile\.ya?ml|powershell(?:\.exe)?)\b`)
	makeInvokeRe           = regexp.MustCompile(`(?:^|[` + "`" + `\s;&|()])make\s+([a-z0-9][a-z0-9_-]*)`)
	toolsGoInvokeRe        = regexp.MustCompile(`(?:\./tools/go|\./backend/tools/go)\s+([^\n` + "`" + `|;&)"']+)`)
)

func TestToolingAndCommandLiveness(t *testing.T) {
	backendRoot := projectRoot(t)
	repoRoot := backendRoot
	hasRepoRoot := false
	parent := filepath.Dir(backendRoot)
	if _, err := os.Stat(filepath.Join(parent, ".git")); err == nil {
		repoRoot = parent
		hasRepoRoot = true
	}

	// 1. Verify the single POSIX entrypoint backend/tools/go is clean and executable.
	goShim := filepath.Join(backendRoot, "tools", "go")
	info, err := os.Stat(goShim)
	if err != nil {
		t.Fatalf("missing unified POSIX entrypoint backend/tools/go: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		t.Errorf("backend/tools/go must be executable (mode %04o)", info.Mode().Perm())
	}
	shimBytes, err := os.ReadFile(goShim)
	if err != nil {
		t.Fatalf("read backend/tools/go: %v", err)
	}
	if bytes.Contains(shimBytes, []byte("\r")) {
		t.Errorf("backend/tools/go contains CR (\\r) bytes which corrupt #!/bin/sh")
	}
	if !bytes.HasPrefix(shimBytes, []byte("#!/bin/sh\n")) {
		t.Errorf("backend/tools/go must start with '#!/bin/sh\\n'")
	}

	// 2. Enforce zero script sprawl across the repository.
	walkErr := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case ".git", ".cache", "dist", "node_modules", ".zed", ".vscode", "testdata":
				return filepath.SkipDir
			}
			relDir, relErr := filepath.Rel(repoRoot, p)
			if relErr == nil {
				slashDir := filepath.ToSlash(relDir)
				if slashDir == ".agents/worktrees" || slashDir == ".agents/scratch" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, relErr := filepath.Rel(repoRoot, p)
		if relErr != nil {
			return relErr
		}
		slashRel := filepath.ToSlash(rel)
		if !hasRepoRoot {
			slashRel = "backend/" + slashRel
		}
		baseLower := strings.ToLower(name)
		if baseLower == "taskfile.yml" || baseLower == "taskfile.yaml" {
			t.Errorf("%s: Taskfile is retired; register tasks exclusively in backend/Makefile and backend/tools/devgo/tasks.go", slashRel)
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if forbiddenScriptExts[ext] && !allowedRepoScripts[slashRel] {
			t.Errorf("%s: unscoped script file is forbidden; consolidate tooling into backend/tools/devgo or a typed Go package under backend/tools/", slashRel)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("scan repository scripts: %v", walkErr)
	}

	// 3. Enforce 1:1 parity between Makefile TARGETS and tools/devgo CanonicalTasks().
	devgoTasks := parseDevgoCanonicalTasks(t, filepath.Join(backendRoot, "tools", "devgo", "tasks.go"))
	makeTargets := parseMakefileTargets(t, filepath.Join(backendRoot, "Makefile"))
	if !slices.Equal(makeTargets, devgoTasks) {
		t.Errorf("Makefile TARGETS %v != tools/devgo CanonicalTasks %v", makeTargets, devgoTasks)
	}

	// 4. Introspect live Go AST of every backend/tools/* package and verify all documented commands.
	schema := loadLiveToolingSchema(t, backendRoot, devgoTasks)
	docFiles := collectGovernedCommandDocs(t, repoRoot, backendRoot, hasRepoRoot)
	for _, docPath := range docFiles {
		raw, readErr := os.ReadFile(docPath)
		if readErr != nil {
			t.Fatalf("read %s: %v", docPath, readErr)
		}
		relDoc, relErr := filepath.Rel(repoRoot, docPath)
		if relErr != nil {
			relDoc = docPath
		}
		slashDoc := filepath.ToSlash(relDoc)
		for _, issue := range validateDocCommands(slashDoc, string(raw), schema) {
			t.Error(issue)
		}
	}
}

func TestCommandLivenessDetectsStaleToolSubcommandAndFlag(t *testing.T) {
	backendRoot := projectRoot(t)
	devgoTasks := parseDevgoCanonicalTasks(t, filepath.Join(backendRoot, "tools", "devgo", "tasks.go"))
	schema := loadLiveToolingSchema(t, backendRoot, devgoTasks)

	sample := strings.Join([]string{
		"# Stale Command Sample",
		"```sh",
		"make ghost-target",
		"./tools/go --task vanished-task",
		"./tools/go run ./tools/removedtool check",
		"./tools/go run ./tools/surfacecheck deadsubcmd",
		"./tools/go run ./tools/extcatalog check -profile serverfull -obsolete-flag x",
		"./tools/go build ./cmd/nonexistent-binary",
		".\\tools\\go.ps1 --task vet",
		"```",
	}, "\n")

	issues := validateDocCommands("synthetic.md", sample, schema)
	wantSubstrings := []string{
		"unknown make target \"ghost-target\"",
		"unknown --task target \"vanished-task\"",
		"non-existent tool package \"./tools/removedtool\"",
		"unknown subcommand \"deadsubcmd\" for ./tools/surfacecheck",
		"unknown flag \"-obsolete-flag\" for ./tools/extcatalog",
		"non-existent command package \"./cmd/nonexistent-binary\"",
		"legacy script/runner reference",
	}
	joined := strings.Join(issues, "\n")
	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Errorf("expected negative-control issue containing %q, got:\n%s", want, joined)
		}
	}
}

func loadLiveToolingSchema(t *testing.T, backendRoot string, devgoTasks []string) toolingSchema {
	t.Helper()
	taskSet := make(map[string]bool, len(devgoTasks))
	for _, name := range devgoTasks {
		taskSet[name] = true
	}

	toolsDir := filepath.Join(backendRoot, "tools")
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		t.Fatalf("read %s: %v", toolsDir, err)
	}

	toolsMap := map[string]toolASTSpec{}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "internal" || entry.Name() == "doccheck" {
			continue
		}
		pkgDir := filepath.Join(toolsDir, entry.Name())
		spec, hasGo := parseToolPackageAST(t, pkgDir)
		if hasGo {
			toolsMap[entry.Name()] = spec
		}
	}

	drillFlags := map[string]bool{
		"policy-file":        true,
		"mongod":             true,
		"database-tools-dir": true,
		"maintenance-exe":    true,
		"runner-timeout":     true,
	}

	return toolingSchema{
		backendRoot: backendRoot,
		tasks:       taskSet,
		drillFlags:  drillFlags,
		tools:       toolsMap,
	}
}

func parseToolPackageAST(t *testing.T, pkgDir string) (toolASTSpec, bool) {
	t.Helper()
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		t.Fatalf("read %s: %v", pkgDir, err)
	}
	spec := toolASTSpec{
		flags:    map[string]bool{},
		literals: map[string]bool{},
	}
	fset := token.NewFileSet()
	goFiles := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		goFiles++
		file, parseErr := parser.ParseFile(fset, filepath.Join(pkgDir, name), nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s/%s: %v", pkgDir, name, parseErr)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind == token.STRING {
					if s, unqErr := strconv.Unquote(node.Value); unqErr == nil && s != "" {
						spec.literals[s] = true
					}
				}
			case *ast.CallExpr:
				sel, ok := node.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "String", "Bool", "Int", "Int64", "Uint", "Uint64", "Float64", "Duration", "Func":
					if len(node.Args) >= 1 {
						if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if s, unqErr := strconv.Unquote(lit.Value); unqErr == nil && s != "" {
								spec.flags[s] = true
							}
						}
					}
				case "StringVar", "BoolVar", "IntVar", "Int64Var", "UintVar", "Uint64Var", "Float64Var", "DurationVar", "Var":
					if len(node.Args) >= 2 {
						if lit, ok := node.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if s, unqErr := strconv.Unquote(lit.Value); unqErr == nil && s != "" {
								spec.flags[s] = true
							}
						}
					}
				}
			}
			return true
		})
	}
	return spec, goFiles > 0
}

func collectGovernedCommandDocs(t *testing.T, repoRoot, backendRoot string, hasRepoRoot bool) []string {
	t.Helper()
	var files []string
	walkRoot := backendRoot
	if hasRepoRoot {
		walkRoot = repoRoot
	}
	err := filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".cache", "dist", "node_modules", ".zed", ".vscode":
				return filepath.SkipDir
			}
			rel, relErr := filepath.Rel(repoRoot, p)
			if relErr == nil {
				slash := filepath.ToSlash(rel)
				if slash == ".agents/worktrees" || slash == ".agents/scratch" || strings.HasPrefix(slash, "backend/docs/changelog") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".md") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("collect docs: %v", err)
	}
	slices.Sort(files)
	return files
}

func validateDocCommands(relDoc, raw string, schema toolingSchema) []string {
	var issues []string
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")

	for idx, line := range lines {
		lineNo := idx + 1
		if m := legacyScriptDocTokenRe.FindString(line); m != "" {
			issues = append(issues, fmt.Sprintf("%s:%d: legacy script/runner reference %q is forbidden; use './tools/go' or 'make'", relDoc, lineNo, m))
		}

		for _, m := range makeInvokeRe.FindAllStringSubmatch(line, -1) {
			target := m[1]
			if isPlaceholderToken(target) {
				continue
			}
			// Skip prose phrases like "make sure" in English descriptions outside command targets.
			if target == "sure" || target == "it" || target == "a" || target == "the" {
				continue
			}
			if !schema.tasks[target] {
				issues = append(issues, fmt.Sprintf("%s:%d: unknown make target %q (not in backend/Makefile TARGETS)", relDoc, lineNo, target))
			}
		}

		// Handle backslash line continuations for multi-line ./tools/go invocations.
		fullLine := line
		for end := idx; strings.HasSuffix(strings.TrimSpace(fullLine), `\`) && end+1 < len(lines); end++ {
			fullLine = strings.TrimSuffix(strings.TrimSpace(fullLine), `\`) + " " + strings.TrimSpace(lines[end+1])
		}
		for _, m := range toolsGoInvokeRe.FindAllStringSubmatch(fullLine, -1) {
			if errMsg := validateToolsGoArgs(m[1], schema); errMsg != "" {
				issues = append(issues, fmt.Sprintf("%s:%d: %s", relDoc, lineNo, errMsg))
			}
		}
	}
	return issues
}

func validateToolsGoArgs(argStr string, schema toolingSchema) string {
	// Strip trailing shell comments.
	if idx := strings.Index(argStr, " #"); idx >= 0 {
		argStr = argStr[:idx]
	}
	tokens := strings.Fields(strings.TrimSpace(argStr))
	if len(tokens) == 0 || isPlaceholderToken(tokens[0]) {
		return ""
	}

	if tokens[0] == "release" && len(tokens) == 1 {
		return ""
	}
	if tokens[0] == "--task" {
		if len(tokens) < 2 {
			return "missing target after --task"
		}
		if !isPlaceholderToken(tokens[1]) && !schema.tasks[tokens[1]] {
			return fmt.Sprintf("unknown --task target %q", tokens[1])
		}
		return ""
	}
	if after, ok := strings.CutPrefix(tokens[0], "--task="); ok {
		if !isPlaceholderToken(after) && !schema.tasks[after] {
			return fmt.Sprintf("unknown --task target %q", after)
		}
		return ""
	}
	if tokens[0] == "drill" || tokens[0] == "--recovery-drill" {
		for i := 1; i < len(tokens); i++ {
			tok := tokens[i]
			if !strings.HasPrefix(tok, "-") || isPlaceholderToken(tok) {
				continue
			}
			name, _, _ := strings.Cut(strings.TrimLeft(tok, "-"), "=")
			if !schema.drillFlags[name] {
				return fmt.Sprintf("unknown drill flag %q", tok)
			}
		}
		return ""
	}

	if tokens[0] == "--fast" || tokens[0] == "-fast" {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 || isPlaceholderToken(tokens[0]) {
		return ""
	}

	// Skip leading -C <dir> if present.
	if tokens[0] == "-C" && len(tokens) >= 3 {
		tokens = tokens[2:]
	} else if strings.HasPrefix(tokens[0], "-C=") && len(tokens) >= 2 {
		tokens = tokens[1:]
	}

	goSub := tokens[0]
	switch goSub {
	case "run":
		if len(tokens) < 2 || isPlaceholderToken(tokens[1]) {
			return ""
		}
		pkg := tokens[1]
		if toolName, ok := strings.CutPrefix(pkg, "./tools/"); ok {
			toolName, _, _ = strings.Cut(toolName, "/")
			spec, exists := schema.tools[toolName]
			if !exists {
				return fmt.Sprintf("non-existent tool package %q", pkg)
			}
			rest := tokens[2:]
			startFlags := 0
			if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && !isPlaceholderToken(rest[0]) {
				sub := rest[0]
				if !spec.literals[sub] {
					return fmt.Sprintf("unknown subcommand %q for ./tools/%s", sub, toolName)
				}
				startFlags = 1
				// taskcoord worktree <create|remove|list> has a second-level subcommand.
				if toolName == "taskcoord" && sub == "worktree" && len(rest) > 1 && !strings.HasPrefix(rest[1], "-") && !isPlaceholderToken(rest[1]) {
					if !spec.literals[rest[1]] {
						return fmt.Sprintf("unknown worktree subcommand %q for ./tools/taskcoord", rest[1])
					}
					startFlags = 2
				}
			}
			for i := startFlags; i < len(rest); i++ {
				tok := rest[i]
				if !strings.HasPrefix(tok, "-") || isPlaceholderToken(tok) {
					continue
				}
				flagName, _, _ := strings.Cut(strings.TrimLeft(tok, "-"), "=")
				if flagName == "h" || flagName == "help" {
					continue
				}
				if !spec.flags[flagName] {
					return fmt.Sprintf("unknown flag %q for ./tools/%s", tok, toolName)
				}
			}
		} else if cmdName, ok := strings.CutPrefix(pkg, "./cmd/"); ok {
			if !isPlaceholderToken(cmdName) {
				if _, err := os.Stat(filepath.Join(schema.backendRoot, "cmd", cmdName, "main.go")); err != nil {
					return fmt.Sprintf("non-existent command package %q", pkg)
				}
			}
		}
	case "build":
		last := tokens[len(tokens)-1]
		if cmdName, ok := strings.CutPrefix(last, "./cmd/"); ok && !isPlaceholderToken(cmdName) {
			if _, err := os.Stat(filepath.Join(schema.backendRoot, "cmd", cmdName, "main.go")); err != nil {
				return fmt.Sprintf("non-existent command package %q", last)
			}
		}
	}
	return ""
}

func isPlaceholderToken(tok string) bool {
	return strings.Contains(tok, "<") || strings.Contains(tok, ">") || strings.Contains(tok, "{") || strings.Contains(tok, "}") || strings.Contains(tok, "$") || strings.Contains(tok, "*") || tok == "..."
}

func parseDevgoCanonicalTasks(t *testing.T, tasksGoPath string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, tasksGoPath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", tasksGoPath, err)
	}
	var out []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "CanonicalTasks" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING {
				if unq, unqErr := strconv.Unquote(lit.Value); unqErr == nil {
					out = append(out, unq)
				}
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatalf("no task literals found in CanonicalTasks() in %s", tasksGoPath)
	}
	slices.Sort(out)
	return out
}

func parseMakefileTargets(t *testing.T, makefilePath string) []string {
	t.Helper()
	raw, err := os.ReadFile(makefilePath)
	if err != nil {
		t.Fatalf("read %s: %v", makefilePath, err)
	}
	var out []string
	for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "TARGETS :="); ok {
			out = strings.Fields(rest)
			break
		}
	}
	slices.Sort(out)
	return out
}
