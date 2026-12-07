package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStripFastFlag(t *testing.T) {
	for _, flag := range []string{"--fast", "-fast", "-Fast"} {
		fast, rest := stripFastFlag([]string{flag, "test", "./..."})
		if !fast || !slices.Equal(rest, []string{"test", "./..."}) {
			t.Fatalf("stripFastFlag(%q) = (%v, %v)", flag, fast, rest)
		}
	}
	fast, rest := stripFastFlag([]string{"test", "--fast"})
	if fast || !slices.Equal(rest, []string{"test", "--fast"}) {
		t.Fatalf("unexpected strip on non-leading flag: (%v, %v)", fast, rest)
	}
}

func TestNeedsCatalogCheckAndBuildTags(t *testing.T) {
	root := filepath.Join(t.TempDir(), "backend")
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"test", "./..."}, true},
		{[]string{"build", "./cmd/server"}, true},
		{[]string{"run", "./cmd/server"}, true},
		{[]string{"vet", "./..."}, true},
		{[]string{"install", "./cmd/server"}, true},
		{[]string{"-C", ".", "test", "./..."}, true},
		{[]string{"-C=.", "vet", "./..."}, true},
		{[]string{"-C", "kernel", "test", "./..."}, false},
		{[]string{"-C=contracts", "vet", "./..."}, false},
		{[]string{"run", "./tools/extcatalog", "generate", "-profile", "serverfull"}, false},
		{[]string{"env"}, false},
		{[]string{"list", "./..."}, false},
	}
	for _, tc := range cases {
		if got := needsCatalogCheck(root, tc.args); got != tc.want {
			t.Errorf("needsCatalogCheck(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}

	if got := extractBuildTags([]string{"test", "-tags", "recoverydrill", "./..."}); got != "recoverydrill" {
		t.Fatalf("extractBuildTags space = %q", got)
	}
	if got := extractBuildTags([]string{"test", "-tags=integration,audit", "./..."}); got != "integration,audit" {
		t.Fatalf("extractBuildTags eq = %q", got)
	}
}

func TestAdaptExtcatalogInvocation(t *testing.T) {
	baseMap := map[string]string{
		"GOOS":   "linux",
		"GOARCH": "arm64",
		"GOWORK": "/tmp/go.work",
	}
	baseSlice := mapToEnvSlice(baseMap)

	args, env := adaptExtcatalogInvocation([]string{"run", "./tools/extcatalog", "check", "-profile", "serverfull"}, baseMap, baseSlice)
	wantArgs := []string{"run", "./tools/extcatalog", "check", "-profile", "serverfull", "-goos", "linux", "-goarch", "arm64"}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("adaptExtcatalogInvocation args = %v, want %v", args, wantArgs)
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "GOOS=") || strings.HasPrefix(kv, "GOARCH=") {
			t.Fatalf("expected GOOS/GOARCH cleared from host tool env, got %q", kv)
		}
	}

	tplArgs, _ := adaptExtcatalogInvocation([]string{"run", "./tools/extcatalog", "template"}, baseMap, baseSlice)
	if slices.Contains(tplArgs, "-goos") || slices.Contains(tplArgs, "-goarch") {
		t.Fatalf("template subcommand must not receive -goos/-goarch: %v", tplArgs)
	}
}

func TestParseEnvFile(t *testing.T) {
	raw := "# comment\nGOCACHE=${KANRI_GO_CACHE}/build\nGOENV=off\n"
	got, err := parseEnvFile(raw, "/repo/backend/.cache")
	if err != nil {
		t.Fatal(err)
	}
	if got["GOCACHE"] != "/repo/backend/.cache/build" || got["GOENV"] != "off" {
		t.Fatalf("unexpected parsed env: %v", got)
	}
	if _, err := parseEnvFile("BROKEN_LINE_WITHOUT_EQUALS", "/tmp"); err == nil {
		t.Fatal("expected error for malformed env line")
	}
}

func TestWorkspaceTemplateMatchesWorkspaceTool(t *testing.T) {
	wsMain, err := os.ReadFile(filepath.Join("..", "workspace", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wsMain), "`"+workspaceTemplate+"`") {
		t.Fatal("devgo workspaceTemplate drifted from tools/workspace/main.go")
	}
}

func TestResolveGoBinarySkipsWrapperShimOnPath(t *testing.T) {
	roots, err := resolveRoots()
	if err != nil {
		t.Fatal(err)
	}
	realGo, err := resolveGoBinary(roots, "")
	if err != nil {
		t.Fatal(err)
	}

	toolsDir := filepath.Join(roots.backendRoot, "tools")
	realDir := filepath.Dir(realGo)
	t.Setenv("PATH", toolsDir+string(os.PathListSeparator)+realDir)

	got, err := resolveGoBinary(roots, "")
	if err != nil {
		t.Fatalf("resolveGoBinary failed when tools/ is on PATH: %v", err)
	}
	shim := filepath.Join(toolsDir, "go")
	if filepath.Clean(got) == filepath.Clean(shim) {
		t.Fatalf("resolveGoBinary returned wrapper shim %q instead of real Go toolchain", got)
	}
}

func TestMakefileTargetsParity(t *testing.T) {
	makefileBytes, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	var makeTargets []string
	for line := range strings.SplitSeq(strings.ReplaceAll(string(makefileBytes), "\r\n", "\n"), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "TARGETS :="); ok {
			makeTargets = strings.Fields(rest)
			break
		}
	}
	slices.Sort(makeTargets)
	want := CanonicalTasks()
	if !slices.Equal(makeTargets, want) {
		t.Fatalf("Makefile TARGETS = %v, CanonicalTasks = %v", makeTargets, want)
	}
}
