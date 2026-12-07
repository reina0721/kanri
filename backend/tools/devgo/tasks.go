package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// CanonicalTasks returns the sorted list of tasks supported by `./tools/go --task <name>`,
// kept in strict 1:1 parity with backend/Makefile TARGETS.
func CanonicalTasks() []string {
	tasks := []string{
		"arch-static",
		"check",
		"coord-check",
		"dev-db-down",
		"dev-db-up",
		"doccheck",
		"gate-auto",
		"prepare",
		"race",
		"release",
		"release-amd64",
		"release-arm64",
		"release-audit",
		"release-host",
		"run",
		"surface-check",
		"test",
		"test-l1",
		"verify",
		"vet",
	}
	slices.Sort(tasks)
	return tasks
}

func runTask(roots checkoutRoots, envMap map[string]string, envSlice []string, target string) int {
	if target == "" || target == "default" {
		target = "release"
	}

	if target == "dev-db-up" || target == "dev-db-down" {
		return runComposeDevDB(roots.backendRoot, envSlice, target == "dev-db-up")
	}

	goBin, err := resolveGoBinary(roots, envMap["GO"])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	runGo := func(args ...string) int {
		return execPassthrough(roots.backendRoot, goBin, args, envSlice)
	}
	runPrepare := func() int {
		if err := prepareWorkspace(roots.backendRoot); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	runCheck := func() int {
		if code := runPrepare(); code != 0 {
			return code
		}
		if err := checkAllProfiles(roots.backendRoot, goBin, envSlice, "", "", ""); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	runVet := func() int {
		if code := runCheck(); code != 0 {
			return code
		}
		for _, args := range [][]string{
			{"-C", "kernel", "vet", "./..."},
			{"-C", "contracts", "vet", "./..."},
			{"vet", "./..."},
		} {
			if code := runGo(args...); code != 0 {
				return code
			}
		}
		return 0
	}

	switch target {
	case "prepare":
		return runPrepare()

	case "check":
		return runCheck()

	case "run":
		if code := runCheck(); code != 0 {
			return code
		}
		return runGo("run", "./cmd/server")

	case "test":
		if code := runCheck(); code != 0 {
			return code
		}
		for _, args := range [][]string{
			{"-C", "kernel", "test", "./..."},
			{"-C", "contracts", "test", "./..."},
			{"test", "./..."},
		} {
			if code := runGo(args...); code != 0 {
				return code
			}
		}
		return 0

	case "vet":
		return runVet()

	case "race":
		if strings.TrimSpace(envMap["KANRI_TEST_MONGODB_URI"]) == "" {
			fmt.Fprintln(os.Stderr, "Set KANRI_TEST_MONGODB_URI to a dedicated writable replica set for the race suite.")
			return 1
		}
		if code := runCheck(); code != 0 {
			return code
		}
		raceEnv := withEnvOverrides(envMap, map[string]*string{
			"CGO_ENABLED": strPtr("1"),
		})
		return execPassthrough(roots.backendRoot, goBin, []string{"run", "./tools/testgate", "-race"}, raceEnv)

	case "verify":
		if code := runVet(); code != 0 {
			return code
		}
		return runGo("run", "./tools/testgate")

	case "arch-static":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/testgate", "-tier=l1", "-pkgs=./tests/arch")

	case "gate-auto":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/testgate", "-tier=auto")

	case "coord-check":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/taskcoord", "check")

	case "surface-check":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/surfacecheck", "check")

	case "test-l1":
		if code := runPrepare(); code != 0 {
			return code
		}
		for _, args := range [][]string{
			{"-C", "kernel", "test", "-count=1", "./..."},
			{"-C", "contracts", "test", "-count=1", "./..."},
			{"run", "./tools/testgate", "-tier=l1", "-pkgs=./tests/arch"},
		} {
			if code := runGo(args...); code != 0 {
				return code
			}
		}
		return 0

	case "doccheck":
		if code := runPrepare(); code != 0 {
			return code
		}
		seedDoccheckCacheFromMain(roots)
		nodeBin, err := exec.LookPath("node")
		if err != nil {
			fmt.Fprintln(os.Stderr, "Node.js 20+ ('node') is required to run doccheck.")
			return 1
		}
		if code := execPassthrough(roots.backendRoot, nodeBin, []string{"--test", "tools/doccheck/check.test.mjs", "tools/doccheck/governance.test.mjs"}, envSlice); code != 0 {
			return code
		}
		if code := execPassthrough(roots.backendRoot, nodeBin, []string{"tools/doccheck/check.mjs"}, envSlice); code != 0 {
			return code
		}
		if _, err := os.Stat(filepath.Join(roots.backendRoot, "tools", "capradar", "main.go")); err == nil {
			return runGo("run", "./tools/capradar", "check")
		}
		return 0

	case "release":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/localrelease", "-target", "all")

	case "release-host":
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/localrelease", "-target", "host")

	case "release-audit":
		if code := runPrepare(); code != 0 {
			return code
		}
		if code := runGo("run", "./tools/localrelease", "-target", "all"); code != 0 {
			return code
		}
		return runGo("run", "./tools/localrelease", "-target", "all", "-audit")

	case "release-amd64", "release-arm64":
		arch := strings.TrimPrefix(target, "release-")
		if code := runPrepare(); code != 0 {
			return code
		}
		return runGo("run", "./tools/localrelease", "-target", arch)

	default:
		fmt.Fprintf(os.Stderr, "unknown task %q (supported: %s)\n", target, strings.Join(CanonicalTasks(), ", "))
		return 2
	}
}

func seedDoccheckCacheFromMain(roots checkoutRoots) {
	if roots.mainBackendRoot == "" || roots.mainBackendRoot == roots.backendRoot {
		return
	}
	lockBytes, err := os.ReadFile(filepath.Join(roots.backendRoot, "tools", "doccheck", "package-lock.json"))
	if err != nil {
		return
	}
	sum := sha256.Sum256(lockBytes)
	ver := hex.EncodeToString(sum[:])

	dst := filepath.Join(roots.backendRoot, ".cache", "tools", "doccheck", ver)
	if _, err := os.Stat(dst); err == nil {
		return
	}
	src := filepath.Join(roots.mainBackendRoot, ".cache", "tools", "doccheck", ver)
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return
	}
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return
	}
	stage, err := os.MkdirTemp(parent, "seed-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(stage)
	if err := copyDirTree(src, stage); err != nil {
		return
	}
	if err := os.Rename(stage, dst); err != nil {
		// If another concurrent process seeded dst first, dependencies.mjs falls back safely.
		return
	}
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm()|0600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func resolveComposeCommand() (string, []string, error) {
	for _, engine := range []string{"docker", "podman"} {
		bin, err := exec.LookPath(engine)
		if err != nil {
			continue
		}
		if exec.Command(bin, "compose", "version").Run() == nil {
			return bin, []string{"compose"}, nil
		}
	}
	if bin, err := exec.LookPath("docker-compose"); err == nil {
		return bin, nil, nil
	}
	return "", nil, errors.New("container compose runtime not found: install Docker Compose ('docker compose') or Podman Compose ('podman compose')")
}

func runComposeDevDB(backendRoot string, envSlice []string, up bool) int {
	composeFile := filepath.Join(backendRoot, "compose.dev.yaml")
	if _, err := os.Stat(composeFile); err != nil {
		fmt.Fprintf(os.Stderr, "missing %s: %v\n", composeFile, err)
		return 1
	}
	bin, prefix, err := resolveComposeCommand()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	args := slices.Clone(prefix)
	args = append(args, "-f", "compose.dev.yaml")
	if up {
		if err := os.MkdirAll(filepath.Join(backendRoot, ".cache", "dev-mongo"), 0755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		args = append(args, "up", "-d", "--wait")
	} else {
		args = append(args, "down", "-v")
	}
	code := execPassthrough(backendRoot, bin, args, envSlice)
	if code == 0 && up {
		fmt.Println("MongoDB 8.0 replica set ready: KANRI_TEST_MONGODB_URI=mongodb://127.0.0.1:27017/?replicaSet=kanri-test")
	}
	return code
}

func runRecoveryDrill(roots checkoutRoots, envMap map[string]string, rawArgs []string) int {
	var policyFile, mongod, dbToolsDir, maintenanceExe, runnerTimeout string
	for i := 0; i < len(rawArgs); i++ {
		arg := rawArgs[i]
		key, val, hasEq := strings.Cut(arg, "=")
		nextVal := func() (string, error) {
			if hasEq {
				return val, nil
			}
			if i+1 >= len(rawArgs) {
				return "", fmt.Errorf("missing value for %s", arg)
			}
			i++
			return rawArgs[i], nil
		}
		normKey := strings.ToLower(strings.TrimLeft(key, "-"))
		switch normKey {
		case "policy-file":
			v, err := nextVal()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			policyFile = v
		case "mongod":
			v, err := nextVal()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			mongod = v
		case "database-tools-dir":
			v, err := nextVal()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			dbToolsDir = v
		case "maintenance-exe":
			v, err := nextVal()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			maintenanceExe = v
		case "runner-timeout":
			v, err := nextVal()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			runnerTimeout = v
		default:
			fmt.Fprintf(os.Stderr, "unknown drill flag %q\n", arg)
			return 2
		}
	}

	required := []struct {
		flag string
		val  string
	}{
		{"-policy-file", policyFile},
		{"-mongod", mongod},
		{"-database-tools-dir", dbToolsDir},
		{"-maintenance-exe", maintenanceExe},
	}
	for _, r := range required {
		if strings.TrimSpace(r.val) == "" {
			fmt.Fprintf(os.Stderr, "missing required recovery drill flag %s\n", r.flag)
			return 2
		}
	}

	resolveExisting := func(label, p string) (string, error) {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", label, err)
		}
		if _, err := os.Stat(abs); err != nil {
			return "", fmt.Errorf("resolve %s (%s): %w", label, abs, err)
		}
		return abs, nil
	}

	policyAbs, err := resolveExisting("-policy-file", policyFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	mongodAbs, err := resolveExisting("-mongod", mongod)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	toolsAbs, err := resolveExisting("-database-tools-dir", dbToolsDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	maintAbs, err := resolveExisting("-maintenance-exe", maintenanceExe)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	goBin, err := resolveGoBinary(roots, envMap["GO"])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := prepareWorkspace(roots.backendRoot); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	testArgs := []string{"-C", "tools/recoverydrill", "test", "-tags", "recoverydrill", "-count=1", "-v"}
	if strings.TrimSpace(runnerTimeout) != "" {
		testArgs = append(testArgs, "-timeout="+strings.TrimSpace(runnerTimeout))
	}
	testArgs = append(testArgs, ".", "-args",
		"-drill-config", policyAbs,
		"-drill-tools", toolsAbs,
		"-drill-maintenance", maintAbs,
	)

	drillEnv := withEnvOverrides(envMap, map[string]*string{
		"KANRI_TEST_MONGOD_EXE": strPtr(mongodAbs),
	})
	code := execPassthrough(roots.backendRoot, goBin, testArgs, drillEnv)
	if code != 0 {
		fmt.Fprintln(os.Stderr, "Isolated recovery exercise failed. See RECOVERY_EVIDENCE.")
	}
	return code
}
