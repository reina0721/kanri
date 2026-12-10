package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var datastoreLoopMethods = map[string]bool{
	"FindOne":          true,
	"Find":             true,
	"FindAll":          true,
	"Count":            true,
	"Insert":           true,
	"Replace":          true,
	"UpdateOne":        true,
	"UpdateMany":       true,
	"FindOneAndUpdate": true,
	"DeleteOne":        true,
	"DeleteMany":       true,
	"LockForUpdate":    true,
	"WithinTx":         true,
	"ExecuteReadBatch": true,
	"GroupCount":       true,
	"InsertBatch":      true,
	"InsertIfPresent":  true,
}

func looksLikeContextArg(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		name := strings.ToLower(e.Name)
		return name == "ctx" || strings.HasSuffix(name, "ctx") || strings.Contains(name, "context")
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if sel.Sel.Name == "Context" || sel.Sel.Name == "Background" || sel.Sel.Name == "TODO" ||
				strings.HasPrefix(sel.Sel.Name, "With") {
				return true
			}
		}
	case *ast.SelectorExpr:
		name := strings.ToLower(e.Sel.Name)
		return name == "ctx" || strings.HasSuffix(name, "ctx")
	}
	return false
}

func hasBoundedGuardComment(fset *token.FileSet, file *ast.File, lines ...int) bool {
	want := make(map[int]bool, len(lines)*2)
	for _, ln := range lines {
		want[ln] = true
		if ln > 1 {
			want[ln-1] = true
		}
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			ln := fset.Position(c.Pos()).Line
			if !want[ln] {
				continue
			}
			idx := strings.Index(c.Text, "rtt-guard:bounded")
			if idx >= 0 {
				rest := strings.TrimSpace(c.Text[idx+len("rtt-guard:bounded"):])
				if rest != "" {
					return true
				}
			}
		}
	}
	return false
}

// TestRemoteLatencyNoUnboundedDomainLoopQueries prevents N+1 datastore round trips
// inside loops across domain extensions. Any genuinely bounded retry or chunked loop
// must carry an explicit `// rtt-guard:bounded <reason>` comment.
func TestRemoteLatencyNoUnboundedDomainLoopQueries(t *testing.T) {
	root := projectRoot(t)
	domainsRoot := filepath.Join(root, "extensions", "domains")

	err := filepath.WalkDir(domainsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}

		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if parseErr != nil {
			return parseErr
		}

		importsDatastore := false
		for _, imp := range file.Imports {
			if strings.Contains(imp.Path.Value, "contracts/infra/datastore") {
				importsDatastore = true
				break
			}
		}
		if !importsDatastore {
			return nil
		}

		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)

		for _, v := range findUnboundedDomainLoopQueries(fset, file, rel) {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func findUnboundedDomainLoopQueries(fset *token.FileSet, file *ast.File, rel string) []string {
	var violations []string
	var walk func(n ast.Node, loopLines []int)
	walk = func(n ast.Node, loopLines []int) {
		if n == nil {
			return
		}
		switch node := n.(type) {
		case *ast.ForStmt:
			nextLoops := append(append([]int(nil), loopLines...), fset.Position(node.Pos()).Line)
			ast.Inspect(node.Body, func(child ast.Node) bool {
				if child == nil || child == node.Body {
					return true
				}
				walk(child, nextLoops)
				return false
			})
			return
		case *ast.RangeStmt:
			nextLoops := append(append([]int(nil), loopLines...), fset.Position(node.Pos()).Line)
			ast.Inspect(node.Body, func(child ast.Node) bool {
				if child == nil || child == node.Body {
					return true
				}
				walk(child, nextLoops)
				return false
			})
			return
		case *ast.FuncLit:
			// Preserve enclosing loopLines so closures invoked per iteration (WithinTx, wg.Go, etc.)
			// cannot silently smuggle N+1 datastore round trips past the guard.
			walk(node.Body, loopLines)
			return
		case *ast.CallExpr:
			if len(loopLines) > 0 {
				if sel, ok := node.Fun.(*ast.SelectorExpr); ok && datastoreLoopMethods[sel.Sel.Name] {
					if len(node.Args) >= 1 && looksLikeContextArg(node.Args[0]) {
						callLine := fset.Position(node.Pos()).Line
						checkLines := append([]int{callLine}, loopLines...)
						if !hasBoundedGuardComment(fset, file, checkLines...) {
							violations = append(violations, rel+":"+strconv.Itoa(callLine)+": datastore "+sel.Sel.Name+" call inside loop risks N+1 remote RTT amplification; batch with In/ReadBatcher/GroupCounter or document with `// rtt-guard:bounded <reason>`")
						}
					}
				}
			}
		}
		ast.Inspect(n, func(child ast.Node) bool {
			if child == nil || child == n {
				return true
			}
			walk(child, loopLines)
			return false
		})
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			walk(fn.Body, nil)
		}
	}
	return violations
}

