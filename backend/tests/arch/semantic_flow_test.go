package arch_test

import (
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"strings"
	"unicode"
)

type textOrigin struct {
	literal, phrase, rawError, core bool
	// Symbolic sources are substituted with actual argument origins at the call site.
	valueArgs, messageArgs, detailArgs argumentSet
}

// Immutable argument sets keep summaries comparable without limiting the arity
// of functions or methods. Each byte covers eight positions.
type argumentSet string

func argumentAt(i int) argumentSet {
	words := make([]byte, 1+i/8)
	words[i/8] = 1 << uint(i%8)
	return argumentSet(words)
}

func (a argumentSet) has(i int) bool {
	return i/8 < len(a) && a[i/8]&(1<<uint(i%8)) != 0
}

func (a argumentSet) union(b argumentSet) argumentSet {
	if a == b || len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	words := make([]byte, max(len(a), len(b)))
	copy(words, a)
	for i := range len(b) {
		words[i] |= b[i]
	}
	return argumentSet(words)
}

func (a textOrigin) union(b textOrigin) textOrigin {
	return textOrigin{
		literal: a.literal || b.literal, phrase: a.phrase || b.phrase,
		rawError: a.rawError || b.rawError, core: a.core || b.core,
		valueArgs:   a.valueArgs.union(b.valueArgs),
		messageArgs: a.messageArgs.union(b.messageArgs),
		detailArgs:  a.detailArgs.union(b.detailArgs),
	}
}
func (a textOrigin) actual(args []semanticValue) textOrigin {
	result := a
	result.valueArgs = ""
	result.messageArgs = ""
	result.detailArgs = ""
	for i, arg := range args {
		if a.valueArgs.has(i) {
			result = result.union(arg.text)
		}
		if a.messageArgs.has(i) {
			result = result.union(arg.message)
		}
		if a.detailArgs.has(i) {
			result = result.union(arg.detail)
		}
	}
	return result
}

type semanticValue struct{ text, message, detail textOrigin }

func (a semanticValue) union(b semanticValue) semanticValue {
	return semanticValue{a.text.union(b.text), a.message.union(b.message), a.detail.union(b.detail)}
}
func (a semanticValue) actual(args []semanticValue) semanticValue {
	return semanticValue{a.text.actual(args), a.message.actual(args), a.detail.actual(args)}
}
func detailField(key string) bool {
	switch strings.ToLower(key) {
	case "reason", "detail", "description", "notice", "statustext", "error", "failure":
		return true
	}
	return false
}
func (v semanticValue) leaks(edge bool) bool {
	return v.message.rawError || v.detail.rawError || v.message.literal && (!edge || v.message.core) || v.detail.phrase && (!edge || v.detail.core)
}

type semanticSummary struct {
	results, mutations []semanticValue
	reverse            bool
}

func (s semanticSummary) union(n semanticSummary) (semanticSummary, bool) {
	changed := n.reverse && !s.reverse
	s.reverse = s.reverse || n.reverse
	merge := func(dst *[]semanticValue, src []semanticValue) {
		if len(*dst) < len(src) {
			*dst = append(*dst, make([]semanticValue, len(src)-len(*dst))...)
		}
		for i, v := range src {
			merged := (*dst)[i].union(v)
			if merged != (*dst)[i] {
				(*dst)[i] = merged
				changed = true
			}
		}
	}
	merge(&s.results, n.results)
	merge(&s.mutations, n.mutations)
	return s, changed
}

type semanticBody struct {
	g            *semanticGraph
	u            semanticUnit
	fn           *types.Func
	decl         *ast.FuncDecl
	sig          *types.Signature
	vars         map[types.Object]semanticValue
	aliases      map[types.Object]*types.Func
	closures     map[types.Object]*ast.FuncLit
	active       map[*ast.FuncLit]bool
	references   map[types.Object][]types.Object
	args         map[types.Object]int
	result       semanticSummary
	edge, report bool
}

