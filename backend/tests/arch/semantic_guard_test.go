package arch_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Type-check the same production files and package graph that the Go command selected.
// Shared objects resolve receivers, renamed imports, aliases and helper calls across packages.
type semanticUnit struct {
	owner, relative string
	input           *ast.File
	info            *types.Info
}

type semanticFinding struct {
	owner, file, symbol, rule string
}

func (f semanticFinding) String() string {
	return fmt.Sprintf("%s: owner=%s symbol=%s: %s; project the business fact in this leaf's HTTP presenter or command report", f.file, f.owner, f.symbol, f.rule)
}

type semanticGraph struct {
	files     *token.FileSet
	units     []semanticUnit
	summaries map[string]semanticSummary
	globals   map[string]semanticValue
	functions map[string]*types.Func
	findings  map[semanticFinding]bool
}

func domainOwner(pkg string) (string, string) {
	local := strings.TrimPrefix(pkg, product+"/")
	base := leaf(local)
	if !strings.HasPrefix(base, "extensions/domains/") {
		return "", ""
	}
	return base, strings.TrimPrefix(strings.TrimPrefix(local, base), "/")
}

func presenterPackage(pkg string) bool {
	_, suffix := domainOwner(pkg)
	for _, role := range []string{"internal/http", "internal/httpapi", "internal/presenter", "internal/presentation", "internal/mailcopy"} {
		if under(suffix, role) {
			return true
		}
	}
	return false
}
func semanticTransport(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	name := obj.Pkg().Path()
	return name == "net/http" || name == product+"/contracts/transport" || presenterPackage(name)
}

func archiveImports(pkgs []listedPackage, files *token.FileSet) types.Importer {
	exports := make(map[string]string)
	for _, pkg := range pkgs {
		exports[pkg.ImportPath] = pkg.Export
	}
	return importer.ForCompiler(files, "gc", func(name string) (io.ReadCloser, error) { return os.Open(exports[name]) })
}

func productionSemantics(t *testing.T, root string) *semanticGraph {
	t.Helper()
	data := goOutput(t, root, "list", "-mod=readonly", "-export", "-deps", "-json=Dir,ImportPath,Export,GoFiles", "./extensions/domains/...")
	decoder := json.NewDecoder(bytes.NewReader(data))
	var pkgs []listedPackage
	for decoder.More() {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, pkg)
	}
	g := newSemanticGraph()
	imports := archiveImports(pkgs, g.files)
	for _, pkg := range pkgs {
		owner, _ := domainOwner(pkg.ImportPath)
		if owner == "" {
			continue
		}
		var parsed []*ast.File
		for _, name := range pkg.GoFiles {
			file, err := parser.ParseFile(g.files, filepath.Join(pkg.Dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			parsed = append(parsed, file)
		}
		if _, err := g.check(pkg.ImportPath, parsed, imports); err != nil {
			t.Fatalf("type-check %s: %v", pkg.ImportPath, err)
		}
	}
	return g
}

func newSemanticGraph() *semanticGraph {
	return &semanticGraph{
		files:     token.NewFileSet(),
		summaries: make(map[string]semanticSummary),
		globals:   make(map[string]semanticValue),
		functions: make(map[string]*types.Func),
		findings:  make(map[semanticFinding]bool),
	}
}

func (g *semanticGraph) check(pkg string, parsed []*ast.File, imports types.Importer) (*types.Package, error) {
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	cfg := types.Config{Importer: imports}
	typed, err := cfg.Check(pkg, g.files, parsed, info)
	if err != nil {
		return nil, err
	}
	for _, file := range parsed {
		owner, sub := domainOwner(pkg)
		name := path.Join(owner, sub, filepath.Base(g.files.Position(file.Pos()).Filename))
		g.units = append(g.units, semanticUnit{owner, name, file, info})
	}
	return typed, nil
}

func semanticType(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		return semanticType(p.Elem())
	}
	return t
}

func semanticName(f *types.Func) string {
	if f == nil {
		return ""
	}
	return f.FullName()
}

