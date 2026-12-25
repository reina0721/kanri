// Package realtimehub provides a sharded in-process room and connection hub
// with slow-consumer isolation, graceful draining, and optional cross-node fanout.
package realtimehub

import (
	"context"
	"log/slog"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/api"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/internal/hub"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const defaultDrainGrace = 15 * time.Second

type Settings = hub.Settings

func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	return hub.LoadSettings(ctx, section)
}

type HubInputs struct {
	Units    spi.UnitSink
	Settings Settings
	Broker   realtime.Broker
	Clock    clock.Source
	Observer telemetry.Observer
	Logger   *slog.Logger
	Drain    realtime.DrainSink
}

type HubOutputs struct {
	Hub       api.Hub
	Publisher realtime.Publisher
}

func BindHub(in HubInputs) (result HubOutputs, err error) {
	h := hub.New(hub.Options{
		Settings: in.Settings,
		Broker:   in.Broker,
		Clock:    in.Clock,
		Observer: in.Observer,
		Logger:   in.Logger,
	})
	if in.Drain != nil {
		if err := in.Drain.AddDrainHook(realtime.DrainHook{
			ID:    "realtimehub",
			Drain: h.Drain,
		}); err != nil {
			return HubOutputs{}, err
		}
	}
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "platform.realtimehub.hub",
			Init: func(ctx context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
				if err := resources.Defer("realtimehub", h.Close); err != nil {
					return err
				}
				if err := h.SubscribeSessionRevocations(ctx); err != nil {
					return err
				}
				if err := h.SubscribePresence(ctx); err != nil {
					return err
				}
				return tasks.Go("realtimehub-presence", false, h.RunPresenceGossip)
			},
			Quiesce: func(ctx context.Context) error {
				return h.Drain(ctx, defaultDrainGrace)
			},
		}); err != nil {
			return HubOutputs{}, err
		}
	}
	return HubOutputs{
		Hub:       h,
		Publisher: h,
	}, nil
}

type PublisherInputs struct {
	Units    spi.UnitSink
	Broker   realtime.Broker
	Clock    clock.Source
	Observer telemetry.Observer
	Logger   *slog.Logger
}

// BindPublisher provides a broker-backed realtime.publish@1 unit for worker profiles
// that emit cross-node user/room events without hosting inbound WebSocket/SSE connections.
func BindPublisher(in PublisherInputs) (out realtime.Publisher, err error) {
	h := hub.New(hub.Options{
		Broker:   in.Broker,
		Clock:    in.Clock,
		Observer: in.Observer,
		Logger:   in.Logger,
	})
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "platform.realtimehub.publisher",
			Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
				return resources.Defer("realtimehub-publisher", h.Close)
			},
		}); err != nil {
			return nil, err
		}
	}
	return h, nil
}
