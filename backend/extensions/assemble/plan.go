// Package assemble translates a selected product profile into a kernel plan.
package assemble

import (
	"errors"
	"fmt"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/graph"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Resolution struct {
	Order []string
	Edges []host.Edge
	Units map[string]spi.Declaration
	// Providers indexes each consumer's resolved name@major by provider unit.
	Providers map[string]map[string]string
	// Hosts indexes the sole selected receiver for each collection slot.
	Hosts map[string]string
}

func key(name string, major uint16) string { return name + "@" + strconv.Itoa(int(major)) }

func validName(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "@/\\ \t\n\r:")
}

func unique(names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" || seen[name] {
			return fmt.Errorf("empty or duplicate key %q", name)
		}
		seen[name] = true
	}
	return nil
}

func validateDeclaration(format int, d spi.Declaration) error {
	if err := d.ValidateBindings(format); err != nil {
		return err
	}
	if !validName(d.ID) || !token.IsIdentifier(d.Register) || !token.IsExported(d.Register) {
		return fmt.Errorf("invalid unit %q or register symbol %q", d.ID, d.Register)
	}
	if d.Load != "" && (!token.IsIdentifier(d.Load) || !token.IsExported(d.Load)) {
		return fmt.Errorf("invalid configuration symbol %q", d.Load)
	}
	if d.ConfigSource != "" && (!token.IsIdentifier(d.ConfigSource) || !token.IsExported(d.ConfigSource)) {
		return fmt.Errorf("invalid configuration source %q", d.ConfigSource)
	}
	var outputs, inputs []string
	for _, cap := range d.Provides {
		if !validName(cap.Name) || cap.Version.Major == 0 {
			return fmt.Errorf("invalid provided capability %q", cap.Name)
		}
		outputs = append(outputs, key(cap.Name, cap.Version.Major))
	}
	for _, need := range d.Requires {
		if !validName(need.Name) || need.Range.Major == 0 || need.Range.MinMinor > need.Range.MaxMinor {
			return fmt.Errorf("invalid required capability or version %q", need.Name)
		}
		if need.Optional != (strings.TrimSpace(need.Fallback) != "") {
			return fmt.Errorf("capability %s optional fallback must be explicit", need.Name)
		}
		inputs = append(inputs, key(need.Name, need.Range.Major))
	}
	for _, names := range [][]string{outputs, inputs, d.Config, append(slices.Clone(d.After), d.AfterIfSelected...)} {
		if err := unique(names); err != nil {
			return err
		}
	}
	for i, group := range [][]spi.Contribution{d.Contributes, d.Accepts} {
		var slots []string
		for _, s := range group {
			if s.Cardinality != "" && (i != 1 || format != spi.NamedFormat || s.Cardinality != "1" && s.Cardinality != "0..1") {
				return fmt.Errorf("slot %s: cardinality %q requires a v2 receiver and 1 or 0..1", s.Slot, s.Cardinality)
			}
			if s.Factory != "" || s.Method != "" || s.Identity != "" || s.OwnedMethod != "" {
				if i != 1 || !token.IsIdentifier(s.Factory) || !token.IsExported(s.Factory) || !token.IsIdentifier(s.Method) || !token.IsExported(s.Method) || !token.IsIdentifier(s.Identity) || !token.IsExported(s.Identity) {
					return fmt.Errorf("slot %s has invalid receiver factory or methods", s.Slot)
				}
				if s.OwnedMethod != "" && (!token.IsIdentifier(s.OwnedMethod) || !token.IsExported(s.OwnedMethod) || s.OwnedMethod == s.Method) {
					return fmt.Errorf("slot %s has invalid owned receiver method %q", s.Slot, s.OwnedMethod)
				}
			}
			if !validName(s.Slot) || s.Major == 0 {
				return fmt.Errorf("invalid contribution slot %q", s.Slot)
			}
			if err := unique(s.IDs); err != nil {
				return fmt.Errorf("slot %s: %w", s.Slot, err)
			}
			if i == 0 && s.AfterContributors {
				return fmt.Errorf("afterContributors is a receiver policy on %s", s.Slot)
			}
			if i == 1 && len(s.IDs) > 0 {
				return fmt.Errorf("item IDs belong to contributors of %s", s.Slot)
			}
			slots = append(slots, key(s.Slot, s.Major))
		}
		if err := unique(slots); err != nil {
			return err
		}
	}
	return nil
}

