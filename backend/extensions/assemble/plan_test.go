package assemble_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/bind"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func catalog(decls ...spi.Declaration) assemble.Catalog {
	c := assemble.Catalog{Profile: spi.Profile{ID: "example", Format: 1}, Bindings: map[string]assemble.Register{}, Manifests: []spi.Manifest{{Format: 1, ID: "kit", Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}}}}
	for _, d := range decls {
		d.Register = "Register"
		c.Profile.Selected = append(c.Profile.Selected, d.ID)
		c.Manifests[0].Units = append(c.Manifests[0].Units, d)
		c.Bindings[d.ID] = func(*assemble.Scope) error { return nil }
	}
	return c
}

func TestOwnedMethodIsAnOptionalReceiverPolicy(t *testing.T) {
	receiver := spi.Contribution{Slot: "items", Major: 1, Factory: "NewItems", Method: "AddItem", Identity: "ItemID", OwnedMethod: "AddOwnedItem"}
	for _, bad := range []string{"addPrivate", "AddItem", "not a symbol"} {
		slot := receiver
		slot.OwnedMethod = bad
		c := catalog(spi.Declaration{ID: "kit.host", Accepts: []spi.Contribution{slot}})
		if _, err := assemble.Resolve(c.Profile, c.Manifests); err == nil || !strings.Contains(err.Error(), "owned receiver method") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	c := catalog(spi.Declaration{ID: "kit.host", Accepts: []spi.Contribution{receiver}}, spi.Declaration{ID: "kit.caller", Contributes: []spi.Contribution{{Slot: "items", Major: 1, OwnedMethod: "SpoofOwner"}}})
	if _, err := assemble.Resolve(c.Profile, c.Manifests); err == nil || !strings.Contains(err.Error(), "receiver factory or methods") {
		t.Fatal(err)
	}
}

func TestMalformedNamedInventoryStopsBeforeApplicationCode(t *testing.T) {
	c := catalog(spi.Declaration{ID: "kit.task", UnitSink: "input.Owner", Settings: "input.Owner", Load: "Load", LoadMode: "section"})
	c.Manifests[0].Format = spi.NamedFormat
	c.NewBindings = func(*assemble.Catalog) { t.Fatal("invalid role reached binder installation") }
	_, err := assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) {
		t.Fatal("invalid role reached configuration")
		return nil, nil
	})
	if err == nil || !assemble.InvalidDeclarations(err) || !strings.Contains(err.Error(), "kit.task") || !strings.Contains(err.Error(), "input.Owner") {
		t.Fatalf("bad duplicate named binding: %v", err)
	}
	c.Manifests[0].Units[0].Settings = "input.Config"
	c.Profile.Selected = []string{"kit.absent"}
	_, err = assemble.Resolve(c.Profile, c.Manifests)
	if err == nil || assemble.InvalidDeclarations(err) || !strings.Contains(err.Error(), "missing selected unit") {
		t.Fatalf("selection must remain diagnostic: %v", err)
	}
}

