package scan

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Type struct {
	Code       string
	Imports    map[string]string
	References []string `json:"-"`
}
type Function struct {
	Name            string
	Params, Results []Type
	// Exported signatures already cover these names in the input fingerprint.
	ParamNames, ResultNames []string `json:"-"`
	Location                string   `json:"-"`
}
type Field struct {
	Name string
	Type Type
}
type Method struct {
	Function
	Pointer bool
	Issue   string
}
type Source struct {
	File, When, Package string
	Signatures          []string
	Functions           map[string]Function
	Records             map[string][]Field
	Names               []string
	Aliases             map[string]Type   `json:"-"`
	RecordIssues        map[string]string `json:"-"`
	Methods             map[string]Method `json:"-"`
	Definitions         map[string]Type   `json:"-"`
	// A named local type has a complete visible method set unless embedding
	// or an underlying named interface could supply additional methods.
	CompleteMethods map[string]bool `json:"-"`
}

func Alias(importPath string) string {
	name := regexp.MustCompile("[^a-zA-Z0-9_]").ReplaceAllString(path.Base(importPath), "_")
	sum := sha256.Sum256([]byte(importPath))
	return fmt.Sprintf("p_%s_%x", name, sum[:4])
}

func formatNode(node any) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), node); err != nil {
		panic(err)
	}
	return buf.String()
}

type Symbols struct {
	module, root string
	localNames   map[string]string
}

func (s Symbols) packageName(p string) string {
	if val, ok := s.localNames[p]; ok {
		return val
	}
	dir := ""
	if strings.HasPrefix(p, s.module+"/") {
		dir = filepath.Join(s.root, filepath.FromSlash(strings.TrimPrefix(p, s.module+"/")))
	}
	if dir != "" {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			f, e := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, parser.PackageClauseOnly)
			if e == nil {
				s.localNames[p] = f.Name.Name
				return f.Name.Name
			}
		}
	}
	name := path.Base(p)
	if n, e := strconv.Atoi(strings.TrimPrefix(name, "v")); strings.HasPrefix(name, "v") && n >= 2 && e == nil {
		name = path.Base(path.Dir(p))
	}
	return name
}

func reference(expr ast.Expr, leaf string, imports map[string]string) (Type, error) {
	copied, err := parser.ParseExpr(formatNode(expr))
	if err != nil {
		return Type{}, err
	}
	result := Type{Imports: map[string]string{}}
	add := func(p string) string { alias := Alias(p); result.Imports[alias] = p; return alias }
	var visit func(ast.Expr) error
	fields := func(list *ast.FieldList) error {
		if list != nil {
			for _, f := range list.List {
				if err := visit(f.Type); err != nil {
					return err
				}
			}
		}
		return nil
	}
	visit = func(node ast.Expr) error {
		switch n := node.(type) {
		case *ast.Ident:
			if types.Universe.Lookup(n.Name) == nil {
				n.Name = add(leaf) + "." + n.Name
				result.References = append(result.References, n.Name)
			}
		case *ast.SelectorExpr:
			qualifier, ok := n.X.(*ast.Ident)
			if !ok {
				return fmt.Errorf("unsupported type selector %s", formatNode(n))
			}
			p, ok := imports[qualifier.Name]
			if !ok {
				return fmt.Errorf("cannot resolve type qualifier %s", qualifier.Name)
			}
			qualifier.Name = add(p)
			result.References = append(result.References, qualifier.Name+"."+n.Sel.Name)
		case *ast.StarExpr:
			return visit(n.X)
		case *ast.ArrayType:
			if n.Len != nil {
				switch v := n.Len.(type) {
				case *ast.BasicLit:
				case *ast.Ident:
					if err := visit(v); err != nil {
						return err
					}
				case *ast.SelectorExpr:
					if err := visit(v); err != nil {
						return err
					}
				default:
					return fmt.Errorf("use a named public array type for bound %s", formatNode(n.Len))
				}
			}
			return visit(n.Elt)
		case *ast.MapType:
			if e := visit(n.Key); e != nil {
				return e
			}
			return visit(n.Value)
		case *ast.ChanType:
			return visit(n.Value)
		case *ast.FuncType:
			if e := fields(n.Params); e != nil {
				return e
			}
			return fields(n.Results)
		case *ast.StructType:
			return fields(n.Fields)
		case *ast.InterfaceType:
			return fields(n.Methods)
		case *ast.IndexExpr:
			if e := visit(n.X); e != nil {
				return e
			}
			return visit(n.Index)
		case *ast.IndexListExpr:
			if e := visit(n.X); e != nil {
				return e
			}
			for _, x := range n.Indices {
				if e := visit(x); e != nil {
					return e
				}
			}
		case *ast.ParenExpr:
			return visit(n.X)
		case *ast.Ellipsis:
			return fmt.Errorf("variadic registration types do not have an explicit capability cardinality")
		default:
			return fmt.Errorf("unsupported registration type %T", node)
		}
		return nil
	}
	if err := visit(copied); err != nil {
		return Type{}, err
	}
	result.Code = formatNode(copied)
	return result, nil
}

