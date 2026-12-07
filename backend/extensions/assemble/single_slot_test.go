package assemble_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
)

func TestSingleSlotStopsBeforeConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, cardinality   string
		contributors, items int
		want                string
	}{
		{"missing", "1", 0, 0, "requires exactly one contributor"},
		{"multiple", "1", 2, 1, "requires exactly one contributor"},
		{"undeclared item", "1", 1, 0, "requires one declared item"},
		{"two declared items", "1", 1, 2, "requires one declared item"},
		{"one source", "1", 1, 1, ""},
		{"optional absent", "0..1", 0, 0, ""},
		{"optional present", "0..1", 1, 1, ""},
		{"optional ambiguous", "0..1", 2, 1, "accepts at most one contributor"},
		{"optional undeclared item", "0..1", 1, 0, "requires one declared item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := spi.Declaration{ID: "kit.guard", Register: "Register", Accepts: []spi.Contribution{{Slot: "guard.identity", Major: 1, To: "in", AfterContributors: true, Cardinality: tc.cardinality}}}
			units := []spi.Declaration{r}
			ids := []string{r.ID}
			for _, id := range []string{"kit.a", "kit.b"}[:tc.contributors] {
				units = append(units, spi.Declaration{ID: id, Register: "Register", Contributes: []spi.Contribution{{Slot: "guard.identity", Major: 1, To: "in", IDs: []string{"a", "b"}[:tc.items]}}})
				ids = append(ids, id)
			}
			c := assemble.Catalog{Profile: spi.Profile{Format: 1, ID: "guard", Selected: ids}, Manifests: []spi.Manifest{{Format: 2, ID: "kit", Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: units}}}
			res, err := assemble.Resolve(c.Profile, c.Manifests)
			if tc.want == "" {
				wantOrder := []string{"kit.guard"}
				if tc.contributors == 1 {
					wantOrder = []string{"kit.a", "kit.guard"}
				}
				if err != nil || !slices.Equal(res.Order, wantOrder) {
					t.Fatalf("order %v error %v", res.Order, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected resolution %v", err)
			}
			c.NewBindings = func(*assemble.Catalog) { t.Fatal("invalid selection installed application bindings") }
			_, err = assemble.Build(t.Context(), c, func(context.Context, []string) (map[string]string, error) {
				t.Fatal("invalid selection read configuration")
				return nil, nil
			})
			if err == nil || !strings.Contains(err.Error(), "guard.identity@1") {
				t.Fatal(err)
			}
		})
	}
}

func TestCardinalityBelongsToNamedReceiver(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format int
		value  string
		submit bool
	}{
		{"legacy receiver", 1, "1", false},
		{"unknown cardinality", 2, "some", false},
		{"contributor", 2, "1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slot := spi.Contribution{Slot: "guard.proof", Major: 1, Cardinality: tc.value}
			if tc.format == spi.NamedFormat {
				slot.To = "in"
			}
			unit := spi.Declaration{ID: "kit.guard", Register: "Register"}
			if tc.submit {
				unit.Contributes = []spi.Contribution{slot}
			} else {
				unit.Accepts = []spi.Contribution{slot}
			}
			profile := spi.Profile{Format: 1, ID: "guard", Selected: []string{unit.ID}}
			manifest := spi.Manifest{Format: tc.format, ID: "kit", Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{unit}}
			if _, err := assemble.Resolve(profile, []spi.Manifest{manifest}); err == nil || !strings.Contains(err.Error(), "cardinality") {
				t.Fatalf("invalid receiver rule accepted or misdiagnosed: %v", err)
			}
		})
	}
}