// TestRemoteLatencyLoopGuardNegativeControl verifies the AST guard fails on violating
// loop patterns (including closure-nested WithinTx/goroutine queries) and passes only when
// explicitly justified with a non-empty `// rtt-guard:bounded <reason>` comment.
func TestRemoteLatencyLoopGuardNegativeControl(t *testing.T) {
	badDirect := `package sample
import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)
func bad(ctx context.Context, col datastore.Collection, ids []string) {
	for _, id := range ids {
		_, _ = col.FindOne(ctx, datastore.Eq("id", id), nil)
	}
}`
	badClosure := `package sample
import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)
func bad(ctx context.Context, st datastore.Store, ids []string) {
	for _, id := range ids {
		_ = st.WithinTx(ctx, func(txCtx context.Context) error {
			_, err := st.Collection("c").UpdateOne(txCtx, datastore.Eq("id", id), datastore.NewUpdate().Set("x", 1))
			return err
		})
	}
}`
	goodAnnotated := `package sample
import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)
func good(ctx context.Context, col datastore.Collection, chunks [][]string) {
	// rtt-guard:bounded chunked 500-item batches
	for _, ch := range chunks {
		_, _ = col.DeleteMany(ctx, datastore.In("id", ch...))
	}
}`

	for name, src := range map[string]string{"direct": badDirect, "closure": badClosure} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name+".go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := findUnboundedDomainLoopQueries(fset, file, name+".go"); len(got) == 0 {
			t.Fatalf("expected negative control %q to fail guard, got 0 violations", name)
		}
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "good.go", goodAnnotated, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if got := findUnboundedDomainLoopQueries(fset, file, "good.go"); len(got) != 0 {
		t.Fatalf("expected annotated chunk loop to pass, got %v", got)
	}
}

// TestRemoteLatencyDriverProjectionAndProbeGuards enforces two engine-level invariants:
//  1. Both PostgreSQL and MongoDB drivers must honor FindOptions.Projection so hot-path
//     queries do not stream whole JSONB/BSON documents over remote WAN links.
//  2. Storage DriverFactory.Probe implementations must stay lightweight (no full Open()
//     with pool/metadata initialization and no background goroutines).
func TestRemoteLatencyDriverProjectionAndProbeGuards(t *testing.T) {
	root := projectRoot(t)

	driverDirs := []struct {
		name string
		dir  string
	}{
		{"pgdriver", filepath.Join(root, "extensions", "integrations", "datastoresql", "internal", "pgdriver")},
		{"mongodriver", filepath.Join(root, "extensions", "integrations", "datastoredoc", "internal", "mongodriver")},
	}
	for _, drv := range driverDirs {
		foundProjection := false
		err := filepath.WalkDir(drv.dir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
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
				sel, ok := n.(*ast.SelectorExpr)
				if ok && sel.Sel.Name == "Projection" {
					foundProjection = true
					return false
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !foundProjection {
			t.Errorf("%s: does not reference FindOptions.Projection; projection pushdown is required to avoid over-fetching over remote links", drv.name)
		}
	}

	// Verify DriverFactory.Probe methods across integrations do not call .Open(...) or spawn goroutines.
	integrationsRoot := filepath.Join(root, "extensions", "integrations")
	err := filepath.WalkDir(integrationsRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, p, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "Probe" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.GoStmt:
					t.Errorf("%s:%d: DriverFactory.Probe must not launch background goroutines", rel, fset.Position(node.Pos()).Line)
				case *ast.CallExpr:
					switch fun := node.Fun.(type) {
					case *ast.SelectorExpr:
						if fun.Sel.Name == "Open" {
							if pkgIdent, isIdent := fun.X.(*ast.Ident); isIdent && (pkgIdent.Name == "sql" || pkgIdent.Name == "os") {
								return true
							}
							t.Errorf("%s:%d: DriverFactory.Probe must not delegate to full Open(); use a lightweight single-connection ping", rel, fset.Position(node.Pos()).Line)
						}
					case *ast.Ident:
						if fun.Name == "Open" {
							t.Errorf("%s:%d: DriverFactory.Probe must not delegate to full Open(); use a lightweight single-connection ping", rel, fset.Position(node.Pos()).Line)
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