func TestPreflightBeforeConfigOrConstructors(t *testing.T) {
	need := spi.Need{Name: "kit.input", Range: spi.Span{Major: 1, MinMinor: 2, MaxMinor: 5}}
	provider := spi.Declaration{ID: "kit.source", Provides: []spi.Capability{{Name: need.Name, Version: spi.Version{Major: 1, Minor: 2}}}}
	consumer := spi.Declaration{ID: "kit.task", Requires: []spi.Need{need}, Config: []string{"INPUT"}}
	for _, tc := range []struct {
		name       string
		alter      func(*assemble.Catalog)
		diagnostic string
	}{
		{"missing unit", func(c *assemble.Catalog) { c.Manifests[0].Units = c.Manifests[0].Units[1:] }, "consumer kit.task requires kit.input@1"},
		{"major", func(c *assemble.Catalog) {
			c.Manifests[0].Units[0].Provides = []spi.Capability{{Name: need.Name, Version: spi.Version{Major: 2}}}
		}, "kit.source=kit.input@2"},
		{"minor", func(c *assemble.Catalog) {
			c.Manifests[0].Units[0].Provides = []spi.Capability{{Name: need.Name, Version: spi.Version{Major: 1, Minor: 1}}}
		}, "minor 2..5"},
		{"ambiguous", func(c *assemble.Catalog) {
			d := c.Manifests[0].Units[0]
			d.ID = "kit.other"
			c.Profile.Selected = append(c.Profile.Selected, d.ID)
			c.Manifests[0].Units = append(c.Manifests[0].Units, d)
		}, "ambiguous providers"},
		{"cycle", func(c *assemble.Catalog) { c.Manifests[0].Units[0].After = []string{"kit.task"} }, "kit.input@1"},
		{"orphan", func(c *assemble.Catalog) {
			c.Manifests[0].Units[1].Contributes = []spi.Contribution{{Slot: "kit.items", Major: 1}}
		}, "orphan contribution"},
		{"SPI", func(c *assemble.Catalog) { c.Manifests[0].SPI.Major = 2 }, "SPI"},
		{"stale type signature", func(c *assemble.Catalog) { c.Signatures = nil }, "missing signature"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := catalog(provider, consumer)
			tc.alter(&c)
			calls := 0
			for k := range c.Bindings {
				c.Bindings[k] = func(*assemble.Scope) error { calls++; return nil }
			}
			_, err := assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) { calls++; return nil, nil })
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) || !strings.Contains(err.Error(), c.Profile.ID) || calls != 0 {
				t.Fatal(err, calls)
			}
		})
	}
}

type port struct{ value string }

func (p *port) Read() string { return p.value }

type narrow interface{ Read() string }

