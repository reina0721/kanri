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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type listedPackage struct {
	ImportPath, Dir, Export            string
	GoFiles, TestGoFiles, XTestGoFiles []string
	Standard                           bool
}

func packages(t *testing.T, root string, args ...string) []listedPackage {
	t.Helper()
	data := goOutput(t, root, append([]string{"list", "-deps", "-json"}, args...)...)
	var result []listedPackage
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var pkg listedPackage
		if err := dec.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		result = append(result, pkg)
	}
	return result
}

// Follow aliases, named local wrappers and composites. A private field keeps the
// defining package of bind.Reader even if a consumer defines its own named copy.
func runtimeLookup(typ types.Type, local string, seen map[types.Type]bool) bool {
	if typ == nil || seen[typ] {
		return false
	}
	seen[typ] = true
	sub := func(v types.Type) bool { return runtimeLookup(v, local, seen) }
	switch v := typ.(type) {
	case *types.Alias:
		return sub(types.Unalias(v))
	case *types.Named:
		o := v.Obj()
		if o.Pkg() == nil {
			return false
		}
		if o.Pkg().Path() == product+"/kernel/bind" {
			return true
		}
		if o.Pkg().Path() == product+"/extensions/assemble" && o.Name() == "Scope" ||
			o.Pkg().Path() == product+"/kernel/host" && (o.Name() == "App" || o.Name() == "ResourceScope") {
			return true
		}
		return o.Pkg().Path() == local && sub(v.Underlying())
	case *types.Pointer:
		return sub(v.Elem())
	case *types.Array:
		return sub(v.Elem())
	case *types.Slice:
		return sub(v.Elem())
	case *types.Map:
		return sub(v.Key()) || sub(v.Elem())
	case *types.Struct:
		for i := 0; i < v.NumFields(); i++ {
			field := v.Field(i)
			if field.Pkg() != nil && field.Pkg().Path() == product+"/kernel/bind" || sub(field.Type()) {
				return true
			}
		}
	case *types.Tuple:
		for i := 0; i < v.Len(); i++ {
			if sub(v.At(i).Type()) {
				return true
			}
		}
	case *types.Interface:
		for method := range v.Methods() {
			if sub(method.Type()) {
				return true
			}
		}
	case *types.Signature:
		if v.Params().Len() > 0 && v.Results().Len() > 0 {
			key, isBasic := v.Params().At(0).Type().Underlying().(*types.Basic)
			value, isInterface := v.Results().At(0).Type().Underlying().(*types.Interface)
			if isBasic && key.Kind() == types.String && isInterface && value.Empty() {
				return true
			}
		}
		return sub(v.Params()) || sub(v.Results())
	}
	return false
}

func directCall(info *types.Info, expression ast.Expr) *types.Func {
	switch expr := expression.(type) {
	case *ast.Ident:
		fn, _ := info.ObjectOf(expr).(*types.Func)
		return fn
	case *ast.SelectorExpr:
		fn, _ := info.ObjectOf(expr.Sel).(*types.Func)
		return fn
	case *ast.IndexExpr:
		return directCall(info, expr.X)
	case *ast.IndexListExpr:
		return directCall(info, expr.X)
	case *ast.ParenExpr:
		return directCall(info, expr.X)
	}
	return nil
}

// A renamed package function or local closure still executes at registration
// when the registration calls it. Merely passing a lifecycle callback does not.
func functionAliases(files []*ast.File, info *types.Info) map[*types.Var][]ast.Expr {
	aliases := map[*types.Var][]ast.Expr{}
	add := func(name ast.Expr, value ast.Expr) {
		id, ok := name.(*ast.Ident)
		if !ok {
			return
		}
		v, ok := info.ObjectOf(id).(*types.Var)
		if !ok {
			return
		}
		if _, ok := v.Type().Underlying().(*types.Signature); ok {
			aliases[v] = append(aliases[v], value)
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch s := node.(type) {
			case *ast.ValueSpec:
				if len(s.Names) == len(s.Values) {
					for i, id := range s.Names {
						add(id, s.Values[i])
					}
				}
			case *ast.AssignStmt:
				if len(s.Lhs) == len(s.Rhs) {
					for i, id := range s.Lhs {
						add(id, s.Rhs[i])
					}
				}
			}
			return true
		})
	}
	return aliases
}

