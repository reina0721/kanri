package http

import (
	"context"
	"errors"
	"log/slog"
	stdhttp "net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/http/internal/listener"
	"github.com/reina0721/kanri/backend/extensions/system/http/internal/router"
	transporttls "github.com/reina0721/kanri/backend/extensions/system/http/internal/tls"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type StreamSettings = transporttls.StreamSettings
type StreamRoutes = router.StreamRoutes
type DrainHooks = listener.DrainHooks

func NewStreamRoutes() *StreamRoutes { return &StreamRoutes{} }
func NewDrainHooks() *DrainHooks     { return listener.NewDrainHooks() }

func LoadStream(ctx context.Context, s config.Section) (StreamSettings, error) {
	return transporttls.LoadStream(ctx, s)
}

type StreamInputs struct {
	Units      spi.UnitSink
	Settings   StreamSettings
	Routes     *StreamRoutes
	DrainHooks *DrainHooks
	Logger     *slog.Logger
	Observer   telemetry.Observer
}

// BindStream registers the dedicated long-lived streaming HTTP listener
// ("system.http.stream"). When REALTIME_LISTEN_PORT is unset, the unit stays
// dormant and opens no port.
func BindStream(in StreamInputs) error {
	const owner = "system.http.stream"
	if in.Units == nil {
		return errors.New("system.http.stream requires unit sink")
	}
	routes := in.Routes
	if routes == nil {
		routes = NewStreamRoutes()
	}
	handler, err := routes.Build()
	if err != nil {
		return err
	}
	if in.Logger != nil {
		switch registry := in.Logger.Handler().(type) {
		case interface {
			RegisterOperationsForOwner(string, []operation.Info) error
		}:
			if err := registry.RegisterOperationsForOwner(owner, routes.Operations()); err != nil {
				return err
			}
		case interface{ RegisterOperations([]operation.Info) error }:
			if err := registry.RegisterOperations(routes.Operations()); err != nil {
				return err
			}
		}
	}
	if in.Settings.Address == "" {
		return in.Units.Add(host.Unit{ID: owner})
	}
	hooks := in.DrainHooks.Snapshot()
	var server *listener.StreamServer
	stop := func(ctx context.Context) error {
		if server == nil {
			return nil
		}
		return server.Stop(ctx)
	}
	return in.Units.Add(host.Unit{
		ID:      owner,
		Quiesce: stop,
		Start: func(ctx context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
			run, err := listener.NewStreamServer(
				in.Settings,
				func() (stdhttp.Handler, error) { return handler, nil },
				hooks,
				in.Logger,
				in.Observer,
				func(serve func(context.Context) error) error {
					return tasks.Go("serve-stream", true, serve)
				},
			)
			if err != nil {
				return err
			}
			server = run
			if err = server.Start(ctx); err != nil {
				return err
			}
			if err = resources.Defer("stream-listener", stop); err != nil {
				return errors.Join(err, stop(context.WithoutCancel(ctx)))
			}
			return nil
		},
	})
}