func TestSelectedBindingsConfigOrderAndSealing(t *testing.T) {
	cap := spi.Capability{Name: "example.port", Version: spi.Version{Major: 1, Minor: 2}}
	need := spi.Need{Name: cap.Name, Range: spi.Span{Major: 1, MinMinor: 2, MaxMinor: 2}}
	d := spi.Declaration{ID: "kit.first", Provides: []spi.Capability{cap}, Load: "Load"}
	second := d
	second.ID = "kit.second"
	c := catalog(d, second, spi.Declaration{ID: "kit.reader", Requires: []spi.Need{need, {Name: "clock", Range: spi.Span{Major: 1}, Optional: true, Fallback: "local"}}, Config: []string{"TEXT"}})
	c.Profile.Providers = map[string]string{"example.port@1": second.ID}
	c.Signatures = map[string][]bind.Slot{}
	c.Loaders = map[string]func(context.Context) (assemble.Register, error){}
	var record []string
	var retained *assemble.Scope
	for _, id := range []string{d.ID, second.ID} {
		delete(c.Bindings, id)
		c.Signatures[id] = []bind.Slot{bind.NewKey[*port](cap.Name, 1).Slot()}
		c.Loaders[id] = func(context.Context) (assemble.Register, error) {
			record = append(record, "load "+id)
			return func(s *assemble.Scope) error {
				record = append(record, "bind "+id)
				return assemble.Provide(s, cap.Name, 1, &port{id})
			}, nil
		}
	}
	c.Bindings["kit.reader"] = func(s *assemble.Scope) error {
		record = append(record, "bind reader")
		retained = s
		v, err := assemble.Require[*port](s, cap.Name, 1)
		if err != nil {
			return err
		}
		var view narrow = v
		if view.Read() != second.ID {
			t.Fatal(view.Read())
		}
		if _, ok, err := assemble.Optional[*port](s, "clock", 1); err != nil || ok {
			t.Fatal(ok, err)
		}
		if text, ok := s.Lookup("TEXT"); !ok || text != "fixture" {
			t.Fatal(text, ok)
		}
		return s.Add(host.Unit{ID: "kit.reader"})
	}
	plan, err := assemble.Build(t.Context(), c, func(_ context.Context, keys []string) (map[string]string, error) {
		if !slices.Equal(keys, []string{"TEXT"}) {
			t.Fatal(keys)
		}
		record = append(record, "load text")
		return map[string]string{"TEXT": "fixture", "OTHER": "private"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Units) != 3 || len(plan.Edges) != 1 || plan.Edges[0].From != second.ID {
		t.Fatal(plan)
	}
	if !slices.Equal(record, []string{"load text", "load kit.first", "load kit.second", "bind kit.first", "bind kit.second", "bind reader"}) {
		t.Fatal(record)
	}
	if _, err := assemble.Require[*port](retained, cap.Name, 1); err == nil {
		t.Fatal("retained view accepted access")
	}
}

func TestPassiveContributionAndHTTPIndependentPlan(t *testing.T) {
	decl := spi.Contribution{Slot: "test.files", Major: 1}
	contributor := decl
	contributor.IDs = []string{"sample"}
	c := catalog(spi.Declaration{ID: "kit.reader", Contributes: []spi.Contribution{contributor}, After: []string{"kit.receiver"}}, spi.Declaration{ID: "kit.receiver", Accepts: []spi.Contribution{decl}})
	var received []int
	c.Bindings["kit.reader"] = func(s *assemble.Scope) error {
		return assemble.Contribute(s, "test.files", 1, "sample", 42, func(v int) error { received = append(received, v); return nil })
	}
	plan, err := assemble.Build(t.Context(), c, nil)
	if err != nil || len(plan.Edges) != 1 || !slices.Equal(received, []int{42}) {
		t.Fatal(plan, received, err)
	}
	c.Bindings["kit.reader"] = func(*assemble.Scope) error { return nil }
	if _, err = assemble.Build(t.Context(), c, nil); err == nil || !strings.Contains(err.Error(), "did not contribute") {
		t.Fatal(err)
	}
	c.Manifests[0].Units[1].Accepts[0].AfterContributors = true
	if _, err = assemble.Resolve(c.Profile, c.Manifests); err == nil || !strings.Contains(err.Error(), "test.files@1") {
		t.Fatal("missing labelled entrypoint readiness cycle", err)
	}
}

func TestFailedOrUnauthorizedBindingSealsAllViews(t *testing.T) {
	c := catalog(spi.Declaration{ID: "kit.x"})
	var leaked assemble.Scope
	c.Bindings["kit.x"] = func(s *assemble.Scope) error { leaked = *s; s.Config("PRIVATE"); return nil }
	_, err := assemble.Build(t.Context(), c, nil)
	if err == nil || !strings.Contains(err.Error(), "undeclared configuration key") {
		t.Fatal(err)
	}
	if err := leaked.Add(host.Unit{ID: "kit.x"}); err == nil || !strings.Contains(err.Error(), "sealed") {
		t.Fatal(err)
	}
	c.Manifests[0].Units[0].Config = []string{"OPEN"}
	_, err = assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) {
		return nil, errors.New("private-secret-value")
	})
	if err == nil || strings.Contains(err.Error(), "private-secret-value") {
		t.Fatal(err)
	}
}

func TestFailedConstructorDoesNotExposeItsPanicOrRetainScope(t *testing.T) {
	c := catalog(spi.Declaration{ID: "kit.stage"})
	var retained *assemble.Scope
	c.Bindings["kit.stage"] = func(s *assemble.Scope) error { retained = s; panic("private-value") }
	_, err := assemble.Build(t.Context(), c, nil)
	if err == nil || !strings.Contains(err.Error(), "register unit kit.stage") || !strings.Contains(err.Error(), "panicked") || strings.Contains(err.Error(), "private-value") {
		t.Fatal(err)
	}
	if err := retained.Add(host.Unit{ID: "kit.stage"}); err == nil {
		t.Fatal("constructor panic left a live binding facet")
	}
}

type brokenConfigError struct{}

func (brokenConfigError) Error() string { panic("private diagnostic") }
func (brokenConfigError) Is(error) bool { panic("private classification") }

func TestOpaqueConfigErrorsOnlyReportOwner(t *testing.T) {
	d := spi.Declaration{ID: "kit.stage", Load: "Parse", Config: []string{"MODE"}}
	for _, failure := range []error{brokenConfigError{}, (*configport.FieldError)(nil), &configport.FieldError{Field: "undeclared-secret"}} {
		c := catalog(d)
		c.Bindings = nil
		c.SectionLoaders = map[string]assemble.SectionLoader{
			d.ID: func(context.Context, configport.Section) (assemble.Register, error) { return nil, failure },
		}
		_, err := assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) { return nil, nil })
		owner, field, ok := assemble.ConfigurationLocation(err)
		if !ok || owner != d.ID || field != "" {
			t.Fatal("configuration failure escaped the owner boundary")
		}
	}
}

