package assemble

import (
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestMissingUnitReportUsesOnlyDeclaredSelection(t *testing.T) {
	c := Catalog{Profile: spi.Profile{ID: "isolated", Selected: []string{"exists", "gone.http", "gone.setup", "untrusted:\nvalue"}}, Manifests: []spi.Manifest{{Units: []spi.Declaration{{ID: "exists"}}}}, Diagnostics: []string{"untrusted free-form diagnostic"}}
	_, err := Build(t.Context(), c, nil)
	if err == nil || !slices.Equal(MissingSelectedUnits(err), []string{"gone.http", "gone.setup"}) {
		t.Fatal("missing static IDs were lost or unsafe data was returned")
	}
	ids := MissingSelectedUnits(err)
	ids[0] = "changed"
	if MissingSelectedUnits(err)[0] != "gone.http" {
		t.Fatal("failure allowed a caller to overwrite its diagnostics")
	}
}