func bindingIO(f *types.Func) bool {
	if f == nil || f.Pkg() == nil {
		return false
	}
	p, name := f.Pkg().Path(), f.Name()
	switch p {
	case "os":
		return slices.Contains([]string{"Open", "OpenFile", "ReadFile", "Create", "WriteFile", "Getenv", "LookupEnv", "Environ"}, name)
	case "net":
		return strings.HasPrefix(name, "Listen") || strings.HasPrefix(name, "Dial")
	case "net/http":
		return slices.Contains([]string{"Do", "Get", "Post", "ListenAndServe", "Serve", "RoundTrip"}, name)
	case "database/sql":
		return name == "Open" || name == "PingContext"
	case "go.mongodb.org/mongo-driver/v2/mongo":
		return slices.Contains([]string{"Connect", "Ping", "Find", "FindOne", "Aggregate", "RunCommand", "InsertOne", "UpdateOne", "DeleteOne", "WithTransaction"}, name)
	case "encoding/json":
		return name == "Decode" || name == "Unmarshal"
	}
	return false
}

func executionViolation(f *types.Func, owner string) string {
	if f == nil || f.Pkg() == nil {
		return ""
	}
	p, name := f.Pkg().Path(), f.Name()
	switch {
	case p == "context" && (name == "WithValue" || name == "Value") && !slices.Contains([]string{
		"extensions/integrations/datastoreembedded",
		"extensions/integrations/datastoresql",
		"extensions/integrations/datastoredoc",
	}, owner):
		return "use immutable operation identity in backend/kernel/operation and inject services explicitly"
	case p == "os" && slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, name) && owner != "extensions/system/config":
		return "load the declared configuration section through backend/extensions/system/config"
	case (p == "net" && strings.HasPrefix(name, "Listen") || p == "net/http" && slices.Contains([]string{"ListenAndServe", "ListenAndServeTLS", "NewServeMux", "Handle", "HandleFunc"}, name)) && owner != "extensions/system/http":
		return "submit a transport contribution and use the listener/router in backend/extensions/system/http"
	case p == "go.mongodb.org/mongo-driver/v2/mongo" && name == "Connect" && owner != "extensions/integrations/datastoredoc":
		return "inject the datastore router from backend/extensions/system/storage"
	case p == "net/http" && slices.Contains([]string{"Get", "Post", "PostForm", "Head"}, name) && f.Signature().Recv() == nil:
		return "inject the HTTP client provided by backend/extensions/system/outboundhttp"
	}
	return ""
}

type callNode struct {
	calls      []string
	violations []string
}

func bindingCalls(expression ast.Node, info *types.Info, fset *token.FileSet, aliases map[*types.Var][]ast.Expr) callNode {
	var entry callNode
	var visit func(ast.Node) bool
	seenCalls := map[ast.Expr]bool{}
	var call func(ast.Expr, token.Pos)
	call = func(expr ast.Expr, pos token.Pos) {
		if seenCalls[expr] {
			return
		}
		seenCalls[expr] = true
		if callee := directCall(info, expr); callee != nil {
			entry.calls = append(entry.calls, callee.FullName())
			if bindingIO(callee) {
				entry.violations = append(entry.violations, fmt.Sprintf("%s: %s", fset.Position(pos), callee.FullName()))
			}
			return
		}
		switch v := expr.(type) {
		case *ast.FuncLit:
			ast.Inspect(v.Body, visit)
		case *ast.ParenExpr:
			call(v.X, pos)
		case *ast.Ident:
			key, _ := info.ObjectOf(v).(*types.Var)
			for _, target := range aliases[key] {
				call(target, pos)
			}
		}
	}
	visit = func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			return false // returned lifecycle callbacks run after binding
		case *ast.GoStmt:
			entry.violations = append(entry.violations, fmt.Sprintf("%s: go", fset.Position(v.Pos())))
		case *ast.CallExpr:
			call(v.Fun, v.Pos())
		}
		return true
	}
	ast.Inspect(expression, visit)
	return entry
}

