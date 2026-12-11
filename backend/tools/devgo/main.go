// Command devgo is the unified checkout Go wrapper and task orchestrator backing ./tools/go and Makefile.
package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

//go:embed main.go
var embeddedMainGo []byte

//go:embed tasks.go
var embeddedTasksGo []byte

const workspaceTemplate = `go 1.27.5

use (
	..
	../kernel
	../contracts
)

replace (
	github.com/reina0721/kanri/backend/kernel v0.0.0 => ../kernel
	github.com/reina0721/kanri/backend/contracts v0.0.0 => ../contracts
)
`

type checkoutRoots struct {
	backendRoot     string
	mainBackendRoot string
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	roots, err := resolveRoots()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if code, reexeced := maybeRebuildSelf(roots); reexeced {
		return code
	}

	envMap, envSlice, err := buildIsolatedEnv(roots)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if len(args) == 1 && args[0] == "release" {
		return runTask(roots, envMap, envSlice, "release")
	}
	if len(args) == 2 && args[0] == "--task" {
		return runTask(roots, envMap, envSlice, args[1])
	}
	if len(args) == 1 && strings.HasPrefix(args[0], "--task=") {
		return runTask(roots, envMap, envSlice, strings.TrimPrefix(args[0], "--task="))
	}
	if len(args) >= 1 && (args[0] == "drill" || args[0] == "--recovery-drill") {
		return runRecoveryDrill(roots, envMap, args[1:])
	}

	goBin, err := resolveGoBinary(roots, envMap["GO"])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	fast, goArgs := stripFastFlag(args)
	if len(goArgs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ./tools/go [--fast] <go-arguments...> | --task <target> | drill <flags...> | release")
		return 2
	}

	if goArgs[0] != "version" {
		if err := prepareWorkspace(roots.backendRoot); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !fast && needsCatalogCheck(roots.backendRoot, goArgs) {
			tags := extractBuildTags(goArgs)
			if err := checkAllProfiles(roots.backendRoot, goBin, envSlice, envMap["GOOS"], envMap["GOARCH"], tags); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}

	execArgs := goArgs
	execEnv := envSlice
	if slices.Contains(goArgs, "./tools/extcatalog") && slices.Contains(goArgs, "run") {
		execArgs, execEnv = adaptExtcatalogInvocation(goArgs, envMap, envSlice)
	}

	return execPassthrough(roots.backendRoot, goBin, execArgs, execEnv)
}

func isBackendRoot(dir string) bool {
	for _, rel := range []string{"go.mod", "kernel/go.mod", "contracts/go.mod", "tools/go.env"} {
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil || st.IsDir() {
			return false
		}
	}
	return true
}

func resolveRoots() (checkoutRoots, error) {
	var backend string
	if exe, err := os.Executable(); err == nil {
		if realExe, evalErr := filepath.EvalSymlinks(exe); evalErr == nil {
			exe = realExe
		}
		cand := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", ".."))
		if isBackendRoot(cand) {
			backend = cand
		}
	}
	if backend == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return checkoutRoots{}, err
		}
		for cur := cwd; ; {
			if isBackendRoot(cur) {
				backend = cur
				break
			}
			if sub := filepath.Join(cur, "backend"); isBackendRoot(sub) {
				backend = sub
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				return checkoutRoots{}, errors.New("cannot locate backend root containing go.mod, kernel/go.mod, contracts/go.mod, and tools/go.env")
			}
			cur = parent
		}
	}
	if realBackend, err := filepath.EvalSymlinks(backend); err == nil {
		backend = realBackend
	}
	return checkoutRoots{
		backendRoot:     backend,
		mainBackendRoot: resolveMainBackendRoot(backend),
	}, nil
}

