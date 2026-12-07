package arch_test

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Facts are limited to the operator vocabulary, its two concatenation parts
// and the finite set of expressions in the package. Map values can flow into
// a key even when their declaration and the indexing function live in other files.
type operatorFlow struct {
	info  *types.Info
	facts map[types.Object]map[string]bool
}

func (f operatorFlow) values(e ast.Expr) map[string]bool {
	if s := stringConstant(f.info, e); s != "" {
		if s == "$" || mongoOperator(s) || mongoOperator("$"+s) {
			return map[string]bool{s: true}
		}
		return nil
	}
	switch v := e.(type) {
	case *ast.Ident:
		return f.facts[f.info.ObjectOf(v)]
	case *ast.ParenExpr:
		return f.values(v.X)
	case *ast.IndexExpr:
		return f.values(v.X)
	case *ast.CallExpr:
		return f.facts[directCall(f.info, v.Fun)]
	case *ast.CompositeLit:
		result := map[string]bool{}
		for _, entry := range v.Elts {
			if kv, ok := entry.(*ast.KeyValueExpr); ok {
				entry = kv.Value
			}
			for s := range f.values(entry) {
				result[s] = true
			}
		}
		return result
	case *ast.BinaryExpr:
		if v.Op == token.ADD && f.values(v.X)["$"] {
			result := map[string]bool{}
			for s := range f.values(v.Y) {
				if mongoOperator("$" + s) {
					result["$"+s] = true
				}
			}
			return result
		}
	}
	return nil
}

func packageOperatorFlow(files []*ast.File, info *types.Info) operatorFlow {
	f := operatorFlow{info: info, facts: map[types.Object]map[string]bool{}}
	type edge struct {
		dst types.Object
		src ast.Expr
	}
	var edges []edge
	connect := func(dst types.Object, src ast.Expr) {
		if dst != nil && src != nil {
			edges = append(edges, edge{dst, src})
		}
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			var fn *types.Func
			if def, ok := decl.(*ast.FuncDecl); ok {
				fn = directCall(info, def.Name)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.FuncLit:
					// Anonymous returns belong to their own scope.
					ast.Inspect(x.Body, func(n ast.Node) bool {
						if a, ok := n.(*ast.AssignStmt); ok {
							operatorAssignments(a, info, connect)
						}
						return true
					})
					return false
				case *ast.AssignStmt:
					operatorAssignments(x, info, connect)
				case *ast.ValueSpec:
					if len(x.Names) == len(x.Values) {
						for i, id := range x.Names {
							connect(info.ObjectOf(id), x.Values[i])
						}
					}
				case *ast.ReturnStmt:
					if fn != nil && len(x.Results) == 1 {
						connect(fn, x.Results[0])
					}
				case *ast.CallExpr:
					callee := directCall(info, x.Fun)
					if callee != nil && callee.Pkg() != nil && fn != nil && callee.Pkg() == fn.Pkg() {
						params := callee.Signature().Params()
						for i, arg := range x.Args {
							if i < params.Len() {
								connect(params.At(i), arg)
							}
						}
					}
				}
				return true
			})
		}
	}
	for {
		changed := false
		for _, e := range edges {
			for s := range f.values(e.src) {
				if !f.facts[e.dst][s] {
					if f.facts[e.dst] == nil {
						f.facts[e.dst] = map[string]bool{}
					}
					f.facts[e.dst][s] = true
					changed = true
				}
			}
		}
		if !changed {
			return f
		}
	}
}

func operatorAssignments(a *ast.AssignStmt, info *types.Info, connect func(types.Object, ast.Expr)) {
	if len(a.Lhs) != len(a.Rhs) {
		return
	}
	for i, lhs := range a.Lhs {
		if idx, ok := lhs.(*ast.IndexExpr); ok {
			lhs = idx.X
		}
		if id, ok := lhs.(*ast.Ident); ok {
			connect(info.ObjectOf(id), a.Rhs[i])
		}
	}
}