type sourceUnit struct {
	owner       string
	protocol    spi.Span
	declaration spi.Declaration
}
type provider struct {
	owner string
	minor uint16
}

type declarationFailure struct{ error }

func (e declarationFailure) Unwrap() error { return e.error }

// InvalidDeclarations distinguishes a malformed inventory from a valid
// inventory that cannot satisfy a particular selection.
func InvalidDeclarations(err error) bool {
	_, ok := errors.AsType[declarationFailure](err)
	return ok
}

// Resolve checks the full discovery inventory and the selected dependencies.
// It neither executes leaf code nor reads configuration.
func Resolve(profile spi.Profile, manifests []spi.Manifest) (Resolution, error) {
	r, err := resolve(profile, manifests)
	if err != nil {
		return Resolution{}, fmt.Errorf("profile %q: %w", profile.ID, err)
	}
	return r, nil
}

func resolve(p spi.Profile, manifests []spi.Manifest) (Resolution, error) {
	if p.Format != spi.Format || !validName(p.ID) {
		return Resolution{}, declarationFailure{fmt.Errorf("unsupported profile format %d or invalid profile ID", p.Format)}
	}
	available, err := inventory(manifests)
	if err != nil {
		return Resolution{}, declarationFailure{err}
	}
	return selectUnits(p, available)
}

func inventory(manifests []spi.Manifest) (map[string]sourceUnit, error) {
	owners := map[string]bool{}
	available := map[string]sourceUnit{}
	for _, m := range manifests {
		if !spi.SupportedManifestFormat(m.Format) || !validName(m.ID) || m.SPI.Major == 0 || m.SPI.MinMinor > m.SPI.MaxMinor {
			return nil, fmt.Errorf("invalid extension %q format/SPI", m.ID)
		}
		if owners[m.ID] {
			return nil, fmt.Errorf("duplicate extension %q", m.ID)
		}
		owners[m.ID] = true
		for _, d := range m.Units {
			if err := validateDeclaration(m.Format, d); err != nil {
				return nil, fmt.Errorf("extension %s unit %s: %w", m.ID, d.ID, err)
			}
			if old, ok := available[d.ID]; ok {
				return nil, fmt.Errorf("duplicate unit %q in %s and %s", d.ID, old.owner, m.ID)
			}
			if d.ID != m.ID && !strings.HasPrefix(d.ID, m.ID+".") {
				return nil, fmt.Errorf("unit %s outside extension owner %s", d.ID, m.ID)
			}
			available[d.ID] = sourceUnit{m.ID, m.SPI, d}
		}
	}
	return available, nil
}

