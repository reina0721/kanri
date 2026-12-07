package runner

import (
	"bufio"
	"context"
	"errors"
	"os"
	"time"

	"example.test/independent/extensions/assemble"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func environment(ctx context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			values[key] = value
		}
	}
	return values, ctx.Err()
}

func Run(c assemble.Catalog) int {
	// Observe registration calls around the generated binding functions. No
	// config, source, listener or provider is consulted to install the counters.
	install := c.NewBindings
	c.NewBindings = func(current *assemble.Catalog) {
		if install != nil {
			install(current)
		}
		wrap := func(owner string, r assemble.Register) assemble.Register {
			return func(s *assemble.Scope) error { trace.Emit("construct", owner, ""); return r(s) }
		}
		for id, r := range current.Bindings {
			current.Bindings[id] = wrap(id, r)
		}
		for id, load := range current.SectionLoaders {
			current.SectionLoaders[id] = func(ctx context.Context, section config.Section) (assemble.Register, error) {
				r, err := load(ctx, section)
				if err != nil {
					return nil, err
				}
				return wrap(id, r), nil
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p, err := assemble.Build(ctx, c, environment)
	if err != nil {
		trace.Emit("preflight", c.Profile.ID, err.Error())
		return 2
	}
	h, err := host.New(p, host.Options{})
	if err != nil {
		trace.Emit("plan", c.Profile.ID, err.Error())
		return 2
	}
	err = h.Start(ctx)
	if err == nil {
		trace.Emit("ready", c.Profile.ID, h.State())
		go func() { _, _ = bufio.NewReader(os.Stdin).ReadString('\n'); cancel() }()
		err = h.Wait(ctx)
	}
	stop, finish := context.WithTimeout(context.Background(), 4*time.Second)
	defer finish()
	err = errors.Join(err, h.Stop(stop))
	if err != nil {
		trace.Emit("failure", c.Profile.ID, err.Error())
		return 1
	}
	trace.Emit("stopped", c.Profile.ID, h.State())
	return 0
}
