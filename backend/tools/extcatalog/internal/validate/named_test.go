package validate

import (
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
)

func TestNamedBindingsResolveEveryRoleBySelector(t *testing.T) {
	unitSink := scan.Type{Code: scan.Alias("github.com/reina0721/kanri/backend/contracts/spi") + ".UnitSink"}
	v := scan.Type{Code: "string"}
	records := recordTypes{
		fields: map[string][]scan.Field{
			"leaf.Inputs":  {{Name: "Configuration", Type: v}, {Name: "Second", Type: v}, {Name: "Receiver", Type: v}, {Name: "First", Type: v}, {Name: "Owned", Type: scan.Type{Code: "leaf.SinkAlias"}}, {Name: "Submit", Type: v}},
			"leaf.Outputs": {{Name: "Second", Type: v}, {Name: "First", Type: v}},
		},
		aliases: map[string]scan.Type{"leaf.SinkAlias": unitSink},
	}
	fn := scan.Function{Name: "Bind", Params: []scan.Type{{Code: "*leaf.Inputs"}}, ParamNames: []string{"in"},
		Results: []scan.Type{{Code: "leaf.Outputs"}, {Code: "error"}}, ResultNames: []string{"result", "err"}}
	d := spi.Declaration{UnitSink: "in.Owned", Settings: "in.Configuration",
		Requires:    []spi.Need{{Name: "first", To: "in.First"}, {Name: "second", To: "in.Second"}},
		Provides:    []spi.Capability{{Name: "first", From: "result.First"}, {Name: "second", From: "result.Second"}},
		Contributes: []spi.Contribution{{Slot: "send", To: "in.Submit"}},
		Accepts:     []spi.Contribution{{Slot: "take", To: "in.Receiver"}},
	}
	b, err := namedBindings(d, fn, records)
	if err != nil {
		t.Fatal(err)
	}
	if b.Input.Code != "*leaf.Inputs" || b.Output.Code != "leaf.Outputs" || len(b.Inputs) != 6 || len(b.Outputs) != 2 {
		t.Fatalf("unexpected named shape: %+v", b)
	}
	for field, target := range b.Inputs {
		if target.Root != "in" || field != "in."+target.Field {
			t.Fatalf("input selector %s bound to %+v", field, target)
		}
	}
	for field, target := range b.Outputs {
		if target.Root != "result" || field != "result."+target.Field {
			t.Fatalf("output selector %s bound to %+v", field, target)
		}
	}
	for _, tc := range []struct {
		detail string
		mutate func(*spi.Declaration)
	}{
		{"undeclared", func(d *spi.Declaration) {
			d.UnitSink = ""
			d.Settings = ""
			d.Requires = nil
			d.Contributes = nil
			d.Accepts = nil
		}},
		{"unbound Go input fields", func(d *spi.Declaration) { d.Settings = "" }},
		{"Wrong", func(d *spi.Declaration) { d.Settings = "in.Wrong" }},
		{"wrong.Second", func(d *spi.Declaration) { d.Provides = []spi.Capability{{Name: "second", From: "wrong.Second"}} }},
		{"expected spi.UnitSink", func(d *spi.Declaration) { d.UnitSink, d.Settings = d.Settings, d.UnitSink }},
	} {
		different := d
		tc.mutate(&different)
		if _, err := namedBindings(different, fn, records); err == nil || !strings.Contains(err.Error(), tc.detail) {
			t.Errorf("%s: %v", tc.detail, err)
		}
	}
}

func TestNamedSymbolsRespectRegionSelectionBeforeBinding(t *testing.T) {
	const id = "system.jobs.runner"
	port := scan.Type{Code: scan.Alias("github.com/reina0721/kanri/backend/contracts/spi") + ".UnitSink"}
	entry := scan.Function{Name: "Bind", Params: []scan.Type{port}, ParamNames: []string{"units"}, Results: []scan.Type{{Code: "error"}}, ResultNames: []string{""}, Location: "extensions/system/jobs/extension_linux.go:3"}
	leaf := scan.Leaf{Path: "extensions/system/jobs", Manifest: spi.Manifest{Format: spi.NamedFormat, ID: "system.jobs", SPI: spi.Span{Major: 1}, Units: []spi.Declaration{{ID: id, Register: "Bind", UnitSink: "units"}}},
		Sources: []scan.Source{{File: "extensions/system/jobs/extension_linux.go", When: "linux", Functions: map[string]scan.Function{"Bind": entry}}}}
	input := scan.Inputs{Profile: spi.Profile{Format: 1, ID: "jobs", Selected: []string{id}}, Leaves: []scan.Leaf{leaf}}
	linux := scan.Region{Expr: "linux", Active: map[string]bool{"": true, "linux": true}}
	windows := scan.Region{Expr: "windows", Active: map[string]bool{"": true}}
	plan, err := PlanFor(input, linux)
	if err != nil || plan.Diagnostic != "" || plan.Units[id].Named.Inputs["units"].Type.Code != port.Code {
		t.Fatalf("linux: %s, %v", plan.Diagnostic, err)
	}
	plan, err = PlanFor(input, windows)
	if err != nil || plan.InvalidNamedBinding || !strings.Contains(plan.Diagnostic, "missing registration symbol Bind") || !strings.Contains(plan.Diagnostic, "target windows") {
		t.Fatalf("windows: %s, %v", plan.Diagnostic, err)
	}
	input.Leaves[0].Manifest.Units[0].UnitSink = "other"
	plan, err = PlanFor(input, linux)
	if err != nil || !plan.InvalidNamedBinding || !strings.Contains(plan.Diagnostic, entry.Location) || !strings.Contains(plan.Diagnostic, "other") {
		t.Fatalf("misnamed input: %s, %v", plan.Diagnostic, err)
	}
	input.Profile.Selected = nil
	plan, err = PlanFor(input, windows)
	if err != nil || plan.Diagnostic != "" || len(plan.Units) != 0 {
		t.Fatalf("unselected symbol: %s, %v", plan.Diagnostic, err)
	}
	input.Leaves[0].Manifest.Units[0].Requires = []spi.Need{{Name: "stream", Range: spi.Span{Major: 1}}}
	if _, err = PlanFor(input, windows); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatalf("invalid unselected manifest accepted: %v", err)
	}
}

