package arch_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

var indexedBinding = regexp.MustCompile(`^(input|output)[0-9]+$`)

func inspectNamedCatalog(file string, source []byte, registers map[string]bool) error {
	positions := token.NewFileSet()
	tree, err := parser.ParseFile(positions, file, source, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	imports := map[string]string{}
	for _, imp := range tree.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return err
		}
		name := filepath.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = p
	}
	ast.Inspect(tree, func(node ast.Node) bool {
		if err != nil {
			return false
		}
		switch n := node.(type) {
		case *ast.Ident:
			if indexedBinding.MatchString(n.Name) {
				err = fmt.Errorf("%s: positional binding %s", positions.Position(n.Pos()), n.Name)
			}
		case *ast.CallExpr:
			fn, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || len(n.Args) <= 1 {
				break
			}
			pkg, ok := fn.X.(*ast.Ident)
			if ok && registers[imports[pkg.Name]+"."+fn.Sel.Name] {
				err = fmt.Errorf("%s: production registration %s must take one named input or none", positions.Position(n.Pos()), fn.Sel.Name)
			}
		}
		return true
	})
	return err
}

func TestProductionUsesOnlyNamedBindings(t *testing.T) {
	root := projectRoot(t)
	registers := map[string]bool{}
	for _, pattern := range []string{"system/*", "integrations/*", "platform/*", "domains/*/*"} {
		files, err := filepath.Glob(filepath.Join(root, "extensions", pattern, "extension.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			var m struct {
				Format int
				Units  []struct{ Register string }
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			if m.Format != spi.NamedFormat {
				t.Errorf("%s: production manifest requires format %d, found %d", file, spi.NamedFormat, m.Format)
			}
			rel, err := filepath.Rel(root, filepath.Dir(file))
			if err != nil {
				t.Fatal(err)
			}
			for _, unit := range m.Units {
				registers[product+"/"+filepath.ToSlash(rel)+"."+unit.Register] = true
			}
		}
	}
	files, err := filepath.Glob(filepath.Join(root, "extensions/catalog/*/*_gen.go"))
	if err != nil || len(files) == 0 || len(registers) == 0 {
		t.Fatalf("missing catalog or production manifests: %v", err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = inspectNamedCatalog(file, src, registers); err != nil {
			t.Error(err)
		}
	}
}

func TestNamedCatalogGuardRejectsPositionalWiring(t *testing.T) {
	const prefix = "package p\nimport r \"example.org/leaf\"\nfunc f() {"
	registers := map[string]bool{"example.org/leaf.Bind": true}
	for _, tc := range []struct {
		code  string
		valid bool
	}{
		{"r.Bind(in)", true},
		{"r.Bind(left,right)", false},
		{"output0,err:=r.Bind(in)", false},
		{"r.Bind(input22)", false},
	} {
		err := inspectNamedCatalog("test.go", []byte(prefix+tc.code+"}"), registers)
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.code, err)
		}
	}
}
