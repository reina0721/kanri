package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestInvalidLocatedReceiverPreservesGeneratedCatalog(t *testing.T) {
	root := wiringModule(t)
	const id = "system.collector"
	profile(t, root, id)
	const base = "components/system/collector/"
	const source = `package collector
type Set struct{}
func New() *Set { return new(Set) }
func (*Set) Add(string) error { return nil }
func (*Set) AddOwned(owner string, item string) error { return nil }
func (*Set) ID(item string) string { return item }
func Bind(receiver *Set) error { return nil }
`
	put(t, root, base+"extension.go", source)
	receiver := spi.Contribution{Slot: "items", Major: 1, Factory: "New", Method: "Add", Identity: "ID", OwnedMethod: "AddOwned", To: "receiver"}
	putJSON(t, root, base+"extension.json", spi.Manifest{Format: spi.NamedFormat, ID: id, Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{{ID: id, Register: "Bind", Accepts: []spi.Contribution{receiver}}}})
	if err := cli(t, root, "generate"); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(root, "components/catalog/jobs/catalog_gen.go")
	before, err := os.ReadFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to, diagnostic string }{
		{"Add(string)", "Missing(string)", "method Add"},
		{"ID(item string) string { return item }", "ID(item string) int { return 0 }", "one string result"},
		{"owner string, item string", "owner int, item string", "owner string"},
	} {
		put(t, root, base+"extension.go", strings.Replace(source, tc.from, tc.to, 1))
		if err := cli(t, root, "generate"); err == nil || !strings.Contains(err.Error(), tc.diagnostic) || !strings.Contains(err.Error(), "items@1") {
			t.Fatalf("invalid %s accepted or misidentified: %v", tc.from, err)
		}
		after, err := os.ReadFile(catalog)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("invalid %s altered previous generation: %v", tc.from, err)
		}
	}
}

func TestExternalReceiverMethodsCheckedWithoutContributors(t *testing.T) {
	root := wiringModule(t)
	const id = "system.collector"
	profile(t, root, id)
	const base = "components/system/collector/"
	const leaf = `package collector
import "example.org/wiring/registry"
func New() *registry.Set { return new(registry.Set) }
func Bind(receiver *registry.Set) error { return nil }
`
	const receiverSource = `package registry
type Set struct{}
func (*Set) Add(string) error { return nil }
func (*Set) AddOwned(owner string, item string) error { return nil }
func (*Set) ID(item string) string { return item }
`
	slot := spi.Contribution{Slot: "items", Major: 1, Factory: "New", Method: "Add", Identity: "ID", OwnedMethod: "AddOwned", To: "receiver"}
	putJSON(t, root, base+"extension.json", spi.Manifest{Format: spi.NamedFormat, ID: id, Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{{ID: id, Register: "Bind", Accepts: []spi.Contribution{slot}}}})
	for _, tc := range []struct{ name, source, factory, diagnostic string }{
		{"valid", receiverSource, leaf, ""},
		{"missing normal method when owned method exists", strings.Replace(receiverSource, "Add(string)", "Other(string)", 1), leaf, "Add undefined"},
		{"identity has wrong result", strings.Replace(receiverSource, "string { return item }", "int { return 0 }", 1), leaf, "func(item string) int"},
		{"owned method has wrong owner type", strings.Replace(receiverSource, "owner string", "owner int", 1), leaf, "func(owner int, item string) error"},
		{"factory returns unaddressable value", receiverSource, strings.NewReplacer("*registry.Set", "registry.Set", "new(registry.Set)", "registry.Set{}").Replace(leaf), "pointer method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, root, base+"extension.go", tc.factory)
			put(t, root, "registry/registry.go", tc.source)
			if err := cli(t, root, "generate"); err != nil {
				t.Fatal(err)
			}
			output, err := runWiring(root)
			if (err == nil) != (tc.diagnostic == "") || !strings.Contains(string(output), tc.diagnostic) {
				t.Fatalf("compiler returned %v, want %q in %s", err, tc.diagnostic, output)
			}
		})
	}
}
