package arch_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

// Walk every named v2 endpoint as it is declared, including bindings that
// are not selected in the full server edition.
func graphNeutralPorts(g gateInventory) portIssues {
	result := portIssues{}
	for _, u := range g.declarations() {
		check := func(role string, names ...string) {
			for _, name := range names {
				if supplier(name) != "" {
					result.add(u.owner, u.file, u.ID, "vendor "+role, name)
				}
			}
		}
		check("owner", u.owner, u.manifest)
		check("unit", u.ID)
		check("binding", u.Register, u.Load, u.ConfigSource, u.UnitSink, u.Settings, u.LoadMode)
		check("ordering", u.After...)
		check("ordering", u.AfterIfSelected...)
		check("configuration", u.Config...)
		route := false
		for _, c := range u.Contributes {
			route = route || c.Slot == "transport.http.routes"
		}
		for _, c := range u.Provides {
			check("capability", c.Name)
			check("binding", c.From)
		}
		for _, n := range u.Requires {
			check("requirement", n.Name)
			check("binding", n.To, n.Fallback)
			if route && (n.Name == "database.connection" || strings.HasPrefix(n.Name, "mongo.")) {
				result.add(u.owner, u.file, u.ID, "raw HTTP requirement", n.Name)
			}
		}
		for _, slots := range [][]spi.Contribution{u.Accepts, u.Contributes} {
			for _, c := range slots {
				check("slot", c.Slot)
				check("item", c.IDs...)
				check("binding", c.Factory, c.Method, c.Identity, c.OwnedMethod, c.To)
			}
		}
	}
	for _, p := range g.profiles {
		file := "extensions/catalog/" + p.ID + "/profile.json"
		check := func(key string) {
			if supplier(key) != "" {
				result.add(p.ID, file, p.ID, "vendor selection", key)
			}
		}
		check(p.ID)
		for _, id := range p.Selected {
			check(id)
		}
		for k, v := range p.Providers {
			check(k)
			check(v)
		}
	}
	return result
}

func TestNeutralPortsAndProviderNames(t *testing.T) {
	root := projectRoot(t)
	g := readGateInventory(t, root)
	issues := scanNeutralPorts(t, root)
	for k := range graphNeutralPorts(g) {
		issues[k] = true
	}
	var out []string
	for i := range issues {
		out = append(out, i.String())
	}
	slices.Sort(out)
	for _, s := range out {
		t.Error(s)
	}
	t.Logf("%d disallowed boundary findings", len(issues))
}
