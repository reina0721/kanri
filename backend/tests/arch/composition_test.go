package arch_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

// This committed P2 profile is a separately recomputed validation/UID fixture.
// It is intentionally imported by positive tests and is not a site catalog.
const validationCatalog = "tests/compat/testdata/validationfixture/extensions/catalog/ports"

var emittedFixtureFile = regexp.MustCompile(`^catalog(_[0-9a-f]{16})?_gen\.go$`)

func fixtureDir(dir string) bool { return strings.Contains("/"+dir+"/", "/testdata/") }

type fixtureReference struct {
	file string
	line int
	to   string
}

type fixtureScanner struct {
	tree  fs.FS
	cache map[string][]fixtureReference
}

func (s *fixtureScanner) imports(dir string) ([]fixtureReference, error) {
	if cached, ok := s.cache[dir]; ok {
		return cached, nil
	}
	entries, err := fs.ReadDir(s.tree, dir)
	if err != nil {
		return nil, err
	}
	var refs []fixtureReference
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || (!fixtureDir(dir) && strings.HasSuffix(entry.Name(), "_test.go")) {
			continue
		}
		if dir == validationCatalog && emittedFixtureFile.MatchString(entry.Name()) {
			continue
		}
		file := path.Join(dir, entry.Name())
		data, err := fs.ReadFile(s.tree, file)
		if err != nil {
			return nil, err
		}
		lines := token.NewFileSet()
		src, err := parser.ParseFile(lines, file, data, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return nil, err
		}
		if (fixtureDir(dir) || under(dir, "tests")) && (entry.Name() == "catalog_gen.go" || (ast.IsGenerated(src) && strings.Contains(string(data[:lines.Position(src.Package).Offset]), "extcatalog"))) {
			refs = append(refs, fixtureReference{file, lines.Position(src.Package).Line, "<unverified catalog>"})
		}
		for _, imp := range src.Imports {
			name, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, err
			}
			if retiredDependency(name) {
				refs = append(refs, fixtureReference{file, lines.Position(imp.Pos()).Line, "<retired> " + name})
			} else if local, ok := strings.CutPrefix(name, product+"/"); ok {
				refs = append(refs, fixtureReference{file, lines.Position(imp.Pos()).Line, local})
			}
		}
	}
	s.cache[dir] = refs
	return refs, nil
}

