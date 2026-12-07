package minimal_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/minimal"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestMinimalStartsAndStopsWithoutConfiguration(t *testing.T) {
	plan, err := assemble.Build(context.Background(), minimal.Catalog(), nil)
	if err != nil || len(plan.Units) != 0 {
		t.Fatalf("unexpected minimal plan: %+v, %v", plan, err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !app.Ready() {
		t.Fatal("minimal host is not ready")
	}
	if err = app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
