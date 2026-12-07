package arch_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

// Read ownership from the actual unit declarations. The guard must also work
// when a distribution adds a new leaf or drops the final unit of an old one.
func selectedLeaves(t *testing.T, root, profile string) map[string]bool {
	t.Helper()
	var choice struct{ Selected []string }
	read := func(file string, dest any) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, dest); err != nil {
			t.Fatal(err)
		}
	}
	read(filepath.Join(root, "extensions/catalog", profile, "profile.json"), &choice)
	owners := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "extensions"), func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.Name() != "extension.json" {
			return nil
		}
		dir, err := filepath.Rel(root, filepath.Dir(file))
		if err != nil {
			return err
		}
		var manifest struct{ Units []struct{ ID string } }
		read(file, &manifest)
		for _, unit := range manifest.Units {
			if slices.Contains(choice.Selected, unit.ID) {
				owners[filepath.ToSlash(dir)] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return owners
}

func TestFinalProductBuildClosures(t *testing.T) {
	root := projectRoot(t)
	targets := []string{"linux/amd64", "linux/arm64"}
	host := runtime.GOOS + "/" + runtime.GOARCH
	if !slices.Contains(targets, host) {
		targets = append(targets, host)
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			osName, arch, _ := strings.Cut(target, "/")
			env := append(testcheckout.BuildEnv(), "GOOS="+osName, "GOARCH="+arch, "CGO_ENABLED=0")
			for _, module := range []string{"kernel", "contracts"} {
				cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "-json=ImportPath,Standard", "./...")
				cmd.Dir, cmd.Env = filepath.Join(root, module), env
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("go list -deps -test %s %s: %v", module, target, err)
				}
				var closure []string
				d := json.NewDecoder(bytes.NewReader(out))
				hasTest := false
				for d.More() {
					var p listedPackage
					if err := d.Decode(&p); err != nil {
						t.Fatal(err)
					}
					pkg := strings.Fields(p.ImportPath)[0]
					if p.Standard {
						continue
					}
					if !under(pkg, product+"/kernel") && !(module == "contracts" && under(pkg, product+"/contracts")) {
						t.Error(architectureDiagnostic("backend/"+module, pkg, "remove the concrete dependency from the module test closure on "+target))
					}
					if strings.HasSuffix(pkg, ".test") {
						hasTest = true
					}
					closure = append(closure, p.ImportPath)
				}
				if !hasTest {
					t.Fatalf("%s %s test binary absent from dependency graph", module, target)
				}
				writeMatrixEvidence(t, "closure-"+osName+"-"+arch+"-"+module, closure)
			}
			for _, release := range []struct{ profile, entry string }{
				{"minimal", "./extensions/catalog/minimal"},
				{"serverfull", "./cmd/server"},
				{"datamaintain", "./cmd/data-maintenance"},
				{"systemupdater", "./cmd/system-updater"},
				{"realtimegateway", "./cmd/realtime-gateway"},
				{"asyncworker", "./cmd/async-worker"},
			} {
				profile, entry := release.profile, release.entry
				cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", entry)
				cmd.Dir = root
				cmd.Env = env
				data, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %s: %v\n%s", target, entry, err, data)
				}
				want := selectedLeaves(t, root, profile)
				seen := map[string]bool{}
				deps := strings.Fields(string(data))
				for _, dep := range deps {
					local, productPkg := strings.CutPrefix(dep, product+"/")
					owner := leaf(local)
					if retiredDependency(dep) || owner != "" && !want[owner] || profile == "minimal" && !productPkg {
						t.Error(architectureDiagnostic(entry, dep, "remove unselected dependency from backend/extensions/catalog/"+profile+"/profile.json or its consumer"))
					}
					if owner != "" {
						seen[owner] = true
					}
				}
				for owner := range want {
					if !seen[owner] {
						t.Errorf("selected %s missing from %s %s compiled closure", owner, profile, target)
					}
				}
				writeMatrixEvidence(t, "closure-"+osName+"-"+arch+"-"+profile, deps)
			}
		})
	}
}

func TestCompiledModuleBoundaries(t *testing.T) {
	root := projectRoot(t)
	for _, module := range []string{"kernel", "contracts"} {
		t.Run(module, func(t *testing.T) {
			data := goOutput(t, filepath.Join(root, module), "mod", "edit", "-json")
			var mod struct {
				Require []struct{ Path, Version string }
				Replace []json.RawMessage
			}
			if err := json.Unmarshal(data, &mod); err != nil {
				t.Fatal(err)
			}
			if len(mod.Replace) > 0 {
				t.Errorf("backend/%s/go.mod contains checkout-specific replacements; place local selections in backend/.cache/go.work", module)
			}
			for _, req := range mod.Require {
				if module != "contracts" || req.Path != product+"/kernel" {
					t.Errorf("backend/%s/go.mod requires %s; keep concrete dependencies under backend/extensions", module, req.Path)
				}
			}
			seen := false
			for _, pkg := range packages(t, filepath.Join(root, module), "-test", "./...") {
				if pkg.Standard {
					continue
				}
				name := strings.Fields(pkg.ImportPath)[0]
				allowed := under(name, product+"/kernel") || module == "contracts" && under(name, product+"/contracts")
				if !allowed {
					t.Errorf("%s: compiled %s into %s; put concrete dependencies in backend/extensions and use a narrow interface in backend/%s", pkg.Dir, name, module, module)
				}
				seen = seen || under(name, product+"/"+module)
			}
			if !seen {
				t.Fatal("no package from the tested module in its own compilation graph")
			}
		})
	}
}

func TestMinimalCompiledSelection(t *testing.T) {
	root := projectRoot(t)
	for _, pkg := range packages(t, root, "./extensions/catalog/minimal") {
		name := pkg.ImportPath
		if pkg.Standard {
			continue
		}
		local := strings.TrimPrefix(name, product+"/")
		if under(local, "extensions/catalog/serverfull") || under(local, "internal") || leaf(local) != "" || local == name {
			t.Errorf("minimal links %s; select only portable tasks in backend/extensions/catalog/minimal/profile.json and regenerate with tools/extcatalog", name)
		}
	}
}

func TestCheckedInCatalogs(t *testing.T) {
	root := projectRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "extensions/catalog"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			// Recompute managed output from independent inputs, including decorated or
			// hand-written files that merely claim to be generated by the tool.
			goOutput(t, root, "run", "./tools/extcatalog", "check", "-profile", name)
			data, err := os.ReadFile(filepath.Join(root, "extensions/catalog", name, "profile.json"))
			if err != nil {
				t.Fatal(err)
			}
			var profile struct{ ID string }
			if err = json.Unmarshal(data, &profile); err != nil || profile.ID != name {
				t.Fatalf("profile directory %s disagrees with selection %q: %v", name, profile.ID, err)
			}
		})
	}
}
