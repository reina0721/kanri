package mongoonly_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/mongoonly"
	"github.com/reina0721/kanri/backend/kernel/host"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestGeneratedMongoOnlyPool(t *testing.T) {
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		t.Fatal("dedicated writable replica set required")
	}
	db := "kanri_test_" + bson.NewObjectID().Hex()
	catalog := mongoonly.Catalog()
	if !slices.Equal(catalog.Profile.Selected, []string{"system.database.pool"}) {
		t.Fatal("unexpected selection")
	}
	plan, err := assemble.Build(t.Context(), catalog, func(context.Context, []string) (map[string]string, error) {
		return map[string]string{"DATABASE_URI": uri, "DATABASE_NAME": db}, nil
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
		t.Fatal("isolated pool failed readiness or started an unrelated worker")
	}
	if rs := app.Resources(); len(rs) != 1 || rs[0].Name != "client" || rs[0].Node != "system.database.pool" {
		t.Fatal("expected one owned MongoDB connection pool")
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rs := app.Resources(); len(rs) != 1 || rs[0].Status != "released" {
		t.Fatal("MongoDB pool not released")
	}
}
