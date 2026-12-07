package validate

import (
	"fmt"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
)

// A map entry is indexed by the declaration's exact to/from selector. Its
// type is the actual Go field (or scalar), independent of declaration order.
type NamedTarget struct {
	Root, Field string
	Type        scan.Type
}

type NamedBindings struct {
	Input, Output   scan.Type
	Inputs, Outputs map[string]NamedTarget
}

type recordTypes struct {
	fields          map[string][]scan.Field
	issues          map[string]string
	aliases         map[string]scan.Type
	methods         map[string]scan.Method
	completeMethods map[string]bool
}

// Follow direct Go aliases that discovery could statically identify. The
// compiler checks type assignability at the actual binding expression.
func (r recordTypes) underlying(t scan.Type) scan.Type {
	for range len(r.aliases) {
		next, ok := r.aliases[t.Code]
		if !ok || next.Code == t.Code {
			break
		}
		t = next
	}
	return t
}

// Go aliases from outside the discovery inventory and nested types are
// checked by the generated method values in their real package context.
func (r recordTypes) incompatible(a, b scan.Type) bool {
	identity := func(t scan.Type) (string, bool) {
		code := r.underlying(t).Code
		switch code {
		case "byte":
			code = "uint8"
		case "rune":
			code = "int32"
		case "any":
			code = "interface{}"
		}
		_, local := r.completeMethods[code]
		return code, local || types.Universe.Lookup(code) != nil || code == "interface{}"
	}
	x, xKnown := identity(a)
	y, yKnown := identity(b)
	if x == y {
		return false
	}
	if xKnown && yKnown {
		return true
	}
	// These unnamed kinds cannot be identical to a predeclared string or
	// error in a function signature. Unscanned named aliases still can.
	return (y == "string" || y == "error") && strings.ContainsAny(x, "[]*{}(")
}

func (r recordTypes) validateReceiver(slot spi.Contribution, factory scan.Function) error {
	t := r.underlying(factory.Results[0])
	pointer := strings.HasPrefix(t.Code, "*")
	receiver := r.underlying(scan.Type{Code: strings.TrimPrefix(t.Code, "*")}).Code
	var item scan.Type
	for _, contract := range []struct {
		role, name, result string
		params             int
	}{
		{"method", slot.Method, "error", 1},
		{"identity", slot.Identity, "string", 1},
		{"ownedMethod", slot.OwnedMethod, "error", 2},
	} {
		if contract.name == "" {
			continue
		}
		method, found := r.methods[receiver+"."+contract.name]
		description := fmt.Sprintf("accepts %s@%d %s %s on factory %s (%s)", slot.Slot, slot.Major, contract.role, contract.name, factory.Name, factory.Results[0].Code)
		if !found {
			if r.completeMethods[receiver] {
				return fmt.Errorf("%s: missing receiver method", description)
			}
			continue
		}
		if method.Pointer && !pointer {
			return fmt.Errorf("%s at %s: factory value has no pointer receiver method", description, method.Location)
		}
		if method.Issue != "" {
			return fmt.Errorf("%s at %s: %s", description, method.Location, method.Issue)
		}
		if len(method.Params) != contract.params || len(method.Results) != 1 || r.incompatible(method.Results[0], scan.Type{Code: contract.result}) {
			return fmt.Errorf("%s at %s: expected %d parameters and one %s result", description, method.Location, contract.params, contract.result)
		}
		if contract.params == 2 && r.incompatible(method.Params[0], scan.Type{Code: "string"}) {
			return fmt.Errorf("%s at %s: first parameter must be the submitting owner string", description, method.Location)
		}
		t := method.Params[contract.params-1]
		if item.Code != "" && r.incompatible(t, item) {
			return fmt.Errorf("%s at %s: item type %s differs from %s", description, method.Location, t.Code, item.Code)
		}
		if item.Code == "" {
			item = t
		}
	}
	return nil
}

type bindingRole struct{ selector, description string }