func resolveMainBackendRoot(backendRoot string) string {
	repoRoot := filepath.Dir(backendRoot)
	dotGit := filepath.Join(repoRoot, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil || info.IsDir() {
		return backendRoot
	}
	raw, err := os.ReadFile(dotGit)
	if err == nil {
		line := strings.TrimSpace(string(raw))
		if gitDir, ok := strings.CutPrefix(line, "gitdir:"); ok {
			gitDir = strings.TrimSpace(gitDir)
			if !filepath.IsAbs(gitDir) {
				gitDir = filepath.Join(repoRoot, gitDir)
			}
			commonDir := gitDir
			if commonRaw, cerr := os.ReadFile(filepath.Join(gitDir, "commondir")); cerr == nil {
				relCommon := strings.TrimSpace(string(commonRaw))
				if filepath.IsAbs(relCommon) {
					commonDir = relCommon
				} else {
					commonDir = filepath.Clean(filepath.Join(gitDir, relCommon))
				}
			}
			if realCommon, evalErr := filepath.EvalSymlinks(commonDir); evalErr == nil {
				commonDir = realCommon
			}
			if filepath.Base(commonDir) == ".git" {
				cand := filepath.Join(filepath.Dir(commonDir), "backend")
				if isBackendRoot(cand) {
					return cand
				}
			}
		}
	}
	return backendRoot
}

func normalizeLF(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

func isDevgoSourceCurrent(backendRoot string) bool {
	devgoDir := filepath.Join(backendRoot, "tools", "devgo")
	entries, err := os.ReadDir(devgoDir)
	if err != nil {
		return true
	}
	goFileCount := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		goFileCount++
		if name != "main.go" && name != "tasks.go" {
			return false
		}
	}
	if goFileCount != 2 {
		return false
	}
	diskMain, err := os.ReadFile(filepath.Join(devgoDir, "main.go"))
	if err != nil || !bytes.Equal(normalizeLF(diskMain), normalizeLF(embeddedMainGo)) {
		return false
	}
	diskTasks, err := os.ReadFile(filepath.Join(devgoDir, "tasks.go"))
	if err != nil || !bytes.Equal(normalizeLF(diskTasks), normalizeLF(embeddedTasksGo)) {
		return false
	}
	return true
}

func maybeRebuildSelf(roots checkoutRoots) (int, bool) {
	if os.Getenv("KANRI_DEVGO_REBUILT") == "1" {
		return 0, false
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, false
	}
	if realExe, evalErr := filepath.EvalSymlinks(exe); evalErr == nil {
		exe = realExe
	}
	toolsCacheDir := filepath.Join(roots.backendRoot, ".cache", "tools")
	rel, err := filepath.Rel(toolsCacheDir, exe)
	if err != nil || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) || !strings.HasPrefix(filepath.Base(exe), "devgo-") {
		return 0, false
	}
	if isDevgoSourceCurrent(roots.backendRoot) {
		return 0, false
	}

	goBin, err := resolveGoBinary(roots, os.Getenv("GO"))
	if err != nil {
		return 0, false
	}
	cacheDir := filepath.Join(roots.backendRoot, ".cache")
	tmpDir := filepath.Join(cacheDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "prepare temp dir for devgo rebuild: %v\n", err)
		return 1, true
	}
	if err := os.MkdirAll(toolsCacheDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "prepare tools cache dir for devgo rebuild: %v\n", err)
		return 1, true
	}

	tmpExe := fmt.Sprintf("%s.tmp.%d", exe, os.Getpid())
	defer os.Remove(tmpExe)

	buildCmd := exec.Command(goBin, "build", "-o", tmpExe, "./tools/devgo")
	buildCmd.Dir = roots.backendRoot
	buildCmd.Env = append(os.Environ(),
		"GOWORK=off",
		"CGO_ENABLED=0",
		"GOCACHE="+filepath.Join(cacheDir, "build"),
		"GOMODCACHE="+filepath.Join(cacheDir, "modules"),
		"GOTMPDIR="+tmpDir,
	)
	buildCmd.Stdout = os.Stderr
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "rebuild devgo failed: %v\n", err)
		return 1, true
	}

	if err := os.Rename(tmpExe, exe); err != nil {
		if _, statErr := os.Stat(exe); statErr != nil {
			fmt.Fprintf(os.Stderr, "install rebuilt devgo failed: %v\n", err)
			return 1, true
		}
	}

	nextEnv := append(os.Environ(), "KANRI_DEVGO_REBUILT=1")
	if execErr := syscall.Exec(exe, os.Args, nextEnv); execErr == nil {
		return 0, true
	}
	return execPassthrough(roots.backendRoot, exe, os.Args[1:], nextEnv), true
}