func selectUnits(p spi.Profile, available map[string]sourceUnit) (Resolution, error) {
	r := Resolution{Units: map[string]spi.Declaration{}, Providers: map[string]map[string]string{}, Hosts: map[string]string{}}
	if err := unique(p.Selected); err != nil {
		return r, fmt.Errorf("selection: %w", err)
	}
	ids := slices.Sorted(slices.Values(p.Selected))
	var selectionErrors []error
	byKey := map[string][]provider{}
	waiting := map[string]bool{}
	single := map[string][]string{}
	required := map[string]bool{}
	for _, id := range ids {
		u, ok := available[id]
		if !ok {
			selectionErrors = append(selectionErrors, fmt.Errorf("missing selected unit %q", id))
			continue
		}
		if u.protocol.Major != spi.Major || spi.Minor < u.protocol.MinMinor || spi.Minor > u.protocol.MaxMinor {
			return r, fmt.Errorf("unit %s in %s supports SPI %d.%d..%d, host supports %d.%d", id, u.owner, u.protocol.Major, u.protocol.MinMinor, u.protocol.MaxMinor, spi.Major, spi.Minor)
		}
		d := u.declaration
		r.Units[id] = d
		r.Providers[id] = map[string]string{}
		for _, c := range d.Provides {
			k := key(c.Name, c.Version.Major)
			byKey[k] = append(byKey[k], provider{id, c.Version.Minor})
		}
		for _, s := range d.Accepts {
			k := key(s.Slot, s.Major)
			if old := r.Hosts[k]; old != "" {
				return r, fmt.Errorf("collection %s has two receivers %s and %s", k, old, id)
			}
			r.Hosts[k] = id
			waiting[k] = s.AfterContributors
			if s.Cardinality != "" {
				single[k] = nil
				required[k] = s.Cardinality == "1"
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(p.Providers)) {
		owner := p.Providers[k]
		if !slices.ContainsFunc(byKey[k], func(c provider) bool { return c.owner == owner }) {
			selectionErrors = append(selectionErrors, fmt.Errorf("choice for %s names unavailable provider %q", k, owner))
		}
	}
	type endpoints struct{ from, to string }
	edges := map[endpoints][]string{}
	edge := func(a, b, why string) { pair := endpoints{a, b}; edges[pair] = append(edges[pair], why) }
	consumed := map[string]bool{}
	for _, id := range ids {
		d := r.Units[id]
		for _, need := range d.Requires {
			k := key(need.Name, need.Range.Major)
			consumed[k] = true
			var choices []string
			for _, c := range byKey[k] {
				if (p.Providers[k] == "" || p.Providers[k] == c.owner) && c.minor >= need.Range.MinMinor && c.minor <= need.Range.MaxMinor {
					choices = append(choices, c.owner)
				}
			}
			switch len(choices) {
			case 0:
				if need.Optional && p.Providers[k] == "" {
					continue
				}
				var candidates []string
				for _, owner := range ids {
					for _, cap := range r.Units[owner].Provides {
						if cap.Name == need.Name {
							candidates = append(candidates, fmt.Sprintf("%s=%s.%d", owner, key(cap.Name, cap.Version.Major), cap.Version.Minor))
						}
					}
				}
				selectionErrors = append(selectionErrors, fmt.Errorf("consumer %s requires %s minor %d..%d, no compatible provider; candidates %v", id, k, need.Range.MinMinor, need.Range.MaxMinor, candidates))
			case 1:
				r.Providers[id][k] = choices[0]
				edge(choices[0], id, id+".requires("+k+")")
			default:
				return r, fmt.Errorf("consumer %s requires %s with ambiguous providers %v", id, k, choices)
			}
		}
		for _, pre := range d.After {
			if _, ok := r.Units[pre]; !ok {
				selectionErrors = append(selectionErrors, fmt.Errorf("unit %s requires missing predecessor %s", id, pre))
				continue
			}
			edge(pre, id, id+".after("+pre+")")
		}
		for _, pre := range d.AfterIfSelected {
			if _, ok := r.Units[pre]; ok {
				edge(pre, id, id+".afterIfSelected("+pre+")")
			}
		}
		for _, c := range d.Contributes {
			k := key(c.Slot, c.Major)
			to := r.Hosts[k]
			if to == "" {
				selectionErrors = append(selectionErrors, fmt.Errorf("unit %s orphan contribution %s: no selected receiver", id, k))
				continue
			}
			if waiting[k] {
				edge(id, to, to+".accepts("+k+")")
			}
			if _, one := single[k]; one {
				if len(c.IDs) != 1 {
					selectionErrors = append(selectionErrors, fmt.Errorf("unit %s: %s requires one declared item for %s, got %d", id, to, k, len(c.IDs)))
				}
				single[k] = append(single[k], id)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(single)) {
		owners := single[k]
		if required[k] && len(owners) != 1 {
			selectionErrors = append(selectionErrors, fmt.Errorf("unit %s requires exactly one contributor for %s, selected %v", r.Hosts[k], k, owners))
		} else if len(owners) > 1 {
			selectionErrors = append(selectionErrors, fmt.Errorf("unit %s accepts at most one contributor for %s, selected %v", r.Hosts[k], k, owners))
		}
	}
	if err := errors.Join(selectionErrors...); err != nil {
		return r, err
	}
	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		if len(byKey[k]) > 1 && !consumed[k] && p.Providers[k] == "" {
			return r, fmt.Errorf("capability %s has ambiguous selected providers %v", k, byKey[k])
		}
	}
	for pair, reasons := range edges {
		slices.Sort(reasons)
		r.Edges = append(r.Edges, host.Edge{From: pair.from, To: pair.to, Reason: strings.Join(reasons, ", ")})
	}
	slices.SortFunc(r.Edges, func(a, b host.Edge) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return strings.Compare(a.To, b.To)
	})
	order, err := graph.Sort(ids, r.Edges)
	if err != nil {
		return r, err
	}
	r.Order = order
	return r, nil
}
