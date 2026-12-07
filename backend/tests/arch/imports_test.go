package arch_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

const product = "github.com/reina0721/kanri/backend"

func goOutput(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = root
	cmd.Env = testcheckout.BuildEnv()
	output, err := cmd.Output()
	if err != nil {
		if failed, ok := err.(*exec.ExitError); ok {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, failed.Stderr)
		}
		t.Fatalf("go %s: %v", strings.Join(args, " "), err)
	}
	return output
}

func projectRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func standardPackages(t *testing.T, root string) map[string]bool {
	t.Helper()
	standard := make(map[string]bool)
	for _, name := range strings.Fields(string(goOutput(t, root, "list", "std"))) {
		standard[name] = true
	}
	return standard
}

// Paths refer to package owners, including when a file uses an import alias or a build constraint.
func leaf(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) < 3 || parts[0] != "extensions" {
		return ""
	}
	switch parts[1] {
	case "system", "platform", "integrations":
		return strings.Join(parts[:3], "/")
	case "domains":
		if len(parts) >= 4 {
			return strings.Join(parts[:4], "/")
		}
	}
	return ""
}

func under(name, dir string) bool {
	return name == dir || strings.HasPrefix(name, dir+"/")
}

func architectureDiagnostic(location, symbol, repair string) string {
	return fmt.Sprintf("%s: %s: %s\n  template: backend/extensions/domains/site/probes/extension.go; from backend: go run ./tools/extcatalog generate -profile serverfull && go run ./tools/extcatalog check -profile serverfull", location, symbol, repair)
}

func retiredDependency(name string) bool {
	return under(name, "go.uber.org/fx") || under(name, "go.uber.org/dig") ||
		under(name, product+"/internal") || under(name, product+"/extensions/system/legacy") ||
		under(name, product+"/extensions/internal/deployment")
}

func domainHandRolledWheel(dep string) bool {
	return dep == "container/list" || dep == "container/ring" || under(dep, "golang.org/x/sync/singleflight")
}

// Returns an actionable destination to include in the diagnostic.
func importViolation(file, dep string, standard map[string]bool) string {
	local := strings.TrimPrefix(dep, product+"/")
	if under(file, "extensions/domains") && domainHandRolledWheel(dep) {
		return "reuse bounded TTL/coalescing capabilities from contracts/infra/hotcache instead of hand-rolling eviction lists or singleflight in domain leaves"
	}
	if pkg := path.Dir(file); !strings.HasSuffix(file, "_test.go") && (leaf(pkg) != "" || under(pkg, "contracts") || under(pkg, "kernel") || under(pkg, "extensions/internal/dbconn")) && vendorSDK(dep) && !ownsSDK(pkg, dep) {
		return "keep " + dep + " in its private storage or provider implementation and inject a narrow operation"
	}
	switch {
	case retiredDependency(dep):
		return "declare the capability or contribution at the owning extension and bind it through the generated profile"
	case under(file, "kernel"):
		if (!standard[dep] && !under(local, "kernel")) || under(dep, "net/http") {
			return "keep execution primitives in backend/kernel; place HTTP or driver adapters under backend/extensions/system"
		}
	case under(file, "contracts"):
		if !standard[dep] && !under(local, "kernel") && !under(local, "contracts") {
			return "use a public kernel type in backend/contracts; place the concrete implementation under backend/extensions"
		}
	case under(file, "cmd/server") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/serverfull" {
			return "select backend/extensions/catalog/serverfull in backend/cmd/server; put resource setup in the owning extension"
		}
	case under(file, "cmd/data-maintenance") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/datamaintain" {
			return "select backend/extensions/catalog/datamaintain in backend/cmd/data-maintenance; keep database operations in the owning extension"
		}
	case under(file, "cmd/video-index-worker") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/videoindexworker" {
			return "select backend/extensions/catalog/videoindexworker in backend/cmd/video-index-worker"
		}
	case under(file, "cmd/video-index-ops") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/videoindexops" {
			return "select backend/extensions/catalog/videoindexops in backend/cmd/video-index-ops"
		}
	case under(file, "cmd/mail-delivery-ops") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/maildeliveryops" {
			return "select backend/extensions/catalog/maildeliveryops in backend/cmd/mail-delivery-ops"
		}
	case under(file, "cmd/system-updater") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/systemupdater" {
			return "select backend/extensions/catalog/systemupdater in backend/cmd/system-updater"
		}
	case under(file, "cmd/media-worker") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/mediaworker" {
			return "select backend/extensions/catalog/mediaworker in backend/cmd/media-worker"
		}
	case under(file, "cmd/realtime-gateway") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/realtimegateway" {
			return "select backend/extensions/catalog/realtimegateway in backend/cmd/realtime-gateway"
		}
	case under(file, "cmd/async-worker") && !strings.HasSuffix(file, "_test.go"):
		if !standard[dep] && local != "extensions/catalog/asyncworker" {
			return "select backend/extensions/catalog/asyncworker in backend/cmd/async-worker"
		}
	case under(file, "extensions/assemble"):
		if !standard[dep] && !under(local, "contracts") && !under(local, "kernel") && !under(local, "extensions/assemble") {
			return "keep backend/extensions/assemble independent of product leaves; bind the provider under backend/extensions/catalog/<profile>"
		}
	}
	from, to := leaf(filepath.ToSlash(filepath.Dir(file))), leaf(local)
	if from != "" && to != "" && from != to {
		return "declare a consumer-owned port in backend/" + from + " and bind providers in backend/extensions/catalog/<profile>/catalog_gen.go"
	}
	if to != "" && from == "" {
		if inCatalogPackage(file) {
			return ""
		}
		return "register the leaf in backend/extensions/catalog/<profile>/profile.json and run tools/extcatalog generate -profile <profile>"
	}
	if from != "" && strings.Contains(file, "/internal/") && local == "kernel/bind" {
		return "inject an explicit Go port from backend/" + from + "/extension.go; retain assembly views only while binding"
	}
	return ""
}