func namedBindings(d spi.Declaration, fn scan.Function, records recordTypes) (*NamedBindings, error) {
	var inputs, outputs []bindingRole
	for _, n := range d.Requires {
		inputs = append(inputs, bindingRole{n.To, fmt.Sprintf("requires %s@%d", n.Name, n.Range.Major)})
	}
	for _, c := range d.Contributes {
		inputs = append(inputs, bindingRole{c.To, fmt.Sprintf("contributes %s@%d", c.Slot, c.Major)})
	}
	for _, c := range d.Accepts {
		inputs = append(inputs, bindingRole{c.To, fmt.Sprintf("accepts %s@%d", c.Slot, c.Major)})
	}
	if d.UnitSink != "" {
		inputs = append(inputs, bindingRole{d.UnitSink, "unitSink"})
	}
	if d.Settings != "" {
		inputs = append(inputs, bindingRole{d.Settings, "settings"})
	}
	for _, c := range d.Provides {
		outputs = append(outputs, bindingRole{c.From, fmt.Sprintf("provides %s@%d", c.Name, c.Version.Major)})
	}
	b := new(NamedBindings)
	if len(fn.Results) == 0 || fn.Results[len(fn.Results)-1].Code != "error" {
		return nil, fmt.Errorf("register %s must finish with error", fn.Name)
	}
	var err error
	b.Input, b.Inputs, err = records.bind("input", inputs, fn.Params, fn.ParamNames)
	if err != nil {
		return nil, err
	}
	if len(fn.ResultNames) != len(fn.Results) {
		return nil, fmt.Errorf("register %s lacks result metadata", fn.Name)
	}
	b.Output, b.Outputs, err = records.bind("output", outputs, fn.Results[:len(fn.Results)-1], fn.ResultNames[:len(fn.ResultNames)-1])
	if err != nil {
		return nil, err
	}
	if d.UnitSink != "" {
		want := reflect.TypeFor[spi.UnitSink]()
		actual := b.Inputs[d.UnitSink].Type
		if records.underlying(actual).Code != scan.Alias(want.PkgPath())+"."+want.Name() {
			return nil, fmt.Errorf("unitSink %s has type %s, expected spi.UnitSink", d.UnitSink, actual.Code)
		}
	}
	return b, nil
}

func (r recordTypes) bind(direction string, roles []bindingRole, types []scan.Type, names []string) (scan.Type, map[string]NamedTarget, error) {
	var zero scan.Type
	if len(roles) == 0 {
		if len(types) != 0 {
			return zero, nil, fmt.Errorf("register has undeclared %s: %v", direction, names)
		}
		return zero, nil, nil
	}
	if len(types) != 1 || len(names) != 1 || names[0] == "" || names[0] == "_" {
		return zero, nil, fmt.Errorf("%s %s requires one named Go %s, got %v", roles[0].description, roles[0].selector, direction, names)
	}
	root, typ := names[0], types[0]
	endpoints := make(map[string]NamedTarget, len(roles))
	if len(roles) == 1 && roles[0].selector == root {
		endpoints[root] = NamedTarget{Root: root, Type: typ}
		return typ, endpoints, nil
	}
	firstRoot, _, dotted := strings.Cut(roles[0].selector, ".")
	if firstRoot != root || !dotted {
		return zero, nil, fmt.Errorf("%s selector %s does not match Go %s %s", roles[0].description, roles[0].selector, direction, root)
	}
	recordName := strings.TrimPrefix(typ.Code, "*")
	// A directly declared struct alias has both a record and an anonymous
	// underlying type. Use its named record so generated literals stay legal.
	for range len(r.aliases) {
		if r.fields[recordName] != nil || r.issues[recordName] != "" {
			break
		}
		next, ok := r.aliases[recordName]
		if !ok {
			break
		}
		if strings.HasPrefix(next.Code, "*") && !strings.HasPrefix(typ.Code, "*") {
			typ = next
		}
		recordName = strings.TrimPrefix(next.Code, "*")
	}
	if issue := r.issues[recordName]; issue != "" {
		return zero, nil, fmt.Errorf("%s %s: %s", direction, root, issue)
	}
	fields := r.fields[recordName]
	if len(fields) == 0 {
		return zero, nil, fmt.Errorf("%s selector %s needs a concrete exported record, got %s", roles[0].description, roles[0].selector, typ.Code)
	}
	remaining := make(map[string]scan.Type, len(fields))
	for _, f := range fields {
		remaining[f.Name] = f.Type
	}
	for _, role := range roles {
		name, field, dotted := strings.Cut(role.selector, ".")
		t, ok := remaining[field]
		if name != root || !dotted || !ok {
			return zero, nil, fmt.Errorf("%s selector %s is not an available field of %s %s (%s); remaining %v", role.description, role.selector, direction, root, typ.Code, slices.Sorted(maps.Keys(remaining)))
		}
		endpoints[role.selector] = NamedTarget{Root: root, Field: field, Type: t}
		delete(remaining, field)
	}
	if len(remaining) != 0 {
		return zero, nil, fmt.Errorf("unbound Go %s fields on %s: %v", direction, root, slices.Sorted(maps.Keys(remaining)))
	}
	return typ, endpoints, nil
}