// A neutral positive fixture may adapt one owner. Following ordinary helper
// packages prevents moving a second registrar behind an alias or wrapper.
// A generated profile is a boundary; its many selected owners are checked by
// extcatalog, never attributed to the fixture which starts that profile.
func (s *fixtureScanner) violations(start string) ([]string, error) {
	visited := map[string]bool{}
	owners := map[string]string{}
	var violations []string
	var walk func(string, []string) error
	walk = func(dir string, via []string) error {
		if visited[dir] || path.Dir(dir) == "extensions/catalog" {
			return nil
		}
		visited[dir] = true
		refs, err := s.imports(dir)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			destination := ref.to
			route := strings.Join(append(slices.Clone(via), fmt.Sprintf("%s:%d -> %s", ref.file, ref.line, destination)), " -> ")
			if strings.HasPrefix(destination, "<retired>") {
				violations = append(violations, route+": retire the old dependency and use the generated profile")
				continue
			}
			if destination == "<unverified catalog>" {
				violations = append(violations, route+": only verified generated catalogs may bind multiple owners")
				continue
			}
			if target := leaf(destination); target != "" && !fixtureDir(destination) {
				origin := leaf(dir)
				privateParent, _, private := strings.Cut(destination+"/", "/internal/")
				crossesPrivate := private && !under(dir, privateParent)
				crossesOwner := leaf(start) != "" && leaf(start) != target
				publicAdapter := destination == target || under(destination, target+"/api")
				if crossesPrivate || crossesOwner || (origin != target && (origin != "" || !publicAdapter)) {
					violations = append(violations, route+": foreign implementation belongs to "+target)
				}
				if start == validationCatalog {
					violations = append(violations, route+": only recomputed files may perform profile binding")
				}
				if _, ok := owners[target]; !ok {
					owners[target] = route
				}
				continue
			}
			if err := walk(destination, append(slices.Clone(via), dir)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(start, nil); err != nil {
		return nil, err
	}
	if len(owners) > 1 {
		var references []string
		for _, where := range owners {
			references = append(references, where)
		}
		slices.Sort(references)
		violations = append(violations, fmt.Sprintf("%s assembles %d owners; use the generated profile or inject the fixture's narrow inputs:\n%s", start, len(owners), strings.Join(references, "\n")))
	}
	return violations, nil
}

func TestPositiveFixtureBoundaries(t *testing.T) {
	root := projectRoot(t)
	// go list excludes unimported testdata from ./... but reports each fixture
	// reachable through positive tests, including its transitive dependencies.
	args := []string{"list", "-deps", "-test", "-f", "{{if .Module}}{{.Dir}}{{end}}", "./...", "./kernel/...", "./contracts/..."}
	dirs := goOutput(t, root, args...)
	for _, arch := range []string{"amd64", "arm64"} {
		if runtime.GOOS == "linux" && runtime.GOARCH == arch {
			continue
		}
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = root
		cmd.Env = append(testcheckout.BuildEnv(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
		extra, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("list positive linux/%s fixtures: %v\n%s", arch, err, extra)
		}
		dirs = append(dirs, extra...)
	}
	var positive []string
	for _, dir := range strings.Split(strings.TrimSpace(string(dirs)), "\n") {
		if dir = strings.TrimSpace(dir); dir == "" {
			continue
		}
		relative, err := filepath.Rel(root, dir)
		if err != nil {
			// Module cache packages on another Windows drive cannot be made relative to root;
			// they live outside the repository and are not local fixture directories.
			continue
		}
		name := filepath.ToSlash(relative)
		if !under(name, ".cache") && !under(name, "..") && fixtureDir(name) {
			positive = append(positive, name)
		}
	}
	slices.Sort(positive)
	positive = slices.Compact(positive)
	if len(positive) == 0 {
		t.Fatal("Go reported no imported positive test fixtures")
	}
	if slices.Contains(positive, validationCatalog) {
		goOutput(t, root, "run", "./tools/extcatalog", "check", "-root", ".", "-extensions", "tests/compat/testdata/validationfixture/extensions", "-profile", "ports", "-reverse")
	}
	scanner := fixtureScanner{tree: os.DirFS(root), cache: map[string][]fixtureReference{}}
	for _, dir := range positive {
		problems, err := scanner.violations(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range problems {
			t.Error(architectureDiagnostic(dir, "fixture composition", problem))
		}
	}
}

func TestPositiveFixtureRejectsHiddenComposition(t *testing.T) {
	const fixture = "tests/compat/testdata/example"
	const alpha = "extensions/domains/identity/alpha"
	const beta = "extensions/domains/identity/beta"
	caseFile := func(src string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(src)} }
	quote := func(p string) string { return strconv.Quote(product + "/" + p) }
	for _, tc := range []struct{ name, path, src, want string }{
		{"single", "adapter.go", "package sample\nimport chosen " + quote(alpha), ""},
		{"privates", "adapter.go", "package sample\nimport . " + quote(beta+"/internal/store"), "foreign implementation"},
		{"private within public tree", "adapter.go", "package sample\nimport hidden " + quote(beta+"/api/sub/internal/store"), "foreign implementation"},
		{"through forged helper", "adapter.go", "package sample\nimport chosen " + quote("tests/support/forged"), "<unverified catalog>"},
		{"through helpers", "arbitrary_name.go", "package sample\nimport a " + quote("tests/support/a") + "\nimport _ " + quote("tests/support/b"), "assembles 2 owners"},
		{"legacy through positive fixture", "registry_test.go", "package sample\nimport old \"go.uber.org/fx\"", "<retired> go.uber.org/fx"},
		{"renamed generated", "anything.go", "// Code generated by extcatalog. DO NOT EDIT.\npackage sample\nimport . " + quote(alpha), "<unverified catalog>"},
		{"fake catalog", "catalog_gen.go", "package sample\nimport . " + quote(alpha), "<unverified catalog>"},
		{"real product launcher", "entry.go", "package sample\nimport site " + quote("extensions/catalog/serverfull"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := fstest.MapFS{
				path.Join(fixture, tc.path):    caseFile(tc.src),
				"tests/support/forged/mock.go": caseFile("// Code generated by extcatalog. DO NOT EDIT.\npackage forged\nimport alias " + quote(alpha)),
				"tests/support/a/first.go":     caseFile("package a\nimport alias " + quote(alpha)),
				"tests/support/b/second.go":    caseFile("package b\nimport . " + quote(beta)),
			}
			scanner := fixtureScanner{tree: files, cache: map[string][]fixtureReference{}}
			errors, err := scanner.violations(fixture)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.Join(errors, "\n")
			if tc.want == "" && len(errors) > 0 || tc.want != "" && !strings.Contains(text, tc.want) {
				t.Fatalf("diagnostics %q, want %q", text, tc.want)
			}
		})
	}
}