func checkTypedLeaf(t *testing.T, root string, pkg listedPackage, imp types.Importer, graph map[string]callNode, roots *[]string) []string {
	t.Helper()
	var issues []string
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range pkg.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(pkg.Dir, name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: imp}
	if _, err := conf.Check(pkg.ImportPath, fset, files, info); err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, pkg.Dir)
	owner := leaf(filepath.ToSlash(rel))
	command := strings.HasPrefix(filepath.ToSlash(rel), "cmd/")
	unitRoot := filepath.ToSlash(rel) == owner
	aliases := functionAliases(files, info)
	registers := map[string]bool{}
	if unitRoot {
		var manifest struct{ Units []struct{ Register string } }
		data, err := os.ReadFile(filepath.Join(pkg.Dir, "extension.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		for _, unit := range manifest.Units {
			registers[unit.Register] = true
		}
	}
	for _, file := range files {
		lifecycle := map[*ast.Field]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			ft, ok := n.(*ast.FuncType)
			if !ok || ft.Params == nil || len(ft.Params.List) != 3 || ft.Results == nil || len(ft.Results.List) != 1 {
				return true
			}
			typeName := func(field *ast.Field) string {
				return types.TypeString(info.TypeOf(field.Type), func(p *types.Package) string { return p.Path() })
			}
			p := ft.Params.List
			if typeName(p[0]) == "context.Context" && typeName(p[1]) == product+"/kernel/host.ResourceScope" &&
				typeName(p[2]) == product+"/kernel/host.TaskScope" && typeName(ft.Results.List[0]) == "error" {
				lifecycle[p[1]] = true
			}
			return true
		})
		for _, decl := range file.Decls {
			if globals, ok := decl.(*ast.GenDecl); ok && globals.Tok == token.VAR {
				for _, spec := range globals.Specs {
					key := fmt.Sprintf("%s package initializer at %s", pkg.ImportPath, fset.Position(spec.Pos()))
					graph[key] = bindingCalls(spec, info, fset, aliases)
					*roots = append(*roots, key)
				}
			}
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			symbol := info.Defs[fn.Name].(*types.Func).FullName()
			if unitRoot && registers[fn.Name.Name] || command && fn.Name.Name == "main" {
				*roots = append(*roots, symbol)
			}
			graph[symbol] = bindingCalls(fn.Body, info, fset, aliases)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.Field:
				if !unitRoot && !lifecycle[v] && runtimeLookup(info.TypeOf(v.Type), pkg.ImportPath, map[types.Type]bool{}) {
					issues = append(issues, architectureDiagnostic(fset.Position(v.Pos()).String(), pkg.ImportPath, "inject a narrow runtime port from backend/"+owner+"/extension.go"))
				}
			case *ast.Ident:
				f, ok := info.ObjectOf(v).(*types.Func)
				if ok {
					if why := executionViolation(f, owner); why != "" {
						issues = append(issues, architectureDiagnostic(fset.Position(v.Pos()).String(), f.FullName(), why))
					}
				}
			}
			return true
		})
	}
	return issues
}

func TestBindingAndRuntimeTypes(t *testing.T) {
	root := projectRoot(t)
	selected := packages(t, root, "-export", "./extensions/...", "./cmd/...")
	exports := map[string]string{}
	for _, p := range selected {
		exports[p.ImportPath] = p.Export
	}
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(name string) (io.ReadCloser, error) { return os.Open(exports[name]) })
	graph := map[string]callNode{}
	var registrations []string
	for _, pkg := range selected {
		if leaf(strings.TrimPrefix(pkg.ImportPath, product+"/")) != "" || strings.HasPrefix(pkg.ImportPath, product+"/cmd/") {
			for _, issue := range checkTypedLeaf(t, root, pkg, imp, graph, &registrations) {
				t.Error(issue)
			}
		}
	}
	for _, issue := range bindingProblems(graph, registrations) {
		t.Error(issue)
	}
}

