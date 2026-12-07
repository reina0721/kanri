package arch_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

// A named read registration only nominates its own private package for proof.
// The rest of the leaf, including HTTP and mutation code, never inherits it.
func projectionRegister(m spi.Manifest) string {
	if m.Format != spi.NamedFormat {
		return ""
	}
	register := ""
	for _, u := range m.Units {
		if len(u.Requires) != 1 || u.Requires[0].Name != "database.connection" || u.Requires[0].Optional ||
			len(u.Provides) != 1 || u.Provides[0].From == "" || len(u.Contributes)+len(u.Accepts)+len(u.Config)+len(u.After)+len(u.AfterIfSelected) != 0 ||
			u.UnitSink != "" || u.Settings != "" || u.Load != "" || u.LoadMode != "" || u.ConfigSource != "" {
			continue
		}
		if register != "" {
			return ""
		}
		register = u.Register
	}
	return register
}

func bindsProjection(t *testing.T, root, owner, register, targetInput string) bool {
	t.Helper()
	target := product + "/" + owner + "/internal/projection"
	files, err := filepath.Glob(filepath.Join(root, owner, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		syntax, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range syntax.Imports {
			pkg, err := strconv.Unquote(spec.Path.Value)
			if err != nil || pkg != target {
				continue
			}
			name := "projection"
			if spec.Name != nil {
				name = spec.Name.Name
			}
			for _, decl := range syntax.Decls {
				f, ok := decl.(*ast.FuncDecl)
				if !ok || f.Name.Name != register || f.Recv != nil || f.Body == nil || len(f.Body.List) != 1 {
					continue
				}
				ret, ok := f.Body.List[0].(*ast.ReturnStmt)
				if !ok || len(ret.Results) != 2 {
					continue
				}
				call, ok := ret.Results[0].(*ast.CallExpr)
				if !ok {
					continue
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				source, ok := selector.X.(*ast.Ident)
				if !ok || source.Obj != nil || source.Name != name || selector.Sel.Name != "New" || len(call.Args) != 1 {
					continue
				}
				target, ok := call.Args[0].(*ast.SelectorExpr)
				if !ok {
					continue
				}
				input, ok := target.X.(*ast.Ident)
				if !ok || len(f.Type.Params.List) != 1 || len(f.Type.Params.List[0].Names) != 1 || f.Type.Params.List[0].Names[0].Obj != input.Obj || targetInput != input.Name+"."+target.Sel.Name {
					continue
				}
				end, ok := ret.Results[1].(*ast.Ident)
				if ok && end.Name == "nil" && end.Obj == nil {
					return true
				}
			}
		}
	}
	return false
}
func projectionReads(t *testing.T, root, owner string) map[string][]string {
	t.Helper()
	pkgs := packages(t, root, "-export", "./"+owner+"/...")
	graph := newSemanticGraph()
	imports := archiveImports(pkgs, graph.files)
	checked := map[string]bool{}
	for _, pkg := range pkgs {
		if !under(pkg.ImportPath, product+"/"+owner) {
			continue
		}
		var files []*ast.File
		for _, name := range pkg.GoFiles {
			path := filepath.Join(pkg.Dir, name)
			checked[path] = true
			file, err := parser.ParseFile(graph.files, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		}
		if _, err := graph.check(pkg.ImportPath, files, imports); err != nil {
			t.Fatal(err)
		}
	}
	// A build-tagged alternative with no proof in this selection must not
	// silently acquire reader status.
	err := fs.WalkDir(os.DirFS(root), owner, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return fs.SkipDir
		}
		if strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, "_test.go") && !checked[filepath.Join(root, file)] {
			return fmt.Errorf("%s: unverified projection implementation", file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reads := map[string][]string{}
	for _, unit := range graph.units {
		if err := verifyProjectionFile(graph.files, unit, reads); err != nil {
			t.Error(err)
		}
	}
	return reads
}

type projectionFile struct {
	info   *types.Info
	parent map[ast.Node]ast.Node
	init   map[types.Object]ast.Expr
	uses   map[types.Object][]*ast.Ident
}

func mongoType(t types.Type, pkg, name string) bool {
	n, ok := semanticType(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "go.mongodb.org/mongo-driver/v2/"+pkg && n.Obj().Name() == name
}

func projectionString(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func (p *projectionFile) method(expr ast.Expr, name string) *ast.CallExpr {
	sel, ok := p.parent[expr].(*ast.SelectorExpr)
	if !ok || sel.X != expr || sel.Sel.Name != name {
		return nil
	}
	call, _ := p.parent[sel].(*ast.CallExpr)
	if call == nil || call.Fun != sel {
		return nil
	}
	return call
}

// Only a direct receiver or a singly used short-declared local has a proven
// consumer. This excludes method values, aliases, captures, fields and helpers.
func (p *projectionFile) aggregate(handle *ast.CallExpr) *ast.CallExpr {
	if call := p.method(handle, "Aggregate"); call != nil {
		return call
	}
	stmt, ok := p.parent[handle].(*ast.AssignStmt)
	if !ok || len(stmt.Lhs) != 1 {
		return nil
	}
	id, ok := stmt.Lhs[0].(*ast.Ident)
	if !ok {
		return nil
	}
	obj := p.info.Defs[id]
	if p.init[obj] != handle || len(p.uses[obj]) != 1 || p.enclosingFunc(handle) != p.enclosingFunc(p.uses[obj][0]) {
		return nil
	}
	return p.method(p.uses[obj][0], "Aggregate")
}

func (p *projectionFile) enclosingFunc(n ast.Node) ast.Node {
	for ; n != nil; n = p.parent[n] {
		switch n.(type) {
		case *ast.FuncLit, *ast.FuncDecl:
			return n
		}
	}
	return nil
}

// Driver codecs can change the bytes of a literal pipeline. Accept only the
// default collection options or the explicit read preference used for this query.
func (p *projectionFile) readOptions(args []ast.Expr) bool {
	if len(args) == 0 {
		return true
	}
	if len(args) != 1 {
		return false
	}
	set, ok := args[0].(*ast.CallExpr)
	if !ok || len(set.Args) != 1 {
		return false
	}
	sel, ok := set.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "SetReadPreference" {
		return false
	}
	isConstructor := func(e ast.Expr, pkg, name string) bool {
		call, ok := e.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return false
		}
		fn := directCall(p.info, call.Fun)
		return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "go.mongodb.org/mongo-driver/v2/mongo/"+pkg && fn.Name() == name
	}
	return isConstructor(sel.X, "options", "Collection") && isConstructor(set.Args[0], "readpref", "Primary")
}

func verifyProjectionFile(set *token.FileSet, unit semanticUnit, reads map[string][]string) error {
	p := projectionFile{unit.info, map[ast.Node]ast.Node{}, map[types.Object]ast.Expr{}, map[types.Object][]*ast.Ident{}}
	// Count references across the package, including references in other files.
	for id, obj := range p.info.Uses {
		p.uses[obj] = append(p.uses[obj], id)
	}
	var stack []ast.Node
	ast.Inspect(unit.input, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			p.parent[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		if a, ok := n.(*ast.AssignStmt); ok && a.Tok == token.DEFINE && len(a.Lhs) == 1 && len(a.Rhs) == 1 {
			if id, ok := a.Lhs[0].(*ast.Ident); ok {
				p.init[p.info.Defs[id]] = a.Rhs[0]
			}
		}
		return true
	})
	allowed := map[ast.Expr]bool{}
	fail := func(n ast.Node, why string) error {
		return fmt.Errorf("%s: independent projection: %s", set.Position(n.Pos()), why)
	}
	// Check every native database and collection value. A parameter, result,
	// type assertion or helper that produces an untracked handle cannot qualify.
	for e, tv := range p.info.Types {
		if !tv.IsValue() || p.parent[e] == nil || !mongoType(tv.Type, "mongo", "Database") {
			continue
		}
		c := p.method(e, "Collection")
		if c == nil || len(c.Args) == 0 {
			return fail(e, "database handle escapes direct Collection access")
		}
		name, ok := projectionString(c.Args[0])
		if !ok || name == "" {
			return fail(c, "collection name is not a fixed string")
		}
		agg := p.aggregate(c)
		if agg == nil || len(agg.Args) != 2 {
			return fail(c, "collection must flow only to a proven Aggregate call")
		}
		if !p.readOptions(c.Args[1:]) {
			return fail(c, "unproved collection options or codecs")
		}
		names := []string{name}
		if !p.pipeline(agg.Args[1], &names) {
			return fail(agg, "dynamic or unproved aggregation pipeline")
		}
		allowed[c] = true
		allowed[c.Fun] = true
		allowed[agg.Fun] = true
		if sel, ok := agg.Fun.(*ast.SelectorExpr); ok {
			allowed[sel.X] = true
		}
		reads[set.PositionFor(c.Args[0].Pos(), false).String()] = names
	}
	// Check method declarations as well as expression types. Embedding the
	// driver's collection in a local struct promotes its write methods.
	for sel, selection := range p.info.Selections {
		if p.parent[sel] == nil || allowed[sel] {
			continue
		}
		fn, ok := selection.Obj().(*types.Func)
		if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "go.mongodb.org/mongo-driver/v2/mongo" {
			continue
		}
		if mongoType(fn.Signature().Recv().Type(), "mongo", "Cursor") && slices.Contains([]string{"Close", "Next", "Err", "Decode"}, fn.Name()) {
			continue
		}
		return fail(sel, "unproved native driver operation "+fn.Name())
	}
	for e, tv := range p.info.Types {
		if tv.IsValue() && p.parent[e] != nil && mongoType(tv.Type, "mongo", "Collection") && !allowed[e] {
			return fail(e, "untracked collection handle")
		}
		if !tv.IsValue() || p.parent[e] == nil {
			continue
		}
		sig, ok := tv.Type.Underlying().(*types.Signature)
		if !ok {
			continue
		}
		for i := 0; i < sig.Results().Len(); i++ {
			result := sig.Results().At(i)
			if !mongoType(result.Type(), "mongo", "Database") && !mongoType(result.Type(), "mongo", "Collection") {
				continue
			}
			call, ok := p.parent[e].(*ast.CallExpr)
			if !ok || call.Fun != e {
				return fail(e, "database or collection factory escapes")
			}
		}
	}
	return nil
}

// Resolve only direct literals or immutable, singly used, local initializers.
// A prior mutation or helper call cannot be hidden in a pipeline or facet.
func (p *projectionFile) literal(e ast.Expr) *ast.CompositeLit {
	for {
		switch v := e.(type) {
		case *ast.CompositeLit:
			return v
		case *ast.Ident:
			obj := p.info.Uses[v]
			if len(p.uses[obj]) != 1 {
				return nil
			}
			e = p.init[obj]
		default:
			return nil
		}
	}
}

// Accept the two driver BSON document representations, with fixed keys.
// Unknown wrappers can implement their own BSON marshaler and are not evidence.
func (p *projectionFile) document(e ast.Expr) (map[string]ast.Expr, bool) {
	doc := p.literal(e)
	if doc == nil {
		return nil, false
	}
	typ := p.info.TypeOf(doc)
	mapping, ordered := mongoType(typ, "bson", "M"), mongoType(typ, "bson", "D")
	if !mapping && !ordered {
		return nil, false
	}
	fields := map[string]ast.Expr{}
	for _, elem := range doc.Elts {
		var key, value ast.Expr
		if mapping {
			kv, ok := elem.(*ast.KeyValueExpr)
			if !ok {
				return nil, false
			}
			key, value = kv.Key, kv.Value
		} else {
			pair, ok := elem.(*ast.CompositeLit)
			if !ok {
				return nil, false
			}
			for _, field := range pair.Elts {
				kv, ok := field.(*ast.KeyValueExpr)
				if !ok {
					return nil, false
				}
				id, ok := kv.Key.(*ast.Ident)
				if !ok {
					return nil, false
				}
				switch id.Name {
				case "Key":
					key = kv.Value
				case "Value":
					value = kv.Value
				default:
					return nil, false
				}
			}
		}
		name, ok := projectionString(key)
		if !ok || value == nil || fields[name] != nil {
			return nil, false
		}
		fields[name] = value
	}
	return fields, true
}

func (p *projectionFile) pipeline(e ast.Expr, reads *[]string) bool {
	list := p.literal(e)
	if list == nil {
		return false
	}
	typ := p.info.TypeOf(list)
	if !mongoType(typ, "mongo", "Pipeline") && !mongoType(typ, "bson", "A") {
		return false
	}
	for _, stage := range list.Elts {
		doc, ok := p.document(stage)
		if !ok || len(doc) != 1 {
			return false
		}
		for op, arg := range doc {
			switch op {
			// These operands contain data, not additional pipelines.
			case "$match", "$project", "$sort", "$skip", "$limit", "$unwind", "$count":
			case "$facet":
				branches, ok := p.document(arg)
				if !ok {
					return false
				}
				for _, sub := range branches {
					if !p.pipeline(sub, reads) {
						return false
					}
				}
			case "$lookup":
				fields, ok := p.document(arg)
				if !ok || len(fields) != 4 {
					return false
				}
				for _, k := range []string{"from", "as", "localField", "foreignField"} {
					v, ok := projectionString(fields[k])
					if !ok || v == "" {
						return false
					}
					if k == "from" && !slices.Contains(*reads, v) {
						*reads = append(*reads, v)
					}
				}
			default:
				return false
			}
		}
	}
	return true
}