func TestLocatedReceiverMethodsHaveOneItemContract(t *testing.T) {
	const id = "system.jobs.runner"
	const receiver = "leaf.Receiver"
	sig := func(name, result string, params ...string) scan.Method {
		fn := scan.Function{Name: name, Results: []scan.Type{{Code: result}}, Location: "extensions/system/jobs/extension.go:12"}
		for _, p := range params {
			fn.Params = append(fn.Params, scan.Type{Code: p})
		}
		return scan.Method{Function: fn, Pointer: true}
	}
	for _, tc := range []struct {
		name, factoryType, change, message string
		replacement                        scan.Method
	}{
		{name: "local pointer", factoryType: "*" + receiver},
		{name: "alias for local pointer", factoryType: "leaf.Alias"},
		{name: "external receiver", factoryType: "external.Access"},
		{name: "missing method", factoryType: "*" + receiver, change: "Add", message: "missing receiver method"},
		{name: "missing identity", factoryType: "*" + receiver, change: "ID", message: "missing receiver method"},
		{name: "missing owned method", factoryType: "*" + receiver, change: "AddOwned", message: "missing receiver method"},
		{name: "wrong identity result", factoryType: "*" + receiver, change: "ID", replacement: sig("ID", "bool", "int"), message: "one string result"},
		{name: "wrong owned arity", factoryType: "*" + receiver, change: "AddOwned", replacement: sig("AddOwned", "error", "int"), message: "expected 2 parameters"},
		{name: "wrong owner", factoryType: "*" + receiver, change: "AddOwned", replacement: sig("AddOwned", "error", "uint8", "int"), message: "owner string"},
		{name: "different item type", factoryType: "*" + receiver, change: "ID", replacement: sig("ID", "string", "string"), message: "item type string differs from int"},
		{name: "pointer method on value factory", factoryType: receiver, message: "no pointer receiver method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slot := spi.Contribution{Slot: "jobs", Major: 1, To: "receiver", Factory: "New", Method: "Add", Identity: "ID", OwnedMethod: "AddOwned"}
			entry := spi.Declaration{ID: id, Register: "Bind", Accepts: []spi.Contribution{slot}}
			methods := map[string]scan.Method{receiver + ".Add": sig("Add", "error", "int"), receiver + ".ID": sig("ID", "string", "int"), receiver + ".AddOwned": sig("AddOwned", "error", "string", "int")}
			if tc.change != "" {
				delete(methods, receiver+"."+tc.change)
				if tc.replacement.Name != "" {
					methods[receiver+"."+tc.change] = tc.replacement
				}
			}
			file := scan.Source{File: "extensions/system/jobs/extension.go", Methods: methods, CompleteMethods: map[string]bool{receiver: true}, Aliases: map[string]scan.Type{"leaf.Alias": {Code: "*" + receiver}}, Functions: map[string]scan.Function{
				"New":  {Name: "New", Results: []scan.Type{{Code: tc.factoryType}}},
				"Bind": {Name: "Bind", Params: []scan.Type{{Code: tc.factoryType}}, ParamNames: []string{"receiver"}, Results: []scan.Type{{Code: "error"}}, ResultNames: []string{""}},
			}}
			leaf := scan.Leaf{Path: "extensions/system/jobs", Manifest: spi.Manifest{Format: spi.NamedFormat, ID: "system.jobs", SPI: spi.Span{Major: 1}, Units: []spi.Declaration{entry}}, Sources: []scan.Source{file}}
			p, err := PlanFor(scan.Inputs{Profile: spi.Profile{Format: 1, ID: "jobs", Selected: []string{id}}, Leaves: []scan.Leaf{leaf}}, scan.Region{Active: map[string]bool{"": true}})
			if err != nil || p.InvalidNamedBinding != (tc.message != "") || (tc.message == "") != (p.Diagnostic == "") || !strings.Contains(p.Diagnostic, tc.message) || tc.message != "" && !strings.Contains(p.Diagnostic, "accepts jobs@1") {
				t.Fatalf("invalid %v, diagnostic %q, error %v", p.InvalidNamedBinding, p.Diagnostic, err)
			}
		})
	}
}