func newSemanticBody(g *semanticGraph, u semanticUnit, fn *types.Func, d *ast.FuncDecl) *semanticBody {
	b := &semanticBody{
		g: g, u: u, fn: fn, decl: d, sig: fn.Signature(), edge: u.handler(fn),
		vars: map[types.Object]semanticValue{}, aliases: map[types.Object]*types.Func{},
		closures: map[types.Object]*ast.FuncLit{}, active: map[*ast.FuncLit]bool{},
		references: map[types.Object][]types.Object{}, args: map[types.Object]int{},
	}
	s := fn.Signature()
	n := s.Params().Len()
	if s.Recv() != nil {
		n++
	}
	b.result.results = make([]semanticValue, s.Results().Len())
	b.result.mutations = make([]semanticValue, n)
	param := func(v *types.Var, i int) {
		position := argumentAt(i)
		b.vars[v] = semanticValue{text: textOrigin{valueArgs: position}, message: textOrigin{messageArgs: position}, detail: textOrigin{detailArgs: position}}
		b.args[v] = i
	}
	offset := 0
	if s.Recv() != nil {
		param(s.Recv(), 0)
		offset = 1
	}
	for i := range s.Params().Len() {
		param(s.Params().At(i), i+offset)
	}
	return b
}
func (b *semanticBody) note(rule string) {
	if b.report {
		b.g.note(b.u, b.fn.FullName(), rule)
	}
}
func (b *semanticBody) variable(x ast.Expr) types.Object {
	switch x := x.(type) {
	case *ast.Ident:
		return b.u.info.ObjectOf(x)
	case *ast.IndexExpr:
		return b.variable(x.X)
	case *ast.SelectorExpr:
		return b.variable(x.X)
	case *ast.StarExpr:
		return b.variable(x.X)
	case *ast.UnaryExpr:
		return b.variable(x.X)
	case *ast.ParenExpr:
		return b.variable(x.X)
	}
	return nil
}
func (b *semanticBody) callable(e ast.Expr) *types.Func {
	if f := directCall(b.u.info, e); f != nil {
		return f
	}
	obj := b.variable(e)
	if f := b.aliases[obj]; f != nil {
		return f
	}
	return b.g.functions[globalSemanticName(obj)]
}
func (b *semanticBody) literal(e ast.Expr) *ast.FuncLit {
	if lit, ok := e.(*ast.FuncLit); ok {
		return lit
	}
	return b.closures[b.variable(e)]
}
func (b *semanticBody) invoke(lit *ast.FuncLit, args []semanticValue) semanticSummary {
	if b.active[lit] || b.fn == nil {
		return semanticSummary{}
	}
	b.active[lit] = true
	defer delete(b.active, lit)
	local := *b
	local.sig = b.u.info.TypeOf(lit).Underlying().(*types.Signature)
	local.decl = &ast.FuncDecl{Body: lit.Body}
	local.vars = maps.Clone(b.vars)
	local.args = map[types.Object]int{}
	local.result = semanticSummary{results: make([]semanticValue, local.sig.Results().Len()), mutations: make([]semanticValue, len(args))}
	for i := range local.sig.Params().Len() {
		if i < len(args) {
			local.vars[local.sig.Params().At(i)] = args[i]
			local.args[local.sig.Params().At(i)] = i
		}
	}
	result := local.run(b.report)
	for obj := range b.vars {
		b.vars[obj] = b.vars[obj].union(local.vars[obj])
	}
	b.result.reverse = b.result.reverse || result.reverse
	return result
}
func semanticString(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}
func (b *semanticBody) argsFor(c *ast.CallExpr, fn *types.Func) []semanticValue {
	var out []semanticValue
	if fn != nil && fn.Signature().Recv() != nil {
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
			if selection := b.u.info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
				out = append(out, b.eval(sel.X))
			}
		}
	}
	for _, a := range c.Args {
		out = append(out, b.eval(a))
	}
	return out
}
func (b *semanticBody) call(c *ast.CallExpr, index int) semanticValue {
	fn := b.callable(c.Fun)
	args := b.argsFor(c, fn)
	if fn == nil {
		if lit := b.literal(c.Fun); lit != nil {
			summary := b.invoke(lit, args)
			if index < len(summary.results) {
				return summary.results[index]
			}
		}
		if b.u.info.Types[c.Fun].IsType() && len(args) == 1 {
			return args[0]
		}
		return semanticValue{}
	}
	if fn.Pkg() != nil {
		dep := fn.Pkg().Path()
		if presenterPackage(dep) || (dep == product+"/contracts/transport" && fn.Name() == "ReportResult") {
			b.result.reverse = true
		}
		if dep == "fmt" && (fn.Name() == "Sprintf" || fn.Name() == "Sprint" || fn.Name() == "Sprintln") {
			if fn.Name() == "Sprintf" && len(c.Args) == 2 && constantKey(b.u.info, c.Args[0]) == "%s" && semanticString(b.u.info.TypeOf(c.Args[1])) {
				return args[1]
			}
			var out semanticValue
			for i, arg := range args {
				out.text = out.text.union(arg.text)
				t := b.u.info.TypeOf(c.Args[i])
				if t != nil && types.Implements(t, types.Universe.Lookup("error").Type().Underlying().(*types.Interface)) {
					out.text.rawError = true
				}
			}
			return out
		}
	}
	if fn.Name() == "Error" && fn.Signature().Params().Len() == 0 && fn.Signature().Results().Len() == 1 && semanticString(fn.Signature().Results().At(0).Type()) {
		return semanticValue{text: textOrigin{rawError: true}}
	}
	sum := b.g.summaries[semanticName(fn)]
	if sum.reverse {
		b.result.reverse = true
	}
	if index >= len(sum.results) {
		return semanticValue{}
	}
	return sum.results[index].actual(args)
}
func (b *semanticBody) eval(e ast.Expr) semanticValue {
	if e == nil {
		return semanticValue{}
	}
	if v := b.u.info.Types[e].Value; v != nil && v.Kind() == constant.String {
		s := constant.StringVal(v)
		return semanticValue{text: textOrigin{literal: s != "", phrase: strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r > 127 })}}
	}
	switch x := e.(type) {
	case *ast.Ident:
		obj := b.variable(x)
		return b.vars[obj].union(b.g.globals[globalSemanticName(obj)])
	case *ast.ParenExpr:
		return b.eval(x.X)
	case *ast.TypeAssertExpr:
		return b.eval(x.X)
	case *ast.UnaryExpr:
		return b.eval(x.X)
	case *ast.StarExpr:
		return b.eval(x.X)
	case *ast.BinaryExpr:
		return b.eval(x.X).union(b.eval(x.Y))
	case *ast.SelectorExpr:
		if key := globalSemanticName(b.u.info.ObjectOf(x.Sel)); key != "" {
			return b.g.globals[key]
		}
		v := b.eval(x.X)
		if messageField(x.Sel.Name) {
			return semanticValue{text: v.message}
		}
		if detailField(x.Sel.Name) {
			return semanticValue{text: v.detail}
		}
		if !semanticString(b.u.info.TypeOf(x)) {
			return v
		}
		return semanticValue{text: v.text}
	case *ast.IndexExpr:
		v := b.eval(x.X)
		if messageField(constantKey(b.u.info, x.Index)) {
			return semanticValue{text: v.message}
		}
		if detailField(constantKey(b.u.info, x.Index)) {
			return semanticValue{text: v.detail}
		}
		if !semanticString(b.u.info.TypeOf(x)) {
			return v
		}
		return semanticValue{text: v.text}
	case *ast.CallExpr:
		return b.call(x, 0)
	case *ast.CompositeLit:
		var out semanticValue
		t := semanticType(b.u.info.TypeOf(x))
		if t == nil {
			return out
		}
		shape, _ := t.Underlying().(*types.Struct)
		for i, item := range x.Elts {
			key := ""
			v := item
			if kv, ok := item.(*ast.KeyValueExpr); ok {
				v = kv.Value
				if shape != nil {
					if id, ok := kv.Key.(*ast.Ident); ok {
						key = id.Name
					}
				} else {
					key = constantKey(b.u.info, kv.Key)
				}
			} else if shape != nil && i < shape.NumFields() {
				key = shape.Field(i).Name()
			}
			value := b.eval(v)
			out.message = out.message.union(value.message)
			out.detail = out.detail.union(value.detail)
			if messageField(key) {
				out.message = out.message.union(value.text)
			}
			if detailField(key) {
				out.detail = out.detail.union(value.text)
			}
			switch t := t.Underlying().(type) {
			case *types.Map:
				if semanticString(t.Elem()) {
					out.text = out.text.union(value.text)
				}
			case *types.Array:
				if semanticString(t.Elem()) {
					out.text = out.text.union(value.text)
				}
			case *types.Slice:
				if semanticString(t.Elem()) {
					out.text = out.text.union(value.text)
				}
			}
		}
		return out
	}
	return semanticValue{}
}
func (b *semanticBody) put(lhs ast.Expr, v semanticValue) {
	obj := b.variable(lhs)
	if obj == nil {
		return
	}
	switch x := lhs.(type) {
	case *ast.SelectorExpr:
		if messageField(x.Sel.Name) {
			v = semanticValue{message: v.text}
		} else if detailField(x.Sel.Name) {
			v = semanticValue{detail: v.text}
		} else {
			v = semanticValue{message: v.message, detail: v.detail}
		}
	case *ast.IndexExpr:
		key := constantKey(b.u.info, x.Index)
		if messageField(key) {
			v = semanticValue{message: v.text}
		} else if detailField(key) {
			v = semanticValue{detail: v.text}
		} else {
			v = semanticValue{message: v.message, detail: v.detail}
		}
	}
	b.update(obj, v)
}
func (b *semanticBody) update(o types.Object, v semanticValue) {
	if o == nil {
		return
	}
	seen := map[types.Object]bool{}
	todo := []types.Object{o}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[x] {
			continue
		}
		seen[x] = true
		b.vars[x] = b.vars[x].union(v)
		if i, ok := b.args[x]; ok {
			switch x.Type().Underlying().(type) {
			case *types.Map, *types.Pointer, *types.Slice:
				b.result.mutations[i] = b.result.mutations[i].union(v)
			}
		}
		todo = append(todo, b.references[x]...)
	}
}
func (b *semanticBody) link(lhs, rhs ast.Expr) {
	l, ok := lhs.(*ast.Ident)
	if !ok {
		return
	}
	id, ok := rhs.(*ast.Ident)
	if !ok {
		return
	}
	a, c := b.u.info.ObjectOf(l), b.u.info.ObjectOf(id)
	if a == nil || c == nil || a == c {
		return
	}
	switch a.Type().Underlying().(type) {
	case *types.Map, *types.Pointer, *types.Slice:
	default:
		return
	}
	for _, x := range b.references[a] {
		if x == c {
			return
		}
	}
	b.references[a] = append(b.references[a], c)
	b.references[c] = append(b.references[c], a)
}
func (b *semanticBody) assign(left, right []ast.Expr) {
	for i, lhs := range left {
		if i < len(right) {
			b.link(lhs, right[i])
			b.put(lhs, b.eval(right[i]))
			if f := b.callable(right[i]); f != nil {
				b.aliases[b.variable(lhs)] = f
			}
			if lit := b.literal(right[i]); lit != nil {
				b.closures[b.variable(lhs)] = lit
			}
		}
		if len(right) == 1 && len(left) > 1 {
			if c, ok := right[0].(*ast.CallExpr); ok {
				b.put(lhs, b.call(c, i))
			}
		}
	}
}
func (b *semanticBody) inspect(n ast.Node) bool {
	switch x := n.(type) {
	case *ast.FuncLit:
		return false
	case *ast.AssignStmt:
		b.assign(x.Lhs, x.Rhs)
	case *ast.ValueSpec:
		left := make([]ast.Expr, len(x.Names))
		for i, id := range x.Names {
			left[i] = id
		}
		b.assign(left, x.Values)
	case *ast.Ident:
		if semanticTransport(b.u.info.Uses[x]) {
			b.result.reverse = true
		}
	case *ast.CallExpr:
		fn := b.callable(x.Fun)
		_ = b.call(x, 0)
		if fn != nil {
			sum := b.g.summaries[semanticName(fn)]
			args := b.argsFor(x, fn)
			if b.edge && writesHTTP(fn, x, b.u.info) {
				for _, v := range args {
					if v.leaks(true) || v.text.rawError || v.text.core && v.text.phrase {
						b.note("business display text or raw Error() reaches the HTTP writer")
					}
				}
			}
			actual := x.Args
			if len(args) == len(actual)+1 {
				if s, ok := x.Fun.(*ast.SelectorExpr); ok {
					actual = append([]ast.Expr{s.X}, actual...)
				}
			}
			for i, mutation := range sum.mutations {
				if i < len(actual) && mutation != (semanticValue{}) {
					b.put(actual[i], mutation.actual(args))
				}
			}
		}
	case *ast.ReturnStmt:
		rs := b.sig.Results()
		for i := range rs.Len() {
			var value semanticValue
			switch {
			case len(x.Results) == 0:
				value = b.vars[rs.At(i)]
			case len(x.Results) == 1 && rs.Len() > 1:
				if c, ok := x.Results[0].(*ast.CallExpr); ok {
					value = b.call(c, i)
				}
			case i < len(x.Results):
				value = b.eval(x.Results[i])
			}
			if !b.edge && semanticString(rs.At(i).Type()) && (value.text.literal || value.text.rawError) {
				value.text.core = true
			}
			if value.leaks(b.edge) {
				b.note("display text or raw Error() reaches a returned Message/map")
			}
			if !b.edge && semanticString(rs.At(i).Type()) && (messageField(rs.At(i).Name()) || messageField(b.fn.Name())) && (value.text.literal || value.text.rawError) {
				b.note("business operation returns display text")
			}
			if !b.edge && contextOperation(b.sig) && types.Identical(rs.At(i).Type(), types.Typ[types.String]) && (value.text.phrase || value.text.rawError) {
				b.note("context operation returns a human sentence or raw Error()")
			}
			b.result.results[i] = b.result.results[i].union(value)
		}
	}
	return true
}
func (b *semanticBody) run(report bool) semanticSummary {
	b.report = report
	// Named results and local variables are joined across branches. Iterate for
	// back edges, including assignment after a return in lexical file order.
	for {
		before := make(map[types.Object]semanticValue, len(b.vars))
		for k, v := range b.vars {
			before[k] = v
		}
		ast.Inspect(b.decl.Body, b.inspect)
		same := true
		for k, v := range b.vars {
			if v != before[k] {
				same = false
				break
			}
		}
		if same {
			break
		}
	}
	if b.edge {
		return b.result
	}
	if b.result.reverse {
		b.note("business function depends on HTTP presentation or transport result reporting")
	}
	sig := b.sig
	if isWebSignature(sig) {
		b.note("business function exposes an HTTP request, response writer or handler")
	}
	for i := range sig.Results().Len() {
		t := semanticType(sig.Results().At(i).Type())
		if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
			if presenterPackage(n.Obj().Pkg().Path()) || wireShape(n.Obj().Name()) {
				b.note("business function returns an HTTP DTO/reply")
			}
		}
		if jsonResult(t, b.u.owner) {
			b.note("business function returns a JSON-tagged record")
		}
	}
	return b.result
}
func writesHTTP(fn *types.Func, call *ast.CallExpr, info *types.Info) bool {
	if fn.Pkg() == nil {
		return false
	}
	if fn.Pkg().Path() == "encoding/json" && fn.Name() == "Encode" {
		return true
	}
	if fn.Pkg().Path() == "net/http" && fn.Name() == "Error" {
		return true
	}
	if fn.Pkg().Path() == "fmt" && strings.HasPrefix(fn.Name(), "Fprint") && len(call.Args) > 0 {
		n, ok := semanticType(info.TypeOf(call.Args[0])).(*types.Named)
		return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "net/http" && n.Obj().Name() == "ResponseWriter"
	}
	switch fn.Name() {
	case "Write", "Encode", "JSON", "WriteJSON", "Render":
		return isWebSignature(fn.Signature())
	}
	return false
}
