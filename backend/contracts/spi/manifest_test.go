package spi_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func golden(t *testing.T, file string, target any) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	var expected bytes.Buffer
	if err := json.Compact(&expected, b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(expected.Bytes(), encoded) {
		t.Fatalf("wire shape changed: %s", encoded)
	}
}

func TestV1DeclarationsRoundTrip(t *testing.T) {
	var m spi.Manifest
	var p spi.Profile
	golden(t, "extension.v1.json", &m)
	golden(t, "profile.v1.json", &p)
	if m.Version != (spi.Version{Major: 1, Minor: 3, Patch: 2}) || p.Selected[1] != m.Units[0].ID || m.Units[0].Requires[0].Range.MaxMinor != 3 {
		t.Fatal(m, p)
	}
	if err := m.Units[0].ValidateBindings(m.Format); err != nil {
		t.Fatal(err)
	}
}

func TestNamedManifestRetainsProtocolAndProfileVersions(t *testing.T) {
	var m spi.Manifest
	golden(t, "extension.v2.json", &m)
	if m.Format != spi.NamedFormat || spi.Format != 1 || spi.Major != 1 || spi.Minor != 0 || m.SPI != (spi.Span{Major: 1}) {
		t.Fatal("manifest, profile, or SPI version changed")
	}
	for _, format := range []int{-1, 0, 1, 2, 3} {
		if got := spi.SupportedManifestFormat(format); got != (format == 1 || format == 2) {
			t.Errorf("SupportedManifestFormat(%d) = %t", format, got)
		}
	}
	if err := m.Units[0].ValidateBindings(m.Format); err != nil {
		t.Fatal(err)
	}
}

func TestNamedBindingSelectorsAndLoads(t *testing.T) {
	for _, d := range []spi.Declaration{
		{},
		{UnitSink: "unit"},
		{ConfigSource: "Source"},
		{Load: "Load", Settings: "cfg", LoadMode: "context"},
		{Requires: []spi.Need{{Name: "one", To: "entrée.Élément"}}, Provides: []spi.Capability{{Name: "two", From: "output"}}},
		{UnitSink: "in.Units", Contributes: []spi.Contribution{{Slot: "events", To: "in.Submit"}}, Accepts: []spi.Contribution{{Slot: "events", To: "in.Collect"}}},
	} {
		if err := d.ValidateBindings(spi.NamedFormat); err != nil {
			t.Error(err)
		}
	}
	for _, selector := range []string{"_", "func", ".Field", "in.", "in..A", "in.private", "in._", "Go.Å.X", "in[0]", "in()", "in.Field ", "i n", "1in"} {
		d := spi.Declaration{ID: "fixture.unit", Requires: []spi.Need{{Name: "source", Range: spi.Span{Major: 3}, To: selector}}}
		err := d.ValidateBindings(spi.NamedFormat)
		if err == nil || !strings.Contains(err.Error(), "fixture.unit") || !strings.Contains(err.Error(), "requires.to source@3") || !strings.Contains(err.Error(), selector) {
			t.Errorf("selector %q: %v", selector, err)
		}
	}
}