func wireShape(name string) bool {
	for _, s := range []string{"DTO", "Reply", "Response"} {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

func jsonResult(t types.Type, owner string) bool {
	seen := map[types.Type]bool{}
	for {
		t = semanticType(t)
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
			base, _ := domainOwner(n.Obj().Pkg().Path())
			if base != owner {
				return false
			}
		}
		switch v := t.Underlying().(type) {
		case *types.Slice:
			t = v.Elem()
			continue
		case *types.Array:
			t = v.Elem()
			continue
		case *types.Map:
			t = v.Elem()
			continue
		}
		break
	}
	s, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for field := range s.NumFields() {
		if v, ok := reflect.StructTag(s.Tag(field)).Lookup("json"); ok && strings.Split(v, ",")[0] != "-" {
			return true
		}
	}
	return false
}

func contextOperation(sig *types.Signature) bool {
	if sig.Params().Len() == 0 {
		return false
	}
	n, ok := semanticType(sig.Params().At(0).Type()).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

func isWebSignature(sig *types.Signature) bool {
	for _, list := range []*types.Tuple{sig.Params(), sig.Results()} {
		for i := range list.Len() {
			if n, ok := semanticType(list.At(i).Type()).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "net/http" {
				switch n.Obj().Name() {
				case "Request", "ResponseWriter", "Handler", "HandlerFunc":
					return true
				}
			}
		}
	}
	return false
}

func (u semanticUnit) handler(f *types.Func) bool {
	// The two pure route packages store their fixed resource directly beside their HTTP handler.
	_, suffix := domainOwner(f.Pkg().Path())
	return suffix == "" || presenterPackage(f.Pkg().Path()) || (suffix == "internal" && path.Base(u.relative) == "http.go" && isWebSignature(f.Signature()))
}

func (g *semanticGraph) note(u semanticUnit, symbol, rule string) {
	g.findings[semanticFinding{u.owner, u.relative, symbol, rule}] = true
}

func (g *semanticGraph) analyze() []semanticFinding {
	// Each iteration grows finite per-return summaries. No depth limit hides helper chains or cycles.
	for {
		changed := false
		for _, u := range g.units {
			for _, decl := range u.input.Decls {
				if d, ok := decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
					b := semanticBody{g: g, u: u}
					for _, spec := range d.Specs {
						v := spec.(*ast.ValueSpec)
						for i, id := range v.Names {
							if i >= len(v.Values) {
								break
							}
							k := globalSemanticName(u.info.Defs[id])
							old := g.globals[k]
							next := old.union(b.eval(v.Values[i]))
							if next != old {
								g.globals[k] = next
								changed = true
							}
							if fn := b.callable(v.Values[i]); fn != nil && g.functions[k] != fn {
								g.functions[k] = fn
								changed = true
							}
						}
					}
				}
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				f := directCall(u.info, fd.Name)
				a := newSemanticBody(g, u, f, fd)
				next := a.run(false)
				old := g.summaries[semanticName(f)]
				if merged, more := old.union(next); more {
					g.summaries[semanticName(f)] = merged
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	for _, u := range g.units {
		for _, decl := range u.input.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				f := directCall(u.info, d.Name)
				newSemanticBody(g, u, f, d).run(true)
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					s := spec.(*ast.TypeSpec)
					obj := u.info.Defs[s.Name]
					_, sub := domainOwner(obj.Pkg().Path())
					if sub == "" || presenterPackage(obj.Pkg().Path()) {
						continue
					}
					if wireShape(s.Name.Name) {
						g.note(u, s.Name.Name, "business package declares a wire reply/DTO")
					}
					ast.Inspect(s.Type, func(n ast.Node) bool {
						if id, ok := n.(*ast.Ident); ok && semanticTransport(u.info.Uses[id]) {
							g.note(u, s.Name.Name, "business declaration refers to HTTP presentation/transport")
						}
						return true
					})
					t := semanticType(obj.Type())
					if result, ok := t.Underlying().(*types.Struct); ok && strings.HasSuffix(s.Name.Name, "Result") {
						for i := range result.NumFields() {
							f := result.Field(i)
							if messageField(f.Name()) && semanticString(f.Type()) {
								g.note(u, s.Name.Name, "business result declares a human message string")
							}
						}
					}
					if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && presenterPackage(n.Obj().Pkg().Path()) {
						g.note(u, s.Name.Name, "business type aliases an HTTP presenter type")
					}
				}
			}
		}
	}
	out := make([]semanticFinding, 0, len(g.findings))
	for f := range g.findings {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b semanticFinding) int { return strings.Compare(a.String(), b.String()) })
	return out
}

func TestBusinessResultsStayInsideDomain(t *testing.T) {
	root := projectRoot(t)
	g := productionSemantics(t, root)
	owners := map[string]bool{}
	for _, u := range g.units {
		owners[u.owner] = true
	}
	manifests, err := filepath.Glob(filepath.Join(root, "extensions/domains/*/*/extension.json"))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("production domain manifests: %v", err)
	}
	for _, m := range manifests {
		relative, err := filepath.Rel(root, filepath.Dir(m))
		if err != nil {
			t.Fatal(err)
		}
		if !owners[filepath.ToSlash(relative)] {
			t.Errorf("unexamined production domain %s", relative)
		}
	}
	findings := g.analyze()
	for _, owner := range slices.Sorted(maps.Keys(owners)) {
		t.Run(strings.TrimPrefix(owner, "extensions/domains/"), func(t *testing.T) {
			for _, f := range findings {
				if f.owner == owner {
					t.Error(f.String())
				}
			}
		})
	}
	t.Logf("checked %d production domain leaves and %d Go files", len(owners), len(g.units))
}

func messageField(s string) bool { return strings.EqualFold(s, "message") }

func globalSemanticName(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

func constantKey(info *types.Info, e ast.Expr) string {
	if v := info.Types[e].Value; v != nil {
		key, _ := strconv.Unquote(v.ExactString())
		return key
	}
	return ""
}
