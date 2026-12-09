package arch_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestAntiGlobalPileup enforces the supreme decentralization redline:
//   - No global translation dictionaries under kernel/, contracts/, or extensions/internal/.
//   - No centralized error-code mega-tables in kernel/, contracts/, or extensions/internal/.
func TestAntiGlobalPileup(t *testing.T) {
	root := projectRoot(t)
	sharedRoots := []string{"kernel", "contracts", "extensions/internal"}
	dotCode := regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

	for _, relRoot := range sharedRoots {
		absRoot := filepath.Join(root, filepath.FromSlash(relRoot))
		err := filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if relRoot == "extensions/internal" && p == absRoot && errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() && strings.EqualFold(d.Name(), "locales") {
				t.Errorf("%s: global locales directory is forbidden; keep locale assets inside each owning leaf's internal/locales/", rel)
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
				t.Errorf("%s: shared JSON dictionary in %s is forbidden; keep assets inside each owning leaf", rel, relRoot)
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, parseErr := parser.ParseFile(fset, p, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			var codeConsts int
			for _, decl := range file.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, val := range vs.Values {
						lit, ok := val.(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						if s, unqErr := strconv.Unquote(lit.Value); unqErr == nil && dotCode.MatchString(s) {
							codeConsts++
						}
					}
				}
			}
			if codeConsts > 8 {
				t.Errorf("%s: defines %d dotted semantic code constants in shared layer %s; keep business error codes inside each owning leaf", rel, codeConsts, relRoot)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestSystemAndPlatformNoDomainLiteralCoupling prevents lower quadrants (system/ and platform/)
// from hardcoding concrete domain unit IDs (domains.<leaf>.*), preserving open-ended leaf removal.
func TestSystemAndPlatformNoDomainLiteralCoupling(t *testing.T) {
	root := projectRoot(t)
	domainUnitRe := regexp.MustCompile(`^domains\.[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)*$`)
	for _, relRoot := range []string{"extensions/system", "extensions/platform"} {
		absRoot := filepath.Join(root, filepath.FromSlash(relRoot))
		err := filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, parseErr := parser.ParseFile(fset, p, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, unqErr := strconv.Unquote(lit.Value)
				if unqErr == nil && domainUnitRe.MatchString(val) {
					t.Errorf("%s: lower quadrant %s hardcodes domain unit literal %q; accept a passive contribution slot or neutral port instead", fset.Position(lit.Pos()), relRoot, val)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