func TestBindingValidationNamesConflictingRolesAndMissingSelectors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		d          spi.Declaration
		diagnostic string
	}{
		{"missing provider", spi.Declaration{Provides: []spi.Capability{{Name: "output"}}}, "provides.from output"},
		{"missing consumer", spi.Declaration{Requires: []spi.Need{{Name: "input", Optional: true, Fallback: "local"}}}, "requires.to input"},
		{"missing contribution", spi.Declaration{Contributes: []spi.Contribution{{Slot: "events"}}}, "contributes.to events"},
		{"missing accept", spi.Declaration{Accepts: []spi.Contribution{{Slot: "events"}}}, "accepts.to events"},
		{"duplicate input field", spi.Declaration{UnitSink: "in.Units", Requires: []spi.Need{{Name: "other", To: "in.Units"}}}, "already bound by unitSink"},
		{"duplicate contribution field", spi.Declaration{Contributes: []spi.Contribution{{Slot: "events", To: "in.Items"}}, Accepts: []spi.Contribution{{Slot: "logs", To: "in.Items"}}}, "already bound by contributes.to events"},
		{"duplicate output field", spi.Declaration{Provides: []spi.Capability{{Name: "a", From: "out.A"}, {Name: "b", From: "out.A"}}}, "already bound by provides.from a"},
		{"duplicate protocol role", spi.Declaration{Requires: []spi.Need{{Name: "p", To: "in.A"}, {Name: "p", To: "in.B"}}}, "requires.to p@0 bound more than once"},
		{"mixed input roots", spi.Declaration{UnitSink: "first.Units", Requires: []spi.Need{{Name: "p", To: "other.P"}}}, "expected \"first\""},
		{"mixed output roots", spi.Declaration{Provides: []spi.Capability{{Name: "a", From: "one.A"}, {Name: "b", From: "two.B"}}}, "expected \"one\""},
		{"field then scalar", spi.Declaration{UnitSink: "in.Units", Requires: []spi.Need{{Name: "p", To: "in"}}}, "mixes a whole value"},
		{"scalar then field", spi.Declaration{UnitSink: "in", Requires: []spi.Need{{Name: "p", To: "in.P"}}}, "mixes a whole value"},
		{"load without settings", spi.Declaration{Load: "Load", LoadMode: "context"}, "settings selector"},
		{"load without mode", spi.Declaration{Load: "Load", Settings: "cfg"}, "loadMode context or section"},
		{"unsupported mode", spi.Declaration{Load: "Load", Settings: "cfg", LoadMode: "default"}, "default"},
		{"settings without load", spi.Declaration{Settings: "cfg"}, "require a load symbol"},
		{"mode without load", spi.Declaration{LoadMode: "section"}, "require a load symbol"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.d.ID = "fixture.unit"
			if err := tc.d.ValidateBindings(spi.NamedFormat); err == nil || !strings.Contains(err.Error(), tc.d.ID) || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatal(err)
			}
		})
	}
}

func TestLegacyBindingsRejectEachNamedAttribute(t *testing.T) {
	for _, tc := range []struct {
		d     spi.Declaration
		field string
	}{
		{spi.Declaration{UnitSink: "sink"}, "unitSink"},
		{spi.Declaration{Settings: "cfg"}, "settings"},
		{spi.Declaration{LoadMode: "context"}, "loadMode"},
		{spi.Declaration{Provides: []spi.Capability{{Name: "out", From: "value"}}}, "provides.from"},
		{spi.Declaration{Requires: []spi.Need{{Name: "input", To: "in"}}}, "requires.to"},
		{spi.Declaration{Contributes: []spi.Contribution{{Slot: "events", To: "in"}}}, "contributes.to"},
		{spi.Declaration{Accepts: []spi.Contribution{{Slot: "events", To: "in"}}}, "accepts.to"},
	} {
		if err := tc.d.ValidateBindings(spi.Format); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("legacy %s: %v", tc.field, err)
		}
	}
	if err := (spi.Declaration{Load: "Load", ConfigSource: "Source"}).ValidateBindings(spi.Format); err != nil {
		t.Fatal(err)
	}
	if err := (spi.Declaration{}).ValidateBindings(3); err == nil || !strings.Contains(err.Error(), "unsupported manifest format 3") {
		t.Fatal(err)
	}
}
func TestVersionRejectsAmbiguousAndOutOfRangeValues(t *testing.T) {
	for _, bad := range []string{"1.0", "1.00.0", "1.0.0.0", "1.+0.0", "-1.0.0", "1.65536.0", "1.0.0-beta", " 1.0.0"} {
		v := spi.Version{Major: 3}
		if v.UnmarshalText([]byte(bad)) == nil || v.Major != 3 {
			t.Errorf("accepted or partially applied %q", bad)
		}
	}
	var v spi.Version
	if err := v.UnmarshalText([]byte("0.65535.0")); err != nil || v.Minor != 65535 {
		t.Fatal(v, err)
	}
}
