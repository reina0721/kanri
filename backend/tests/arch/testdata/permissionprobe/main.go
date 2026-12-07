package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/minimal"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func run() error {
	c := serverfull.Catalog()
	if os.Args[1] == "minimal" {
		c = minimal.Catalog()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	load := func(context.Context, []string) (map[string]string, error) {
		if err := os.WriteFile(os.Getenv("DOKI_RBAC_COUNTER_DIR")+"/config", []byte{1}, 0600); err != nil {
			return nil, err
		}
		return map[string]string{"SERVER_ENV": "stg", "SERVER_HOST": "127.0.0.1", "SERVER_PORT": os.Getenv("DOKI_RBAC_HTTP_PORT"), "SERVER_TLS_MODE": "proxy", "DATABASE_URI": os.Getenv("KANRI_TEST_MONGODB_URI"), "DATABASE_NAME": os.Getenv("DOKI_RBAC_DB_NAME")}, nil
	}
	plan, err := assemble.Build(ctx, c, load)
	if err != nil {
		return err
	}
	a, err := host.New(plan, host.Options{})
	if err != nil {
		return err
	}
	if err = a.Start(ctx); err != nil {
		return err
	}
	return a.Stop(ctx)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