func inCatalogPackage(file string) bool {
	dir := path.Dir(file)
	return emittedFixtureFile.MatchString(path.Base(file)) && path.Dir(dir) == "extensions/catalog"
}

func auditSource(file string, data []byte, standard map[string]bool) ([]string, error) {
	fset := token.NewFileSet()
	syntax, err := parser.ParseFile(fset, file, data, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var diagnostics []string
	note := func(pos token.Pos, symbol, next string) {
		diagnostics = append(diagnostics, architectureDiagnostic(fset.Position(pos).String(), symbol, next))
	}
	generatedCatalog := inCatalogPackage(file) && path.Base(path.Dir(file)) == syntax.Name.Name && ast.IsGenerated(syntax)
	if inCatalogPackage(file) && !generatedCatalog {
		note(syntax.Package, syntax.Name.Name, "regenerate the binding in backend/extensions/catalog/<profile> using tools/extcatalog generate -profile <profile>")
	}
	top, _, _ := strings.Cut(file, "/")
	switch top {
	case "kernel", "contracts", "extensions", "cmd", "tools", "tests":
	default:
		note(syntax.Package, top, "place implementation with its owner in backend/extensions/<partition>/<owner>/internal; keep shared execution primitives in backend/kernel")
	}
	if top == "kernel" && !strings.HasSuffix(file, "_test.go") {
		for _, decl := range syntax.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typ := spec.(*ast.TypeSpec)
				st, ok := typ.Type.(*ast.StructType)
				if !ok || !typ.Name.IsExported() {
					continue
				}
				for _, field := range st.Fields.List {
					for _, id := range field.Names {
						switch strings.ToLower(id.Name) {
						case "userid", "uid", "uuid", "videoid", "password", "passwordhash", "email", "roleid", "accesstoken", "cookie", "mongouri":
							note(id.Pos(), typ.Name.Name+"."+id.Name, "move the product field into its leaf API; carry only immutable execution identity in backend/kernel/operation")
						}
					}
				}
			}
		}
	}
	if under(file, "extensions/system/legacy") || under(file, "extensions") && !under(file, "extensions/assemble") && !under(file, "extensions/catalog") && !under(file, "extensions/internal/dbconn") && leaf(path.Dir(file)) == "" {
		note(syntax.Package, path.Dir(file), "keep each product source in the owning extension, beside its extension.json")
	}
	var firstAPI string
	for _, imp := range syntax.Imports {
		dep, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, err
		}
		local := strings.TrimPrefix(dep, product+"/")
		if target := leaf(local); target != "" && under(local, target+"/api") && !generatedCatalog {
			if firstAPI == "" {
				firstAPI = target
			} else if target != firstAPI {
				note(imp.Pos(), dep, "only the generated profile may combine public APIs from "+firstAPI+" and "+target+"; declare the narrow consumer port locally and run tools/extcatalog generate -profile <profile> for backend/extensions/catalog/<profile>")
			}
		}
		if next := importViolation(file, dep, standard); next != "" {
			note(imp.Pos(), dep, next)
		}
	}
	owner := leaf(filepath.ToSlash(filepath.Dir(file)))
	if owner == "" || strings.HasSuffix(file, "_test.go") {
		return diagnostics, nil
	}
	auditDeclarations(syntax, note)
	for _, decl := range syntax.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name.Name == "init" {
				note(d.Pos(), "init", "register explicitly in backend/"+owner+"/extension.go and select its unit in backend/extensions/catalog/<profile>/profile.json")
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				value := spec.(*ast.ValueSpec)
				if _, isMap := value.Type.(*ast.MapType); isMap {
					note(value.Pos(), value.Names[0].Name, "keep mutable registries on instances constructed by backend/"+owner+"/extension.go")
				}
				for _, expr := range value.Values {
					if lit, ok := expr.(*ast.CompositeLit); ok {
						if _, ok := lit.Type.(*ast.MapType); ok {
							note(expr.Pos(), value.Names[0].Name, "keep mutable registries on instances constructed by backend/"+owner+"/extension.go")
						}
					}
					if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) > 0 {
						if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "make" {
							if _, isMap := call.Args[0].(*ast.MapType); isMap {
								note(expr.Pos(), value.Names[0].Name, "construct the mutable registry on the owning instance in backend/"+owner+"/extension.go")
							}
						}
					}
				}
			}
		}
	}
	return diagnostics, nil
}

