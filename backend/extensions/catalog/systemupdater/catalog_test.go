package systemupdater_test

import (
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/extensions/catalog/systemupdater"
)

func TestSystemUpdaterSupervisorUsesIsolatedMinimalSelection(t *testing.T) {
	c := systemupdater.Catalog()
	graph, err := assemble.Resolve(c.Profile, c.Manifests)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Units) != 3 {
		t.Fatalf("expected exactly 3 units in systemupdater supervisor, got %d", len(graph.Units))
	}
	for _, forbidden := range []string{
		"system.database.pool",
		"system.http.accept",
		"integrations.releasefeed.fetch",
		"domains.systemupdate.http",
	} {
		if _, ok := graph.Units[forbidden]; ok {
			t.Fatalf("supervisor unexpectedly selected %s", forbidden)
		}
	}
	full := serverfull.Catalog()
	if slices.Contains(full.Profile.Selected, "system.releasehost.supervisor") {
		t.Fatal("online API serverfull must not embed the host child supervisor")
	}
}