func bindingProblems(graph map[string]callNode, registrations []string) []string {
	var issues []string
	for _, reg := range registrations {
		visited := map[string]bool{}
		var walk func(string)
		walk = func(symbol string) {
			if visited[symbol] {
				return
			}
			visited[symbol] = true
			node := graph[symbol]
			for _, bad := range node.violations {
				issues = append(issues, architectureDiagnostic(bad, reg+" via "+symbol, "acquire resources in the owning extension's host.Unit.Init or Start"))
			}
			for _, child := range node.calls {
				walk(child)
			}
		}
		walk(reg)
	}
	return issues
}

func TestLookupTypeAliases(t *testing.T) {
	pkg := types.NewPackage(product+"/kernel/bind", "bind")
	name := types.NewTypeName(token.NoPos, pkg, "Reader", nil)
	field := types.NewField(token.NoPos, pkg, "get", types.Typ[types.Int], false)
	reader := types.NewNamed(name, types.NewStruct([]*types.Var{field}, nil), nil)
	consumer := types.NewPackage("example.test/consumer", "consumer")
	alias := types.NewAlias(types.NewTypeName(token.NoPos, consumer, "Renamed", nil), reader)
	wrapper := types.NewNamed(types.NewTypeName(token.NoPos, consumer, "Wrapper", nil), reader.Underlying(), nil)
	for _, typ := range []types.Type{alias, types.NewPointer(alias), wrapper, types.NewSlice(wrapper)} {
		if !runtimeLookup(typ, consumer.Path(), map[types.Type]bool{}) {
			t.Errorf("missed lookup type %s", typ)
		}
	}
}

func TestViolationFixturesReportOwnerAndSymbol(t *testing.T) {
	root := projectRoot(t)
	deps := packages(t, root, "-export", "os", "context")
	exports := map[string]string{}
	for _, dep := range deps {
		exports[dep.ImportPath] = dep.Export
	}
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(p string) (io.ReadCloser, error) { return os.Open(exports[p]) })
	for _, tc := range []struct {
		input, dir string
		expected   []string
	}{
		{"registration.go", "extensions/domains/site/example", []string{"Register via", "os.ReadFile"}},
		{"runtime.go", "extensions/domains/site/example/internal/runtime", []string{"context.WithValue", "Value", "os.Getenv", "narrow runtime port"}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			checkout := t.TempDir()
			dir := filepath.Join(checkout, tc.dir)
			data, err := os.ReadFile(filepath.Join(root, "tests/arch/testdata/violations", tc.input))
			if err != nil {
				t.Fatal(err)
			}
			writeRemovalFile(t, filepath.Join(dir, tc.input), data)
			if tc.input == "registration.go" {
				writeRemovalFile(t, filepath.Join(dir, "extension.json"), []byte(`{"units":[{"register":"Register"},{"register":"RegisterDeferred"}]}`))
			}
			graph := map[string]callNode{}
			var registrars []string
			issues := checkTypedLeaf(t, checkout, listedPackage{ImportPath: product + "/" + tc.dir, Dir: dir, GoFiles: []string{tc.input}}, imp, graph, &registrars)
			issues = append(issues, bindingProblems(graph, registrars)...)
			message := strings.Join(issues, "\n")
			for _, want := range append(tc.expected, tc.input+":", "probes/extension.go", "extcatalog generate", "extcatalog check") {
				if !strings.Contains(message, want) {
					t.Fatalf("missing %q in %s", want, message)
				}
			}
			if strings.Contains(message, "RegisterDeferred") {
				t.Fatal("deferred lifecycle constructor was executed at binding", message)
			}
		})
	}
}
