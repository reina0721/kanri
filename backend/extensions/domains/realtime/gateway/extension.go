// Package gateway binds the realtime WebSocket/SSE gateway, one-time ticket issuance,
// CSWSH origin validation, throttled presence counts, and graceful drain hooks.
package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/hub"
)

type Settings = hub.Settings
type Guard = httpapi.Guard

func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	return hub.LoadSettings(ctx, section)
}

type EngineInputs struct {
	Settings   Settings
	Broker     realtime.Broker
	HotCache   hotcache.Factory
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Random     io.Reader
	Logger     *slog.Logger
}

func BindEngine(in EngineInputs) (out api.Engine, err error) {
	return hub.NewEngine(hub.Options{
		Settings:   in.Settings,
		Broker:     in.Broker,
		HotCache:   in.HotCache,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
		Random:     in.Random,
		Logger:     in.Logger,
	})
}

type HTTPInputs struct {
	Routes    transport.Routes
	Engine    api.Engine
	Guard     Guard
	Responder transport.Responder
	Admission admission.Policy
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Routes == nil || in.Engine == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.gateway.http requires routes, engine, guard, and responder")
	}
	return httpapi.Handlers{
		Engine:    in.Engine,
		Guard:     in.Guard,
		Responder: in.Responder,
		Admission: in.Admission,
	}.Register(in.Routes)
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