func loadDomainWheelBaseline(t *testing.T, root string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "tests/arch/testdata/domain_wheel_baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []string
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]bool, len(entries))
	for _, e := range entries {
		out[e] = true
	}
	return out
}

func TestSourceBoundaries(t *testing.T) {
	root := projectRoot(t)
	standard := standardPackages(t, root)
	wheelBaseline := loadDomainWheelBaseline(t, root)
	seenWheelBaseline := map[string]bool{}
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".cache", "dist", ".git", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if inCatalogPackage(rel) {
			// The generator reads the profile and its declarations and compares the
			// expected output with the file's bytes. A marker alone proves nothing.
			goOutput(t, root, "run", "./tools/extcatalog", "check", "-profile", path.Base(path.Dir(rel)))
		}
		owner := leaf(path.Dir(rel))
		if owner != "" {
			if _, err := os.Stat(filepath.Join(root, owner, "extension.json")); err != nil {
				t.Error(architectureDiagnostic(rel+":1", owner, "create the owning extension.json beside extension.go"))
			}
		}
		problems, err := auditSource(rel, data, standard)
		if err != nil {
			return err
		}
		for _, problem := range problems {
			matchedBaseline := false
			for _, dep := range []string{"container/list", "container/ring", "golang.org/x/sync/singleflight"} {
				key := rel + ":" + dep
				if wheelBaseline[key] && strings.Contains(problem, ": "+dep+": ") {
					seenWheelBaseline[key] = true
					matchedBaseline = true
					break
				}
			}
			if !matchedBaseline {
				t.Error(problem)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range wheelBaseline {
		if !seenWheelBaseline[key] {
			t.Errorf("stale domain_wheel_baseline.json entry %q: violation was retired; remove it from tests/arch/testdata/domain_wheel_baseline.json", key)
		}
	}
}

func TestForbiddenSourceExamples(t *testing.T) {
	standard := map[string]bool{"net/http": true}
	examples := []struct{ file, source, hint string }{
		{"kernel/host/plan_linux_test.go", "conditional_test.go", "backend/extensions/system"},
		{"extensions/domains/site/sample/internal/use.go", "foreign.go", "consumer-owned port"},
		{"extensions/assemble/all_test.go", "fake_gen_test.go", "extensions/catalog"},
		{"extensions/domains/site/sample/register.go", "implicit.go", "profile.json"},
		{"cmd/server/registry_test.go", "retired.go", "generated profile"},
		{"cmd/system-updater/main.go", "foreign.go", "extensions/catalog/systemupdater"},
		{"internal/service/registry.go", "retired.go", "place implementation with its owner"},
		{"extensions/common/repository/repository.go", "retired.go", "owning extension"},
		{"kernel/host/state.go", "domain_state.go", "immutable execution identity"},
		{"extensions/domains/site/sample/state.go", "registry.go", "mutable registry"},
	}
	for _, example := range examples {
		data, err := os.ReadFile(filepath.Join("testdata/violations", example.source))
		if err != nil {
			t.Fatal(err)
		}
		problems, err := auditSource(example.file, data, standard)
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(problems)
		if len(problems) == 0 || !strings.Contains(strings.Join(problems, " "), example.hint) {
			t.Errorf("%s: expected actionable rejection, got %v", example.file, problems)
		}
	}
}

func TestFinalRetirement(t *testing.T) {
	root := projectRoot(t)
	for _, rel := range []string{"internal", "extensions/system/legacy", "tests/arch/testdata/migration-imports.json", "tests/arch/testdata/legacy-owners.json"} {
		if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Error(architectureDiagnostic("backend/"+rel, "retired owner", "complete the move to the native leaf and remove its migration-only files"))
		}
	}
	for _, module := range strings.Fields(string(goOutput(t, root, "list", "-m", "-f", "{{.Path}}", "all"))) {
		if retiredDependency(module) {
			t.Error(architectureDiagnostic("backend/go.mod", module, "remove the retired assembler from the dependency graph"))
		}
	}
}
