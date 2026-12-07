// Package boundaries instruments synthetic outbound effects for the removal
// gate. Only the fixture's serverfull profile selects these test doubles.
package boundaries

import (
	"bytes"
	"context"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
	"io"
	"net"
)

func Register(out spi.UnitSink) error {
	var accepted bytes.Buffer
	return out.Add(boundaryUnit(func() (io.Closer, error) {
		client, server := net.Pipe()
		_ = server.Close()
		return client, nil
	}, &accepted))
}

func boundaryUnit(openPool func() (io.Closer, error), mail io.Writer) host.Unit {
	return host.Unit{ID: "integrations.boundaries", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
		trace.Emit("pool-attempt", "integrations.boundaries", "in-memory connection double")
		pool, err := openPool()
		if err != nil {
			return err
		}
		if err := r.Defer("fixture-pool", func(context.Context) error {
			trace.Emit("release", "integrations.boundaries", "fixture-pool")
			return pool.Close()
		}); err != nil {
			pool.Close()
			return err
		}
		trace.Emit("smtp-attempt", "integrations.boundaries", "in-memory delivery double")
		_, err = io.WriteString(mail, "synthetic notification")
		return err
	}}
}