func (s Symbols) source(file string, rel string, leaf string, wanted map[string]bool, platforms Platforms, namedBindings bool) (Source, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Source{}, err
	}
	when, err := platforms.SourceCondition(filepath.Base(file), string(data))
	if err != nil {
		return Source{}, fmt.Errorf("%s: %w", rel, err)
	}
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, file, data, parser.SkipObjectResolution)
	if err != nil {
		return Source{}, err
	}
	out := Source{File: rel, Package: tree.Name.Name, When: when, Functions: map[string]Function{}}
	typePrefix := Alias(leaf) + "."
	location := func(pos token.Pos) string { return fmt.Sprintf("%s:%d", rel, fset.Position(pos).Line) }
	imports := map[string]string{}
	for _, decl := range tree.Imports {
		p, e := strconv.Unquote(decl.Path.Value)
		if e != nil {
			return Source{}, e
		}
		name := s.packageName(p)
		if decl.Name != nil {
			name = decl.Name.Name
		}
		imports[name] = p
	}
	refs := func(list *ast.FieldList) ([]Type, []string, error) {
		var values []Type
		var names []string
		if list == nil {
			return nil, nil, nil
		}
		for _, f := range list.List {
			ref, e := reference(f.Type, leaf, imports)
			if e != nil {
				return nil, nil, e
			}
			if len(f.Names) == 0 {
				values = append(values, ref)
				names = append(names, "")
			}
			for _, name := range f.Names {
				values = append(values, ref)
				names = append(names, name.Name)
			}
		}
		return values, names, nil
	}
	signature := func(name string, ft *ast.FuncType, pos token.Pos) (Function, error) {
		fn := Function{Name: name, Location: location(pos)}
		var e error
		fn.Params, fn.ParamNames, e = refs(ft.Params)
		if e == nil {
			fn.Results, fn.ResultNames, e = refs(ft.Results)
		}
		return fn, e
	}
	addMethod := func(receiver, name string, pointer bool, ft *ast.FuncType, pos token.Pos) {
		fn, e := signature(name, ft, pos)
		m := Method{Function: fn, Pointer: pointer}
		if e != nil {
			m.Issue = e.Error()
		}
		if out.Methods == nil {
			out.Methods = map[string]Method{}
		}
		out.Methods[receiver+"."+name] = m
	}
	for _, decl := range tree.Decls {
		switch n := decl.(type) {
		case *ast.FuncDecl:
			if n.Recv == nil && n.Name.IsExported() {
				out.Names = append(out.Names, n.Name.Name)
			}
			if n.Name.IsExported() {
				n.Body = nil
				out.Signatures = append(out.Signatures, formatNode(n))
				if namedBindings && n.Recv != nil && len(n.Recv.List) == 1 {
					expr := n.Recv.List[0].Type
					ptr, pointer := expr.(*ast.StarExpr)
					if pointer {
						expr = ptr.X
					}
					if receiver, ok := expr.(*ast.Ident); ok {
						addMethod(typePrefix+receiver.Name, n.Name.Name, pointer, n.Type, n.Pos())
					}
				}
			}
			if wanted[n.Name.Name] && n.Recv == nil {
				if n.Type.TypeParams != nil {
					return Source{}, fmt.Errorf("%s: generic register symbol %s needs a concrete wrapper", rel, n.Name)
				}
				fn, e := signature(n.Name.Name, n.Type, n.Pos())
				if e != nil {
					return Source{}, fmt.Errorf("%s %s: %w", rel, n.Name, e)
				}
				if _, ok := out.Functions[n.Name.Name]; ok {
					return Source{}, fmt.Errorf("%s: duplicate symbol %s", rel, n.Name)
				}
				out.Functions[n.Name.Name] = fn
			}
		case *ast.GenDecl:
			if n.Tok == token.TYPE {
				for _, spec := range n.Specs {
					named := spec.(*ast.TypeSpec)
					recordName := typePrefix + named.Name.Name
					if namedBindings {
						underlying, err := reference(named.Type, leaf, imports)
						if err != nil || named.TypeParams != nil {
							underlying.Code = formatNode(named)
						} else if named.Assign.IsValid() {
							underlying.Code = "= " + underlying.Code
						}
						if out.Definitions == nil {
							out.Definitions = make(map[string]Type)
						}
						out.Definitions[recordName] = underlying
					}
					if namedBindings && !named.Assign.IsValid() && named.TypeParams == nil {
						var fields *ast.FieldList
						complete := true
						switch t := named.Type.(type) {
						case *ast.InterfaceType:
							fields = t.Methods
							for _, field := range fields.List {
								if ft, ok := field.Type.(*ast.FuncType); ok && len(field.Names) == 1 && field.Names[0].IsExported() {
									addMethod(recordName, field.Names[0].Name, false, ft, field.Pos())
								}
							}
						case *ast.StructType:
							fields = t.Fields
						case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr, *ast.ParenExpr:
							complete = false
						}
						if fields != nil {
							for _, field := range fields.List {
								if len(field.Names) == 0 {
									complete = false
								}
							}
						}
						if out.CompleteMethods == nil {
							out.CompleteMethods = map[string]bool{}
						}
						out.CompleteMethods[recordName] = complete
					}
					if named.Name.IsExported() {
						out.Names = append(out.Names, named.Name.Name)
						if named.Assign.IsValid() && named.TypeParams == nil {
							if t, e := reference(named.Type, leaf, imports); e == nil {
								if out.Aliases == nil {
									out.Aliases = map[string]Type{}
								}
								out.Aliases[recordName] = t
							}
						}
						// v1 continues to see the original exported fields in declaration order.
						if fields, ok := named.Type.(*ast.StructType); ok && named.TypeParams == nil {
							var record []Field
							var issue string
							for _, f := range fields.Fields.List {
								if len(f.Names) == 0 {
									issue = fmt.Sprintf("%s: embedded field %s", location(f.Pos()), formatNode(f.Type))
								}
								for _, name := range f.Names {
									if name.IsExported() {
										t, e := reference(f.Type, leaf, imports)
										if e == nil {
											record = append(record, Field{name.Name, t})
										} else {
											issue = fmt.Sprintf("%s: field %s: %v", location(f.Pos()), name.Name, e)
										}
									} else {
										issue = fmt.Sprintf("%s: unexported field %s", location(f.Pos()), name.Name)
									}
								}
							}
							if len(record) > 0 {
								if out.Records == nil {
									out.Records = map[string][]Field{}
								}
								out.Records[recordName] = record
							}
							if issue != "" {
								if out.RecordIssues == nil {
									out.RecordIssues = map[string]string{}
								}
								out.RecordIssues[recordName] = issue
							}
						}
					}
					out.Signatures = append(out.Signatures, formatNode(spec))
				}
			}
			if n.Tok == token.VAR || n.Tok == token.CONST {
				for _, spec := range n.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						if name.IsExported() {
							out.Names = append(out.Names, name.Name)
						}
					}
				}
			}
		}
	}
	// Imported type names are part of a public signature. Body-only imports
	// need not perturb a catalogue when implementation details change.
	var used []string
	for name, p := range imports {
		for _, sig := range out.Signatures {
			if strings.Contains(sig, name+".") {
				used = append(used, name+"="+p)
				break
			}
		}
	}
	out.Signatures = append(out.Signatures, used...)
	sort.Strings(out.Signatures)
	sort.Strings(out.Names)
	return out, nil
}
