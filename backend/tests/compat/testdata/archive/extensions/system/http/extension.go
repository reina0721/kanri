package httpfixture

import (
	"context"
	"errors"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
	"net"
	"net/http"
)

func Register(out spi.UnitSink) error {
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })}
	return out.Add(host.Unit{ID: "system.http", Quiesce: srv.Shutdown, Start: func(_ context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
		trace.Emit("listen-attempt", "system.http", "loopback")
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		if err := resources.Defer("test-listener", func(context.Context) error {
			trace.Emit("release", "system.http", "listener")
			err := ln.Close()
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}); err != nil {
			ln.Close()
			return err
		}
		trace.Emit("listen", "system.http", ln.Addr().String())
		return tasks.Go("serve", false, func(context.Context) error {
			err := srv.Serve(ln)
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		})
	}})
}
