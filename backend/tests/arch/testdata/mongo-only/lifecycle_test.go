package mongoonly_test

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/mongoonly"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestGeneratedMongoOnlyPool(t *testing.T) {
	t.Setenv("KANRI_DATA_DIR", t.TempDir())
	catalog := mongoonly.Catalog()
	want := []string{
		"integrations.datastoreembedded.driver",
		"system.config.topology-store",
		"system.storage.drivers",
		"system.storage.registry",
	}
	if !slices.Equal(catalog.Profile.Selected, want) {
		t.Fatalf("unexpected selection: %v", catalog.Profile.Selected)
	}
	plan, err := assemble.Build(t.Context(), catalog, func(context.Context, []string) (map[string]string, error) {
		return map[string]string{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if !app.Ready() || len(app.ActiveTasks()) != 0 {
		t.Fatal("isolated storage registry failed readiness or started an unrelated worker")
	}
	if rs := app.Resources(); len(rs) != 1 || rs[0].Name != "storage registry" || rs[0].Node != "system.storage.registry" {
		t.Fatalf("expected one owned storage registry resource, got %+v", rs)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rs := app.Resources(); len(rs) != 1 || rs[0].Status != "released" {
		t.Fatalf("storage registry not released: %+v", rs)
	}
}
