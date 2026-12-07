package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// Action names and reference kinds enter durable audit records verbatim.
// Require literal declarations at the owner's callsite, including import aliases.
func auditDeclarations(file *ast.File, note func(token.Pos, string, string)) {
	for _, imp := range file.Imports {
		dep, _ := strconv.Unquote(imp.Path.Value)
		if dep != product+"/contracts/infra/audit" {
			continue
		}
		alias := "audit"
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		if alias == "." {
			note(imp.Pos(), "audit", "use a named import for the audit schema")
			return
		}
		calls := map[*ast.SelectorExpr]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) > 0 {
					lit, ok := call.Args[0].(*ast.BasicLit)
					calls[sel] = ok && lit.Kind == token.STRING
				}
			}
			if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Define" || sel.Sel.Name == "Ref") {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == alias && id.Obj == nil && !calls[sel] {
					note(sel.Pos(), sel.Sel.Name, "declare a static audit action or reference kind in the owning leaf; place identifiers only in typed references")
				}
			}
			return true
		})
	}
}
func TestAuditDeclarationExamples(t *testing.T) {
	for _, example := range []struct {
		body string
		bad  bool
	}{
		{`var a=ev.Define("account.create")`, false}, {`func f(input string){_=ev.Ref("account",input)}`, false},
		{`func f(input string){_=ev.Define(input)}`, true}, {`func f(input string){_=ev.Ref(input,input)}`, true}, {`var build=ev.Define`, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "owner.go", "package owner\nimport ev \""+product+"/contracts/infra/audit\"\n"+example.body, 0)
		if err != nil {
			t.Fatal(err)
		}
		notes := 0
		auditDeclarations(file, func(token.Pos, string, string) { notes++ })
		if (notes > 0) != example.bad {
			t.Fatalf("declaration %s: %d diagnostics", example.body, notes)
		}
	}
}
