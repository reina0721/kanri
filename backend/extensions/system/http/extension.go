// Package http registers the HTTP entrypoint and its typed contribution receivers.
package http

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	stdhttp "net/http"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/http/internal/listener"
	"github.com/reina0721/kanri/backend/extensions/system/http/internal/router"
	transporttls "github.com/reina0721/kanri/backend/extensions/system/http/internal/tls"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Settings = transporttls.Settings
type Routes = router.Routes
type Layers = router.Layers
type ErrorHandlers = router.ErrorHandlers

func NewRoutes() *Routes                                           { return &Routes{} }
func NewLayers() *Layers                                           { return &Layers{} }
func NewErrorHandlers() *ErrorHandlers                             { return &ErrorHandlers{} }
func Load(ctx context.Context, s config.Section) (Settings, error) { return transporttls.Load(ctx, s) }

type Inputs struct {
	Units         spi.UnitSink
	Settings      Settings
	Routes        *Routes
	Layers        *Layers
	ErrorHandlers *ErrorHandlers
	Logger        *slog.Logger
	Observer      telemetry.Observer
	Coordinator   *setup.Coordinator
}

func Bind(in Inputs) error {
	handler, err := in.Routes.BuildWithErrors(in.Layers, in.ErrorHandlers)
	if err != nil {
		return err
	}
	if in.Logger != nil {
		switch registry := in.Logger.Handler().(type) {
		case interface {
			RegisterOperationsForOwner(string, []operation.Info) error
		}:
			if err := registry.RegisterOperationsForOwner("system.http.accept", in.Routes.Operations()); err != nil {
				return err
			}
		case interface{ RegisterOperations([]operation.Info) error }:
			if err := registry.RegisterOperations(in.Routes.Operations()); err != nil {
				return err
			}
		}
	}
	if in.Coordinator != nil && in.Coordinator.Switchboard() != nil {
		return registerSwitchableListener(in.Units, in.Settings, handler, in.Logger, "system.http.accept", in.Observer, in.Coordinator)
	}
	return registerListener(in.Units, in.Settings, handler, in.Logger, "system.http.accept", in.Observer)
}

func registerSwitchableListener(out spi.UnitSink, cfg Settings, handler stdhttp.Handler, log *slog.Logger, owner string, observer telemetry.Observer, coord *setup.Coordinator) error {
	sb := coord.Switchboard()
	var isRunningCandidate atomic.Bool
	isRunningCandidate.Store(sb.IsBound())
	quiesce := func(ctx context.Context) error {
		return sb.StopOwned(ctx, isRunningCandidate.Load())
	}
	return out.Add(host.Unit{
		ID:      owner,
		Quiesce: quiesce,
		Start: func(ctx context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
			if sb.IsBound() {
				isRunningCandidate.Store(true)
				if err := sb.StageRunning(handler); err != nil {
					return err
				}
				if err := tasks.Go("serve-monitor", true, sb.Wait); err != nil {
					sb.AbortStage()
					return err
				}
				if err := resources.Defer("listener", func(stopCtx context.Context) error {
					return sb.StopOwned(stopCtx, true)
				}); err != nil {
					sb.AbortStage()
					return err
				}
				return nil
			}

			isRunningCandidate.Store(false)
			var server *listener.Server
			stop := func(stopCtx context.Context) error {
				if server == nil {
					return nil
				}
				start := time.Now()
				err := server.Stop(stopCtx)
				if observer != nil && errors.Is(err, context.DeadlineExceeded) {
					observer.Record(stopCtx, telemetry.Sample{Signal: "http.drain", Operation: "shutdown", Outcome: "timeout", Duration: time.Since(start)})
				}
				return err
			}
			run, err := listener.New(cfg, func() (stdhttp.Handler, error) { return sb.Dispatch(), nil }, log, func(serve func(context.Context) error) error {
				return sb.Launch(coord.ProcessContext(), serve)
			})
			if err != nil {
				return err
			}
			server = run
			sb.ClaimBind(handler, cfg.Address, stop)
			if err := server.Start(ctx); err != nil {
				_ = sb.StopOwned(context.WithoutCancel(ctx), false)
				return err
			}
			if err := resources.Defer("listener", func(stopCtx context.Context) error {
				return sb.StopOwned(stopCtx, false)
			}); err != nil {
				return errors.Join(err, sb.StopOwned(context.WithoutCancel(ctx), false))
			}
			return nil
		},
	})
}

func registerListener(out spi.UnitSink, cfg Settings, handler stdhttp.Handler, log *slog.Logger, owner string, observer telemetry.Observer) error {
	return registerHTTPListener(out, cfg, handler, log, owner, observer, nil)
}

func registerHTTPListener(out spi.UnitSink, cfg Settings, handler stdhttp.Handler, log *slog.Logger, owner string, observer telemetry.Observer, controlCA *x509.CertPool) error {
	var server *listener.Server
	private := owner == "system.http.metrics" || controlCA != nil
	stop := func(ctx context.Context) error {
		if server == nil {
			return nil
		}
		start := time.Now()
		err := server.Stop(ctx)
		if observer != nil && errors.Is(err, context.DeadlineExceeded) {
			observer.Record(ctx, telemetry.Sample{Signal: "http.drain", Operation: "shutdown", Outcome: "timeout", Duration: time.Since(start)})
		}
		return err
	}
	return out.Add(host.Unit{ID: owner, Quiesce: stop,
		Start: func(ctx context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
			run, err := listener.New(cfg, func() (stdhttp.Handler, error) { return handler, nil }, log, func(serve func(context.Context) error) error {
				return tasks.Go("serve", !private, serve)
			})
			if err != nil {
				return err
			}
			server = run
			if controlCA != nil {
				server.ForLogControl(controlCA)
			}
			if owner == "system.http.metrics" {
				server.ForMetrics()
			}
			if err = server.Start(ctx); err != nil {
				if private && ctx.Err() == nil {
					message := "metrics listener unavailable"
					if controlCA != nil {
						message = "log control listener unavailable"
					}
					log.ErrorContext(ctx, message)
					return host.Once(tasks, message, false, func(context.Context) error {
						return errors.New(message)
					})
				}
				return err
			}
			if err = resources.Defer("listener", stop); err != nil {
				return errors.Join(err, stop(context.WithoutCancel(ctx)))
			}
			return nil
		},
	})
}
