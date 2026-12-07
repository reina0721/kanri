package emit

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/validate"
)

// The rendered selection covers the profile, manifest literals, binding code and
// diagnostics. Follow the selected Go signatures as well: a named alias may
// keep the same spelling while its underlying contract changes.
func selectionDigest(input scan.Inputs, region scan.Region, plan validate.Plan, rendered []byte) (string, error) {
	type definition struct {
		When string
		Type scan.Type
	}
	type signature struct {
		When string
		Func scan.Function
	}
	allTypes := map[string]definition{}
	typeMethods := map[string]map[string]scan.Method{}
	functions := map[string]signature{}
	for _, leaf := range input.Leaves {
		if !region.Active[leaf.Build] {
			continue
		}
		for _, src := range leaf.Sources {
			if !region.Active[src.When] {
				continue
			}
			when := leaf.Build + "/" + src.When
			for name, typ := range src.Definitions {
				allTypes[name] = definition{when, typ}
			}
			for key, method := range src.Methods {
				receiver := key[:strings.LastIndexByte(key, '.')]
				if typeMethods[receiver] == nil {
					typeMethods[receiver] = map[string]scan.Method{}
				}
				typeMethods[receiver][key] = method
			}
			if path.Dir(src.File) == leaf.Path {
				for name, fn := range src.Functions {
					functions[leaf.Import+"."+name] = signature{when, fn}
				}
			}
		}
	}
	selectedFns := map[string]signature{}
	selectedTypes := map[string]definition{}
	selectedMethods := map[string]scan.Method{}
	var pending []string
	visitFunc := func(fn scan.Function) {
		for _, typ := range fn.Params {
			pending = append(pending, typ.References...)
		}
		for _, typ := range fn.Results {
			pending = append(pending, typ.References...)
		}
	}
	for _, unit := range plan.Units {
		d := unit.Declaration
		names := []string{d.Register, d.Load, d.ConfigSource}
		for _, slot := range d.Accepts {
			names = append(names, slot.Factory)
		}
		for _, name := range names {
			key := unit.Import + "." + name
			if fn, ok := functions[key]; ok {
				selectedFns[key] = fn
				visitFunc(fn.Func)
			}
		}
	}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		def, found := allTypes[name]
		if _, seen := selectedTypes[name]; !found || seen {
			continue
		}
		selectedTypes[name] = def
		pending = append(pending, def.Type.References...)
		for key, method := range typeMethods[name] {
			selectedMethods[key] = method
			visitFunc(method.Function)
		}
	}
	h := sha256.New()
	fmt.Fprintln(h, namedSchema)
	h.Write(rendered)
	// encoding/json sorts map keys so file discovery order cannot change the digest.
	err := json.NewEncoder(h).Encode([]any{selectedFns, selectedTypes, selectedMethods, plan.Resolution.Providers, plan.Resolution.Hosts})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}
