package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

func leafLocaleNamespace(relOwner string) string {
	switch relOwner {
	case "extensions/platform/webpolicy":
		return "http,admission"
	case "extensions/platform/sessionguard":
		return "auth"
	case "extensions/platform/validation":
		return "validation"
	default:
		return filepath.Base(relOwner)
	}
}

func TestDecentralizedLeafLocalesParityAndBidirectionalUsage(t *testing.T) {
	root := projectRoot(t)
	var localeDirs []string
	err := filepath.WalkDir(filepath.Join(root, "extensions"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == ".cache") {
			return filepath.SkipDir
		}
		if d.IsDir() && d.Name() == "locales" && filepath.Base(filepath.Dir(p)) == "internal" {
			localeDirs = append(localeDirs, p)
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(localeDirs) == 0 {
		t.Fatal("expected at least one leaf-owned internal/locales directory")
	}

	for _, dir := range localeDirs {
		ownerAbs := filepath.Dir(filepath.Dir(dir))
		relOwner, err := filepath.Rel(root, ownerAbs)
		if err != nil {
			t.Fatal(err)
		}
		relOwner = filepath.ToSlash(relOwner)
		ns := leafLocaleNamespace(relOwner)

		// All 5 mandatory locales (en, zh-Hans, zh-Hant, ja, ko) must exist in every catalog.
		for _, required := range []string{"en.json", "zh-Hans.json", "zh-Hant.json", "ja.json", "ko.json"} {
			if _, statErr := os.Stat(filepath.Join(dir, required)); statErr != nil {
				t.Errorf("%s: missing mandatory locale file %s", relOwner, required)
			}
		}

		keys, err := expression.ValidateCatalog(ns, os.DirFS(dir))
		if err != nil {
			t.Errorf("%s: locale catalog validation failed: %v", relOwner, err)
			continue
		}

		// Verify bidirectional code usage within the owning leaf (skipping validation.* which is shared by transport page parsers).
		if relOwner == "extensions/platform/validation" {
			continue
		}
		prefixes := strings.Split(ns, ",")
		patternParts := make([]string, 0, len(prefixes))
		for _, p := range prefixes {
			patternParts = append(patternParts, regexp.QuoteMeta(strings.TrimSpace(p)))
		}
		codeRe := regexp.MustCompile(`^(` + strings.Join(patternParts, "|") + `)\.[a-z0-9_]+$`)
		used := map[string]bool{}
		err = filepath.WalkDir(ownerAbs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "maintenance" || d.Name() == "mailcopy") {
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
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Define" {
						return false
					}
				}
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, unqErr := strconv.Unquote(lit.Value)
				if unqErr != nil || !codeRe.MatchString(val) {
					return true
				}
				// Ignore telemetry signal/metric names such as "http.server" or "admission.rate".
				switch val {
				case "http.server", "http.client", "http.drain", "admission.rate", "admission.origin":
					return true
				}
				used[val] = true
				if !slices.Contains(keys, val) {
					t.Errorf("%s: code %q referenced in code but missing from %s/internal/locales/en.json", fset.Position(lit.Pos()), val, relOwner)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		// Platform webpolicy's admission.* keys are rendered by admission consumers, so only strictly check domain leaves for zero orphans.
		if strings.HasPrefix(relOwner, "extensions/domains/") {
			for _, key := range keys {
				if !used[key] {
					t.Errorf("%s: orphan locale key %q in internal/locales/en.json is never referenced by production code", relOwner, key)
				}
			}
		}
	}
}
