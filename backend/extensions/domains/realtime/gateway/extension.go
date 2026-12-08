// Package gateway binds the realtime WebSocket/SSE gateway, one-time ticket issuance,
// CSWSH origin validation, channel authorization, throttled presence counts, and graceful drain hooks.
package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/hub"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = hub.Settings
type Guard = httpapi.Guard
type PermCheck = httpapi.PermCheck
type RealtimeHub = hub.RealtimeHub
type ChannelAuthorizers = hub.ChannelAuthorizers

func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	return hub.LoadSettings(ctx, section)
}

func NewChannelAuthorizers() *ChannelAuthorizers {
	return hub.NewChannelAuthorizers()
}

func AuthorizerPrefix(item realtime.ChannelAuthorizer) string {
	return item.Prefix
}

type EngineInputs struct {
	Settings    Settings
	Hub         RealtimeHub
	Broker      realtime.Broker
	CacheRouter cache.Router
	HotCache    hotcache.Factory
	RuntimeCfg  runtimecfg.Reader
	Authorizers *ChannelAuthorizers
	Clock       clock.Source
	Random      io.Reader
	Logger      *slog.Logger
	Units       spi.UnitSink
}

func BindEngine(in EngineInputs) (out api.Engine, err error) {
	var remoteCache cache.RemoteStore
	if in.CacheRouter != nil {
		remoteCache = in.CacheRouter.For("domains.gateway")
	}
	eng, err := hub.NewEngine(hub.Options{
		Settings:    in.Settings,
		Hub:         in.Hub,
		Broker:      in.Broker,
		RemoteCache: remoteCache,
		HotCache:    in.HotCache,
		RuntimeCfg:  in.RuntimeCfg,
		Authorizers: in.Authorizers,
		Clock:       in.Clock,
		Random:      in.Random,
		Logger:      in.Logger,
	})
	if err != nil {
		return nil, err
	}
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "domains.gateway.engine",
			Quiesce: func(ctx context.Context) error {
				return eng.Drain(ctx, 5*time.Second)
			},
		}); err != nil {
			return nil, err
		}
	}
	return eng, nil
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.gateway.schema requires schema sink")
	}
	return in.Schemas.AddSchema(hub.RuntimeConfigSchema())
}

type HTTPInputs struct {
	Routes    transport.Routes
	Engine    api.Engine
	Guard     Guard
	Responder transport.Responder
	PermCheck PermCheck
	Admission admission.Policy
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Routes == nil || in.Engine == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.gateway.http requires routes, engine, guard, and responder")
	}
	if err := (httpapi.Handlers{
		Engine:    in.Engine,
		Guard:     in.Guard,
		Responder: in.Responder,
		PermCheck: in.PermCheck,
		Admission: in.Admission,
	}).Register(in.Routes); err != nil {
		return err
	}
	return (httpapi.StreamHandlers{
		Engine:    in.Engine,
		Responder: in.Responder,
		Admission: in.Admission,
	}).RegisterHTTP(in.Routes)
}

type StreamInputs struct {
	Routes    transport.StreamRoutes
	Drains    realtime.DrainSink
	Engine    api.Engine
	Responder transport.Responder
	Admission admission.Policy
}

func RegisterStream(in StreamInputs) error {
	if in.Routes == nil || in.Drains == nil || in.Engine == nil {
		return errors.New("domains.gateway.stream requires stream routes, drain sink, and engine")
	}
	h := httpapi.StreamHandlers{
		Engine:    in.Engine,
		Responder: in.Responder,
		Admission: in.Admission,
	}
	if err := h.Register(in.Routes); err != nil {
		return err
	}
	return in.Drains.AddDrainHook(h.DrainHook())
}
