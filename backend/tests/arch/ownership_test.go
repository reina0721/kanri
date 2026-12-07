package arch_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

type ownershipUse struct{ Owner, File string }

// Wildcard selectors and legacy PREVIOUS_* aliases are permanently forbidden.
func unexpectedConfigSelector(_ string, _ string, keys []string) string {
	for _, key := range keys {
		if strings.Contains(key, "*") || strings.HasPrefix(key, "PREVIOUS_") {
			return key
		}
	}
	return ""
}

func TestConfigSelectorOwnership(t *testing.T) {
	tree := os.DirFS(projectRoot(t))
	for _, pattern := range []string{"extensions/*/*/extension.json", "extensions/domains/*/*/extension.json"} {
		files, err := fs.Glob(tree, pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			data, err := fs.ReadFile(tree, file)
			if err != nil {
				t.Fatal(err)
			}
			var manifest struct {
				Units []struct {
					ID     string
					Config []string
				}
			}
			if err = json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			for _, u := range manifest.Units {
				if key := unexpectedConfigSelector(path.Dir(file), u.ID, u.Config); key != "" {
					t.Error(architectureDiagnostic(file, u.ID+" "+key, "use an exact owner-scoped configuration key; wildcard and PREVIOUS_* selectors are forbidden"))
				}
			}
		}
	}
}

func TestConfigSelectorExamples(t *testing.T) {
	const owner = "extensions/integrations/maildelivery"
	const unit = "integrations.maildelivery.delivery"
	const key = "MAIL_FROM_ADDRESS"
	const alias = "PREVIOUS_MAIL_FROM_SUFFIX"
	for _, tc := range []struct {
		name, owner, unit string
		keys              []string
		want              string
	}{
		{"wildcard in public declaration", owner, unit, []string{key, "*_EMAIL_SENDER_ADDRESS"}, "*_EMAIL_SENDER_ADDRESS"},
		{"legacy previous alias", owner, unit, []string{key, alias}, alias},
		{"exact keys need no exception", "extensions/system/http", "system.http", []string{"PRIVATE_KEY"}, ""},
		{"arbitrary secrets", owner, unit, []string{key, "*_PASSWORD"}, "*_PASSWORD"},
		{"wide wildcard", owner, unit, []string{"*"}, "*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := unexpectedConfigSelector(tc.owner, tc.unit, tc.keys); got != tc.want {
				t.Fatalf("rejected %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSelectedResourceOwnership(t *testing.T) {
	root := projectRoot(t)
	owners := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(root, "extensions", "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		for owner := range selectedLeaves(t, root, entry.Name()) {
			owners[owner] = true
		}
	}
	// Also audit any declared leaf on disk (e.g. optional or newly added leaves not yet
	// selected into a release profile) so collection/config ownership is enforced everywhere.
	for _, pattern := range []string{"extensions/*/*/extension.json", "extensions/domains/*/*/extension.json"} {
		files, err := fs.Glob(os.DirFS(root), pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			owners[path.Dir(file)] = true
		}
	}
	collections := map[string]ownershipUse{}
	readers := map[string][]ownershipUse{}
	configKey := regexp.MustCompile("^[A-Z][A-Z0-9_]+$")
	for _, owner := range slices.Sorted(maps.Keys(owners)) {
		var manifest spi.Manifest
		if err := manifestfile.Read(filepath.Join(root, owner, "extension.json"), &manifest); err != nil {
			t.Fatal(err)
		}
		var proven map[string][]string
		if register := projectionRegister(manifest); register != "" {
			for _, u := range manifest.Units {
				if u.Register == register && len(u.Requires) == 1 && bindsProjection(t, root, owner, register, u.Requires[0].To) {
					proven = projectionReads(t, root, path.Join(owner, "internal/projection"))
				}
			}
		}
		keys := map[string]bool{}
		for _, unit := range manifest.Units {
			for _, key := range unit.Config {
				keys[key] = true
			}
		}
		err := fs.WalkDir(os.DirFS(root), owner, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return fs.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
				return nil
			}
			set := token.NewFileSet()
			src, err := parser.ParseFile(set, filepath.Join(root, file), nil, parser.ParseComments)
			if err != nil {
				return err
			}
			ast.Inspect(src, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				at := 0
				switch fn.Sel.Name {
				case "Documents":
					at = 1
				case "Lookup", "Collection":
				default:
					return true
				}
				if len(call.Args) <= at {
					return true
				}
				lit, ok := call.Args[at].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				name, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				pos := set.PositionFor(lit.Pos(), false).String()
				if fn.Sel.Name == "Lookup" {
					if (configKey.MatchString(name) || strings.Contains(name, "*")) && !keys[name] {
						t.Error(architectureDiagnostic(pos, name, "declare the configuration input in backend/"+owner+"/extension.json"))
					}
					return true
				}
				if names, ok := proven[pos]; ok {
					for _, resource := range names {
						use := ownershipUse{owner, file}
						if !slices.Contains(readers[resource], use) {
							readers[resource] = append(readers[resource], use)
						}
					}
					return true
				}
				// Sequence documents have distinct per-domain keys in the same collection.
				if name == "sequence-values" {
					return true
				}
				if previous, found := collections[name]; found && previous.Owner != owner {
					t.Error(architectureDiagnostic(pos, name, "use the collection owner's narrow projection or write port; other owner "+previous.Owner+" at "+previous.File))
				} else {
					collections[name] = ownershipUse{owner, file}
				}
				return true
			})
			for _, comments := range src.Comments {
				for _, comment := range comments.List {
					patterns, ok := strings.CutPrefix(comment.Text, "//go:embed ")
					if !ok {
						continue
					}
					for _, pattern := range strings.Fields(patterns) {
						paths, err := fs.Glob(os.DirFS(root), path.Join(path.Dir(file), strings.TrimPrefix(pattern, "all:")))
						if err != nil || len(paths) == 0 {
							t.Errorf("%s: unresolved embedded resource %q", set.Position(comment.Pos()), pattern)
						}
						for _, match := range paths {
							if !under(match, owner) {
								t.Error(architectureDiagnostic(set.Position(comment.Pos()).String(), match, "keep assets within backend/"+owner))
							}
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	writeMatrixEvidence(t, "collection-owners", collections)
	writeMatrixEvidence(t, "collection-readers", readers)
}
