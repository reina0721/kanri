package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	shape "github.com/reina0721/kanri/backend/extensions/catalog/testshape"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func serve() error {
	ctx := context.Background()
	plan, err := assemble.Build(ctx, shape.Catalog(), nil)
	if err != nil {
		return err
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		return err
	}
	start, cancel := context.WithTimeout(ctx, 45*time.Second)
	err = app.Start(start)
	cancel()
	if err != nil {
		return err
	}
	fmt.Println("matrix site ready")
	_, readErr := bufio.NewReader(os.Stdin).ReadString('\n')
	stop, finish := context.WithTimeout(ctx, 25*time.Second)
	defer finish()
	if err := app.Stop(stop); err != nil {
		return err
	}
	return readErr
}

// Assemble the generated catalog and record successful leaf factory calls.
// No database is opened until the host starts.
func run() error {
	catalog := shape.Catalog()
	install := catalog.NewBindings
	var invoked []string
	catalog.NewBindings = func(c *assemble.Catalog) {
		install(c)
		for id, factory := range c.Bindings {
			c.Bindings[id] = func(s *assemble.Scope) error {
				if err := factory(s); err != nil {
					return err
				}
				invoked = append(invoked, id)
				return nil
			}
		}
	}
	plan, err := assemble.Build(context.Background(), catalog, func(context.Context, []string) (map[string]string, error) {
		return map[string]string{"SERVER_TLS_MODE": "proxy", "DATABASE_NAME": "isolated", "DATABASE_URI": "mongodb://127.0.0.1:1"}, nil
	})
	if err != nil {
		return err
	}
	var units []string
	for _, u := range plan.Units {
		units = append(units, u.ID)
	}
	slices.Sort(units)
	slices.Sort(invoked)
	return json.NewEncoder(os.Stdout).Encode(struct{ Units, Invoked []string }{units, invoked})
}

func main() {
	action := run
	if len(os.Args) == 2 && os.Args[1] == "serve" {
		action = serve
	}
	if err := action(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
