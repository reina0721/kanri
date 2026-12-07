package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// TestModernAPINoLegacyWireFieldsOrHardcodedPresenterProse enforces:
//   - Zero legacy TS/KIRAKIRA wire JSON tags (_id, __v, kvid, userPrivary*, userDataBootstrapHint, passwordHashHash) in domain packages.
//   - Zero hardcoded Han/CJK user-facing prose in domain HTTP handlers (all localized copy belongs in internal/locales/*.json).
//   - Zero raw err.Error() leaks directly into transport.ErrorSpec.Message.
func TestModernAPINoLegacyWireFieldsOrHardcodedPresenterProse(t *testing.T) {
	root := projectRoot(t)
	bannedJSONTags := []string{
		`json:"_id`,
		`json:"__v`,
		`json:"kvid`,
		`json:"userPrivary`,
		`json:"userDataBootstrapHint`,
		`json:"passwordHashHash`,
	}

	err := filepath.WalkDir(filepath.Join(root, "extensions", "domains"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		text := string(raw)
		for _, tag := range bannedJSONTags {
			if strings.Contains(text, tag) {
				t.Errorf("%s: contains banned legacy wire tag %s", rel, tag)
			}
		}

		// Strictly inspect HTTP presenter/transport packages for hardcoded Han prose and err.Error() leaks.
		if !strings.Contains(rel, "/internal/http/") &&
			!strings.Contains(rel, "/internal/httpapi/") &&
			!strings.Contains(rel, "/internal/transport/") {
			return nil
		}
		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, p, raw, 0)
		if parseErr != nil {
			return parseErr
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind == token.STRING {
					if val, unqErr := strconv.Unquote(node.Value); unqErr == nil && containsHan(val) {
						t.Errorf("%s: HTTP presenter embeds hardcoded Han prose %q; move localized text into internal/locales/*.json", fset.Position(node.Pos()), val)
					}
				}
			case *ast.KeyValueExpr:
				if id, ok := node.Key.(*ast.Ident); ok && id.Name == "Message" {
					if call, ok := node.Value.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" {
							t.Errorf("%s: HTTP presenter leaks raw %s.Error() into Message field", fset.Position(node.Pos()), sel.X)
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TestModernAPILeafLocalesAndOpenAPICoverage verifies every HTTP domain leaf
// owns its own openapi.yaml and internal/locales/{en,zh-Hans,zh-Hant,ja,ko}.json (probes exempt from locales),
// and that `extcatalog openapi -profile serverfull` passes 1:1 route parity.
func TestModernAPILeafLocalesAndOpenAPICoverage(t *testing.T) {
	root := projectRoot(t)
	manifests, err := filepath.Glob(filepath.Join(root, "extensions/domains/*/*/extension.json"))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("discover domain manifests: %v", err)
	}
	for _, mPath := range manifests {
		var m spi.Manifest
		if err := manifestfile.Read(mPath, &m); err != nil {
			t.Fatalf("%s: %v", mPath, err)
		}
		hasRoutes := false
		for _, u := range m.Units {
			for _, c := range u.Contributes {
				if c.Slot == "transport.http.routes" {
					hasRoutes = true
				}
			}
		}
		if !hasRoutes {
			continue
		}
		dir := filepath.Dir(mPath)
		rel, _ := filepath.Rel(root, dir)
		rel = filepath.ToSlash(rel)
		if _, err := os.Stat(filepath.Join(dir, "openapi.yaml")); err != nil {
			t.Errorf("%s: HTTP domain leaf missing openapi.yaml", rel)
		}
		if filepath.Base(dir) == "probes" {
			continue
		}
		for _, loc := range []string{"en.json", "zh-Hans.json", "zh-Hant.json", "ja.json", "ko.json"} {
			if _, err := os.Stat(filepath.Join(dir, "internal", "locales", loc)); err != nil {
				t.Errorf("%s: HTTP domain leaf missing internal/locales/%s", rel, loc)
			}
		}
	}

	tool := filepath.Join(t.TempDir(), exeName("extcatalog"))
	goOutput(t, root, "build", "-o", tool, "./tools/extcatalog")
	cmd := exec.CommandContext(t.Context(), tool, "openapi", "-root", root, "-profile", "serverfull")
	cmd.Dir, cmd.Env = root, testcheckout.BuildEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extcatalog openapi -profile serverfull failed: %v\n%s", err, out)
	}
}
