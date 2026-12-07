package validate

import (
	"fmt"
	"maps"
	"path"
	"reflect"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
)

type Unit struct {
	Declaration      spi.Declaration
	Import           string
	Register         scan.Function
	Sink             bool
	ScopedConfig     bool
	DependencyFields []scan.Field
	Named            *NamedBindings
}

type Plan struct {
	Profile    spi.Profile
	Manifests  []spi.Manifest
	Units      map[string]Unit
	Resolution assemble.Resolution
	Diagnostic string
	// A located v2 symbol violates its declared Go ABI on this target.
	InvalidNamedBinding bool
}

// PlanFor evaluates only metadata and signatures; leaf code never runs in the tool.
func PlanFor(input scan.Inputs, region scan.Region) (Plan, error) {
	p := Plan{Profile: input.Profile, Units: map[string]Unit{}}
	selected := map[string]bool{}
	for _, id := range input.Profile.Selected {
		selected[id] = true
	}
	var available []spi.Manifest
	var sourceOwner string
	for _, leaf := range input.Leaves {
		if !region.Active[leaf.Build] {
			continue
		}
		symbols := map[string]scan.Function{}
		files := map[string]string{}
		records := recordTypes{fields: map[string][]scan.Field{}, issues: map[string]string{}, aliases: map[string]scan.Type{},
			methods: map[string]scan.Method{}, completeMethods: map[string]bool{}}
		for _, src := range leaf.Sources {
			if !region.Active[src.When] {
				continue
			}
			dir := path.Dir(src.File)
			for _, name := range src.Names {
				key := dir + "/" + name
				if old, ok := files[key]; ok {
					return p, fmt.Errorf("duplicate active symbol %s in %s and %s", name, old, src.File)
				}
				files[key] = src.File
			}
			maps.Copy(records.fields, src.Records)
			maps.Copy(records.issues, src.RecordIssues)
			maps.Copy(records.aliases, src.Aliases)
			maps.Copy(records.completeMethods, src.CompleteMethods)
			for key, method := range src.Methods {
				if previous, found := records.methods[key]; found && leaf.Manifest.Format == spi.NamedFormat {
					return p, fmt.Errorf("duplicate active method %s in %s and %s", key, previous.Location, method.Location)
				}
				records.methods[key] = method
			}
			if dir == leaf.Path {
				maps.Copy(symbols, src.Functions)
			}
		}
		m := leaf.Manifest
		available = append(available, m)
		m.Units = nil
		for _, d := range leaf.Manifest.Units {
			if !selected[d.ID] {
				continue
			}
			m.Units = append(m.Units, d)
			register, ok := symbols[d.Register]
			mismatch := func(detail string) {
				if p.Diagnostic == "" {
					p.Diagnostic = fmt.Sprintf("unit %s: %s", d.ID, detail)
					if m.Format == spi.NamedFormat {
						p.Diagnostic += fmt.Sprintf(" (%s/extension.json", leaf.Path)
						if register.Location != "" {
							p.Diagnostic += ", " + register.Location
						}
						if region.Expr != "" {
							p.Diagnostic += ", target " + region.Expr
						}
						p.Diagnostic += ")"
					}
				}
			}
			abiMismatch := func(detail string, located bool) {
				if located && m.Format == spi.NamedFormat && !p.InvalidNamedBinding {
					p.InvalidNamedBinding = true
					p.Diagnostic = ""
				}
				mismatch(detail)
			}
			if !ok {
				mismatch("missing registration symbol " + d.Register)
				continue
			}
			if d.ConfigSource != "" {
				source, ok := symbols[d.ConfigSource]
				if sourceOwner != "" {
					mismatch("configuration source is also selected from " + sourceOwner)
				}
				sourceOwner = d.ID
				if !ok || len(source.Params) != 2 || len(source.Results) != 2 || source.Params[0].Code != scan.Alias("context")+".Context" || source.Params[1].Code != "[]string" || source.Results[0].Code != "map[string]string" || source.Results[1].Code != "error" {
					abiMismatch("invalid shared configuration source "+d.ConfigSource, ok)
				}
			}
			for _, slot := range d.Accepts {
				factory, ok := symbols[slot.Factory]
				if !ok || slot.Method == "" || slot.Identity == "" || len(factory.Params) != 0 || len(factory.Results) != 1 {
					detail := "missing or invalid typed receiver factory for " + slot.Slot
					if m.Format == spi.NamedFormat {
						detail += " (" + slot.Factory + ")"
					}
					abiMismatch(detail, ok)
				} else if m.Format == spi.NamedFormat {
					if err := records.validateReceiver(slot, factory); err != nil {
						abiMismatch(err.Error(), true)
					}
				}
			}
			scoped := false
			if d.Load != "" {
				loader, ok := symbols[d.Load]
				section := reflect.TypeFor[configport.Section]()
				scoped = len(loader.Params) == 2 && loader.Params[1].Code == scan.Alias(section.PkgPath())+"."+section.Name()
				if !ok || len(loader.Params) == 0 || loader.Params[0].Code != scan.Alias("context")+".Context" || (len(loader.Params) != 1 && !scoped) || len(loader.Results) != 2 || loader.Results[1].Code != "error" {
					abiMismatch("missing or invalid configuration loader "+d.Load, ok)
				}
			}
			if m.Format == spi.NamedFormat {
				if _, located := symbols[d.Load]; located && d.Load != "" && scoped != (d.LoadMode == "section") {
					abiMismatch(fmt.Sprintf("loader %s does not match loadMode %q for settings %s", d.Load, d.LoadMode, d.Settings), true)
				}
				named, err := namedBindings(d, register, records)
				if err != nil {
					abiMismatch(err.Error(), true)
				}
				p.Units[d.ID] = Unit{Declaration: d, Import: leaf.Import, Register: register, ScopedConfig: scoped, Named: named}
				continue
			}
			p.Units[d.ID] = legacyUnit(d, leaf.Import, register, scoped, records, mismatch)
		}
		if len(m.Units) > 0 {
			p.Manifests = append(p.Manifests, m)
		}
	}
	resolved, e := assemble.Resolve(input.Profile, available)
	if e != nil {
		if assemble.InvalidDeclarations(e) {
			return p, e
		}
		if !p.InvalidNamedBinding {
			p.Diagnostic = strings.TrimPrefix(e.Error(), fmt.Sprintf("profile %q: ", input.Profile.ID))
		}
	}
	p.Resolution = resolved
	return p, nil
}
