package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestNamedBindingConsumerAcrossFormats(t *testing.T) {
	root := wiringModule(t)
	const sourceCode = `package source
type Value string
func (v Value) Text() string { return string(v) }
type Pair struct { Replica Value; Primary Value }
func Named() (out Pair, err error) { return Pair{Primary:"A", Replica:"B"}, nil }
func Legacy() (Value, Value, error) { return "A", "B", nil }
`
	const consumerCode = `package use
import "fmt"
type Reader interface { Text() string }
type Sink interface { Add(string) error }
type Ports struct { Second Sink; Missing Reader; Replica Reader; First Sink; Primary Reader }
func Named(in *Ports) error {
	if in.Missing != nil { return fmt.Errorf("unselected provider reached fallback") }
	if err := in.First.Add(in.Primary.Text()); err != nil { return err }
	return in.Second.Add(in.Replica.Text())
}
func Legacy(first, second Sink, primary, replica Reader) error {
	return Named(&Ports{First:first, Second:second, Primary:primary, Replica:replica})
}
`
	const collectorCode = `package collector
import "fmt"
type Set struct { id, value string }
func First() *Set { return &Set{id:"first"} }
func Second() *Set { return &Set{id:"second"} }
func (*Set) Identity(string) string { return "item" }
func (s *Set) Add(value string) error { s.value=value; return nil }
type Slots struct { Replica, Primary *Set }
func Named(in Slots) error { return Legacy(in.Primary, in.Replica) }
func Legacy(first, second *Set) error {
	fmt.Printf("%s=%s %s=%s\n", first.id, first.value, second.id, second.value)
	if first.id!="first" || first.value!="A" || second.id!="second" || second.value!="B" { return fmt.Errorf("consumer rejected swapped readers") }
	return nil
}
`
	for _, tc := range []struct {
		name                                    string
		sourceV2, consumerV2, collectorV2, swap bool
	}{
		{"named endpoints in reverse order", true, true, true, false},
		{"legacy provider and receiver", false, true, false, false},
		{"legacy consumer of named output", true, false, true, false},
		{"explicitly swapped same-type output", true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := spi.Declaration{ID: "platform.source", Register: "Legacy"}
			use := spi.Declaration{ID: "domains.use", Register: "Legacy"}
			collector := spi.Declaration{ID: "system.collector", Register: "Legacy"}
			for _, pair := range []struct{ key, field, factory string }{
				{"primary", "Primary", "First"}, {"replica", "Replica", "Second"},
			} {
				key, slot := "reading."+pair.key, "writing."+strings.ToLower(pair.factory)
				provide := spi.Capability{Name: key, Version: spi.Version{Major: 1}}
				need := spi.Need{Name: key, Range: spi.Span{Major: 1}}
				give := spi.Contribution{Slot: slot, Major: 1, IDs: []string{"item"}}
				accept := spi.Contribution{Slot: slot, Major: 1, Factory: pair.factory, Method: "Add", Identity: "Identity", AfterContributors: true}
				if tc.sourceV2 {
					provide.From = "out." + pair.field
				}
				if tc.consumerV2 {
					need.To, give.To = "in."+pair.field, "in."+pair.factory
				}
				if tc.collectorV2 {
					accept.To = "in." + pair.field
				}
				source.Provides = append(source.Provides, provide)
				use.Requires = append(use.Requires, need)
				use.Contributes = append(use.Contributes, give)
				collector.Accepts = append(collector.Accepts, accept)
			}
			if tc.sourceV2 {
				slices.Reverse(source.Provides)
				if tc.swap {
					source.Provides[0].From, source.Provides[1].From = source.Provides[1].From, source.Provides[0].From
				}
			}
			if tc.consumerV2 {
				use.Requires = append(use.Requires, spi.Need{Name: "reading.optional", Range: spi.Span{Major: 1}, Optional: true, Fallback: "empty", To: "in.Missing"})
				slices.Reverse(use.Requires)
				slices.Reverse(use.Contributes)
			}
			if tc.collectorV2 {
				slices.Reverse(collector.Accepts)
			}
			for _, item := range []struct {
				dir, code string
				d         spi.Declaration
				named     bool
			}{
				{"platform/source", sourceCode, source, tc.sourceV2}, {"domains/example/use", consumerCode, use, tc.consumerV2},
				{"system/collector", collectorCode, collector, tc.collectorV2},
			} {
				format := spi.Format
				if item.named {
					format, item.d.Register = spi.NamedFormat, "Named"
				}
				base := "components/" + item.dir + "/"
				put(t, root, base+"extension.go", item.code)
				putJSON(t, root, base+"extension.json", spi.Manifest{Format: format, ID: item.d.ID, Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{item.d}})
			}
			for _, mode := range []string{"generate", "check"} {
				if err := cli(t, root, mode); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := runWiring(root)
			if tc.swap {
				if err == nil || !strings.Contains(string(raw), "first=B second=A") || !strings.Contains(string(raw), "consumer rejected swapped readers") {
					t.Fatalf("swapped reader observation: %s (%v)", raw, err)
				}
			} else if err != nil || strings.TrimSpace(string(raw)) != "first=A second=B" {
				t.Fatalf("normal reader observation: %s (%v)", raw, err)
			}
		})
	}
	// Invalid v2 selectors cannot replace the last compiled candidate.
	file := filepath.Join(root, "components/catalog/jobs/catalog_gen.go")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "components/platform/source/extension.json")
	spec, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "components/platform/source/extension.json", strings.Replace(string(spec), "out.Primary", "out.Unknown", 1))
	if err := cli(t, root, "generate"); err == nil || !strings.Contains(err.Error(), "out.Unknown") {
		t.Fatalf("wrong-selector diagnostic: %v", err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed generation altered the existing candidate", err)
	}
}