func TestSectionsComeFromOneSnapshotBeforeAnyConstructor(t *testing.T) {
	for _, scenario := range []string{"success", "bad second section", "duplicate source"} {
		t.Run(scenario, func(t *testing.T) {
			first := spi.Declaration{ID: "kit.first", ConfigSource: "Source", Load: "Parse", Config: []string{"FIRST"}}
			second := spi.Declaration{ID: "kit.second", Load: "Parse", Config: []string{"SECOND"}}
			if scenario == "duplicate source" {
				second.ConfigSource = "OtherSource"
			}
			c := catalog(first, second)
			c.Bindings = nil
			var events []string
			c.Source = func(_ context.Context, keys []string) (map[string]string, error) {
				events = append(events, "source")
				if !slices.Equal(keys, []string{"FIRST", "SECOND"}) {
					t.Fatal(keys)
				}
				return map[string]string{"FIRST": "a", "SECOND": "b", "UNSELECTED": "private"}, nil
			}
			c.SectionLoaders = map[string]assemble.SectionLoader{}
			for _, input := range []struct{ id, key, value, other string }{
				{first.ID, "FIRST", "a", "SECOND"}, {second.ID, "SECOND", "b", "FIRST"},
			} {
				c.SectionLoaders[input.id] = func(_ context.Context, s configport.Section) (assemble.Register, error) {
					events = append(events, "parse "+input.key)
					value, ok := s.Lookup(input.key)
					_, foreign := s.Lookup(input.other)
					_, unselected := s.Lookup("UNSELECTED")
					if !ok || value != input.value || foreign || unselected {
						t.Fatal("unexpected section for", input.id)
					}
					if input.id == second.ID && scenario == "bad second section" {
						return nil, &configport.FieldError{Field: input.key}
					}
					return func(*assemble.Scope) error { events = append(events, "bind "+input.key); return nil }, nil
				}
			}
			plan, err := assemble.Build(t.Context(), c, nil)
			want := []string{"source", "parse FIRST", "parse SECOND"}
			switch scenario {
			case "duplicate source":
				want = nil
				if err == nil || !strings.Contains(err.Error(), first.ID) || !strings.Contains(err.Error(), second.ID) {
					t.Fatal(err)
				}
			case "bad second section":
				if err == nil || !strings.Contains(err.Error(), second.ID) || !strings.Contains(err.Error(), "SECOND") || len(plan.Units) != 0 {
					t.Fatal(plan, err)
				}
			default:
				want = append(want, "bind FIRST", "bind SECOND")
				if err != nil || len(plan.Units) != 2 {
					t.Fatal(plan, err)
				}
			}
			if !slices.Equal(events, want) {
				t.Fatalf("got %v, want %v", events, want)
			}
		})
	}
}

func TestDeferredValidationCanIdentifyOnlyTheIssuingSectionsDeclaredFields(t *testing.T) {
	d := spi.Declaration{ID: "kit.report", Load: "Prepare", Config: []string{"HOURS"}}
	for _, tc := range []struct{ input, field string }{{"HOURS", "HOURS"}, {"undeclared-private", ""}} {
		c := catalog(d)
		c.Bindings = nil
		c.SectionLoaders = map[string]assemble.SectionLoader{d.ID: func(_ context.Context, section configport.Section) (assemble.Register, error) {
			failure := configport.InvalidField(section, tc.input)
			return func(*assemble.Scope) error { return failure }, nil
		}}
		_, err := assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) { return nil, nil })
		owner, field, ok := assemble.ConfigurationLocation(err)
		if err == nil || !ok || owner != d.ID || field != tc.field || strings.Contains(err.Error(), "undeclared-private") {
			t.Fatalf("unexpected deferred configuration location: %v", err)
		}
	}
}
