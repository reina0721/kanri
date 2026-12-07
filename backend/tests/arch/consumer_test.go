package arch_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

func isolatedCommand(t *testing.T, dir string, name string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = testcheckout.RuntimeEnv()
	if name == "go" {
		cmd.Env = append(testcheckout.BuildEnv(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off")
	}
	return cmd
}

func standaloneModules(t *testing.T, dir, root string, modules ...string) {
	writeLocalConsumerModule(t, dir, root, "example.test/independent", modules...)
}

func writeLocalConsumerModule(t *testing.T, dir, root, modulePath string, modules ...string) {
	t.Helper()
	var productMod struct{ Require []archiveModule }
	if err := json.Unmarshal(goOutput(t, projectRoot(t), "mod", "edit", "-json"), &productMod); err != nil {
		t.Fatal(err)
	}
	var file strings.Builder
	fmt.Fprintf(&file, "module %s\n\ngo 1.27.4\n", modulePath)
	for _, module := range modules {
		name := product + "/" + module
		var version string
		for _, dep := range productMod.Require {
			if dep.Path == name {
				version = dep.Version
				break
			}
		}
		if version == "" {
			t.Fatalf("backend/go.mod has no explicit version for %s", name)
		}
		fmt.Fprintf(&file, "\nrequire %s %s\nreplace %s => %q\n", name, version, name, filepath.ToSlash(filepath.Join(root, module)))
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(file.String()), 0644); err != nil {
		t.Fatal(err)
	}
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func TestIndependentKernelCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping standalone kernel cold-build test in -short (L1) mode")
	}
	root, dir := projectRoot(t), t.TempDir()
	standaloneModules(t, dir, root, "kernel")
	source, err := os.ReadFile(filepath.Join(root, "tests/arch/testdata/kernel-only/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "main.go"), source, 0644); err != nil {
		t.Fatal(err)
	}
	list := func(args ...string) string {
		t.Helper()
		out, err := isolatedCommand(t, dir, "go", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	modules := list("list", "-m", "-f", "{{.Path}}", "all")
	if strings.TrimSpace(modules) != "example.test/independent\n"+product+"/kernel" {
		t.Fatalf("standalone module graph: %s", modules)
	}
	deps := strings.Fields(list("list", "-deps", "-test", "."))
	for _, dep := range deps {
		if dep == "net/http" || strings.HasPrefix(dep, product) && !under(dep, product+"/kernel") {
			t.Fatalf("kernel-only executable imports %s", dep)
		}
	}
	exe := filepath.Join(dir, exeName("checksum"))
	list("build", "-mod=readonly", "-o", exe, ".")
	const input = "archive fixture"
	want := sha256.Sum256([]byte(input))
	for _, tc := range []struct {
		value   string
		success bool
	}{{input, true}, {"damaged", false}} {
		cmd := isolatedCommand(t, dir, exe, tc.value, hex.EncodeToString(want[:]))
		out, err := cmd.Output()
		var exit *exec.ExitError
		if tc.success && err != nil || !tc.success && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			t.Fatalf("success=%t exit=%v; report=%s", tc.success, err, out)
		}
		var report struct {
			Ready, Released        bool
			Owner, Digest, Failure string
		}
		if err = json.Unmarshal(out, &report); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256([]byte(tc.value))
		if !report.Ready || !report.Released || report.Owner != "archive" || report.Digest != hex.EncodeToString(digest[:]) || (report.Failure == "") != tc.success {
			t.Fatalf("invalid task result: %+v", report)
		}
		t.Logf("standalone kernel: ready=%t owner=%s valid=%t released=%t deps=%d", report.Ready, report.Owner, tc.success, report.Released, len(deps))
	}
}
