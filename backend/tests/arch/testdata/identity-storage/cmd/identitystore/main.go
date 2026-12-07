package main

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/identitystore"
	"github.com/reina0721/kanri/backend/kernel/host"
	"os"
)

func main() {
	ctx := context.Background()
	plan, err := assemble.Build(ctx, identitystore.Catalog(), nil)
	if err != nil {
		panic(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		panic(err)
	}
	if err := app.Start(ctx); err != nil {
		panic(err)
	}
	if err := app.Stop(ctx); err != nil {
		os.Exit(2)
	}
}
