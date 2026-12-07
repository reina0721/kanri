package emit

import (
	"fmt"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/validate"
	"strings"
)

// The v1 archive assigns register results in declared order.
func legacyResult(u validate.Unit, index int) scan.Type { return u.Register.Results[index] }

func (w *writer) legacyCall(p validate.Plan, u validate.Unit, leaf string) error {
	d := u.Declaration
	var args []string
	if u.Sink {
		args = append(args, "s")
	}
	if d.Load != "" {
		args = append(args, "cfg")
	}
	for _, slot := range d.Contributes {
		args = append(args, w.contributionView(slot, d.ID))
	}
	for _, slot := range d.Accepts {
		c := w.collections[fmt.Sprintf("%s@%d", slot.Slot, slot.Major)]
		args = append(args, c.local+"()")
	}
	var dependencies []string
	for i, need := range d.Requires {
		var param string
		if u.DependencyFields == nil {
			param = w.ref(u.Register.Params[len(args)])
		} else {
			param = w.ref(u.DependencyFields[i].Type)
		}
		name := fmt.Sprintf("input%d", i)
		owner := p.Resolution.Providers[d.ID][fmt.Sprintf("%s@%d", need.Name, need.Range.Major)]
		if owner == "" {
			w.line("var %s %s", name, param)
		} else {
			provider := p.Units[owner]
			provided, err := outputType(provider, need.Name, need.Range.Major)
			if err != nil {
				return err
			}
			typ := w.ref(provided)
			w.line("value%d,err:=assemble.Require[%s](s,%q,%d)", i, typ, need.Name, need.Range.Major)
			w.line("if err!=nil{return err}")
			w.line("var %s %s = value%d", name, param, i)
		}
		if u.DependencyFields == nil {
			args = append(args, name)
		} else {
			dependencies = append(dependencies, u.DependencyFields[i].Name+": "+name)
		}
	}
	if u.DependencyFields != nil {
		typ := w.ref(u.Register.Params[len(args)])
		if strings.HasPrefix(typ, "*") {
			typ = "&" + strings.TrimPrefix(typ, "*")
		}
		args = append(args, typ+"{"+strings.Join(dependencies, ",")+"}")
	}
	call := fmt.Sprintf("%s.%s(%s)", leaf, d.Register, strings.Join(args, ","))
	if len(d.Provides) == 0 {
		w.line("return %s", call)
		return nil
	}
	var outputs []string
	for i := range d.Provides {
		outputs = append(outputs, fmt.Sprintf("output%d", i))
	}
	w.line("%s,err := %s", strings.Join(outputs, ","), call)
	w.line("if err!=nil{return err}")
	for i, cap := range d.Provides {
		w.line("if err:=assemble.Provide(s,%q,%d,%s);err!=nil{return err}", cap.Name, cap.Version.Major, outputs[i])
	}
	w.line("return nil")
	return nil
}