func parseGoDirectiveVersion(backendRoot string) string {
	raw, err := os.ReadFile(filepath.Join(backendRoot, "go.mod"))
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "go "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return ""
}

func resolveGoBinary(roots checkoutRoots, explicitGo string) (string, error) {
	forbidden := shimPathsSet(roots.backendRoot)

	isUsable := func(cand string) (string, bool) {
		if strings.TrimSpace(cand) == "" {
			return "", false
		}
		resolved, err := exec.LookPath(cand)
		if err != nil {
			return "", false
		}
		abs, err := filepath.Abs(resolved)
		if err != nil {
			abs = resolved
		}
		if realPath, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			abs = realPath
		}
		if forbidden[filepath.Clean(abs)] {
			return "", false
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return "", false
		}
		return abs, true
	}

	if strings.TrimSpace(explicitGo) != "" {
		if bin, ok := isUsable(explicitGo); ok {
			return bin, nil
		}
		return "", fmt.Errorf("configured GO executable %q was not found or points to the wrapper itself", explicitGo)
	}

	for dir := range strings.SplitSeq(os.Getenv("PATH"), string(os.PathListSeparator)) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		if bin, ok := isUsable(filepath.Join(dir, "go")); ok {
			return bin, nil
		}
	}

	goVer := parseGoDirectiveVersion(roots.backendRoot)
	searchBases := []string{roots.backendRoot}
	if roots.mainBackendRoot != "" && roots.mainBackendRoot != roots.backendRoot {
		searchBases = append(searchBases, roots.mainBackendRoot)
	}
	for _, base := range searchBases {
		if goVer != "" {
			if bin, ok := isUsable(filepath.Join(base, ".cache", "tools", "go"+goVer, "bin", "go")); ok {
				return bin, nil
			}
		}
		matches, err := filepath.Glob(filepath.Join(base, ".cache", "tools", "go*", "bin", "go"))
		if err == nil {
			slices.Sort(matches)
			for i := len(matches) - 1; i >= 0; i-- {
				if bin, ok := isUsable(matches[i]); ok {
					return bin, nil
				}
			}
		}
	}

	stdFallbacks := []string{
		"/usr/local/go/bin/go",
		"/opt/homebrew/bin/go",
		"/usr/bin/go",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		stdFallbacks = append(stdFallbacks,
			filepath.Join(home, ".local", "bin", "go"),
			filepath.Join(home, "sdk", "go"+goVer, "bin", "go"),
		)
	}
	for _, cand := range stdFallbacks {
		if bin, ok := isUsable(cand); ok {
			return bin, nil
		}
	}

	return "", errors.New("Go toolchain not found: install Go 1.27.5+, add go to PATH, or set GO=/path/to/go")
}

func shimPathsSet(backendRoot string) map[string]bool {
	m := map[string]bool{}
	add := func(p string) {
		if abs, err := filepath.Abs(p); err == nil {
			m[filepath.Clean(abs)] = true
			if realP, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
				m[filepath.Clean(realP)] = true
			}
		}
	}
	add(filepath.Join(backendRoot, "tools", "go"))
	if exe, err := os.Executable(); err == nil {
		add(exe)
	}
	return m
}

func parseEnvFile(content, cacheDir string) (map[string]string, error) {
	out := map[string]string{}
	for idx, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid tools/go.env entry on line %d: %q", idx+1, rawLine)
		}
		key := strings.TrimSpace(k)
		val := strings.ReplaceAll(strings.TrimSpace(v), "${KANRI_GO_CACHE}", cacheDir)
		out[key] = val
	}
	return out, nil
}

func localFileProxyURL(dir string) string {
	slash := filepath.ToSlash(dir)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

func buildIsolatedEnv(roots checkoutRoots) (map[string]string, []string, error) {
	rawEnvFile, err := os.ReadFile(filepath.Join(roots.backendRoot, "tools", "go.env"))
	if err != nil {
		return nil, nil, fmt.Errorf("read tools/go.env: %w", err)
	}
	cacheDir := filepath.Join(roots.backendRoot, ".cache")
	settings, err := parseEnvFile(string(rawEnvFile), cacheDir)
	if err != nil {
		return nil, nil, err
	}

	envMap := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			envMap[k] = v
		}
	}
	for k, v := range settings {
		envMap[k] = v
	}

	if roots.mainBackendRoot != "" && roots.mainBackendRoot != roots.backendRoot {
		if _, explicit := os.LookupEnv("GOPROXY"); !explicit {
			sharedDL := filepath.Join(roots.mainBackendRoot, ".cache", "modules", "cache", "download")
			if st, statErr := os.Stat(sharedDL); statErr == nil && st.IsDir() {
				envMap["GOPROXY"] = localFileProxyURL(sharedDL) + ",https://proxy.golang.org,direct"
			}
		}
	}

	if err := os.MkdirAll(envMap["GOTMPDIR"], 0755); err != nil {
		return nil, nil, err
	}
	telemetryDir := envMap["TEST_TELEMETRY_DIR"]
	if err := os.MkdirAll(telemetryDir, 0755); err != nil {
		return nil, nil, err
	}
	modeFile := filepath.Join(telemetryDir, "mode")
	if _, err := os.Stat(modeFile); os.IsNotExist(err) {
		if writeErr := os.WriteFile(modeFile, []byte("off\n"), 0644); writeErr != nil {
			if _, recheck := os.Stat(modeFile); recheck != nil {
				return nil, nil, writeErr
			}
		}
	}

	return envMap, mapToEnvSlice(envMap), nil
}

func mapToEnvSlice(envMap map[string]string) []string {
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+envMap[k])
	}
	return out
}

func withEnvOverrides(base map[string]string, overrides map[string]*string) []string {
	cloned := make(map[string]string, len(base)+len(overrides))
	for k, v := range base {
		cloned[k] = v
	}
	for k, v := range overrides {
		delete(cloned, k)
		if v != nil {
			cloned[k] = *v
		}
	}
	return mapToEnvSlice(cloned)
}

func strPtr(s string) *string { return &s }

func stripFastFlag(args []string) (bool, []string) {
	if len(args) > 0 {
		switch args[0] {
		case "--fast", "-fast", "-Fast":
			return true, args[1:]
		}
	}
	return false, args
}

func needsCatalogCheck(backendRoot string, goArgs []string) bool {
	if slices.Contains(goArgs, "./tools/extcatalog") {
		return false
	}
	start := 0
	dir := backendRoot
	if len(goArgs) >= 3 && goArgs[0] == "-C" {
		dir = filepath.Join(backendRoot, goArgs[1])
		start = 2
	} else if len(goArgs) >= 2 && strings.HasPrefix(goArgs[0], "-C=") {
		dir = filepath.Join(backendRoot, strings.TrimPrefix(goArgs[0], "-C="))
		start = 1
	}
	if filepath.Clean(dir) != filepath.Clean(backendRoot) || len(goArgs) <= start {
		return false
	}
	switch goArgs[start] {
	case "build", "run", "test", "vet", "install":
		return true
	default:
		return false
	}
}

func extractBuildTags(goArgs []string) string {
	for i := 1; i < len(goArgs); i++ {
		if after, ok := strings.CutPrefix(goArgs[i], "-tags="); ok {
			return after
		}
		if goArgs[i] == "-tags" && i+1 < len(goArgs) {
			return goArgs[i+1]
		}
	}
	return ""
}

func adaptExtcatalogInvocation(goArgs []string, envMap map[string]string, defaultEnv []string) ([]string, []string) {
	catalogArgs := slices.Clone(goArgs)
	targetOS := envMap["GOOS"]
	targetArch := envMap["GOARCH"]
	hasFlag := func(prefix string) bool {
		for _, a := range goArgs {
			if a == prefix || strings.HasPrefix(a, prefix+"=") {
				return true
			}
		}
		return false
	}
	isTemplate := slices.Contains(goArgs, "template")
	if targetOS != "" && !hasFlag("-goos") && !isTemplate {
		catalogArgs = append(catalogArgs, "-goos", targetOS)
	}
	if targetArch != "" && !hasFlag("-goarch") && !isTemplate {
		catalogArgs = append(catalogArgs, "-goarch", targetArch)
	}
	if targetOS == "" && targetArch == "" {
		return catalogArgs, defaultEnv
	}
	env := withEnvOverrides(envMap, map[string]*string{
		"GOOS":   nil,
		"GOARCH": nil,
	})
	return catalogArgs, env
}

func prepareWorkspace(backendRoot string) error {
	for _, name := range []string{"go.mod", "kernel/go.mod", "contracts/go.mod"} {
		if _, err := os.Stat(filepath.Join(backendRoot, filepath.FromSlash(name))); err != nil {
			return fmt.Errorf("prepare workspace: %w", err)
		}
	}
	cache := filepath.Join(backendRoot, ".cache")
	if err := os.MkdirAll(cache, 0755); err != nil {
		return err
	}
	target := filepath.Join(cache, "go.work")
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := publishWorkspaceFile(cache, target)
		var errno syscall.Errno
		if err == nil || runtime.GOOS != "windows" || !errors.As(err, &errno) || (errno != 32 && errno != 33 && errno != 5) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func publishWorkspaceFile(cache, target string) error {
	old, err := os.ReadFile(target)
	missing := os.IsNotExist(err)
	if err == nil && bytes.Equal(old, []byte(workspaceTemplate)) {
		return nil
	}
	if err != nil && !missing {
		return err
	}
	f, err := os.CreateTemp(cache, ".go.work-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(workspaceTemplate); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if missing {
		if err := os.Link(f.Name(), target); err == nil {
			return nil
		}
		if current, err := os.ReadFile(target); err == nil && bytes.Equal(current, []byte(workspaceTemplate)) {
			return nil
		}
	}
	return os.Rename(f.Name(), target)
}

func listCatalogProfiles(backendRoot string) ([]string, error) {
	dir := filepath.Join(backendRoot, "extensions", "catalog")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unexpected symlink in %s: %s", dir, entry.Name())
		}
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no profiles in %s", dir)
	}
	slices.Sort(names)
	return names, nil
}

func checkAllProfiles(backendRoot, goBin string, baseEnv []string, targetOS, targetArch, buildTags string) error {
	names, err := listCatalogProfiles(backendRoot)
	if err != nil {
		return err
	}
	workfile := filepath.Join(backendRoot, ".cache", "go.work")
	for _, profile := range names {
		args := []string{"run", "./tools/extcatalog", "check", "-profile", profile}
		if targetOS != "" {
			args = append(args, "-goos", targetOS)
		}
		if targetArch != "" {
			args = append(args, "-goarch", targetArch)
		}
		if buildTags != "" {
			args = append(args, "-tags", buildTags)
		}
		cmd := exec.Command(goBin, args...)
		cmd.Dir = backendRoot
		cmd.Env = append(slices.Clone(baseEnv),
			"GOWORK="+workfile,
			"GOOS="+runtime.GOOS,
			"GOARCH="+runtime.GOARCH,
		)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("workspace or catalog verification failed (%s): %w", profile, err)
		}
	}
	return nil
}

func execPassthrough(dir, bin string, args, env []string) int {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
