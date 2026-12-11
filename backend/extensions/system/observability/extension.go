// Package observability owns one release instance's trace exporter and metrics registry.
package observability

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/observability/internal/metrics"
	"github.com/reina0721/kanri/backend/extensions/system/observability/internal/tracing"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type SettingsProviders = tracing.SettingsProviders

func NewSettingsProviders() *SettingsProviders {
	return tracing.NewSettingsProviders()
}

func ProviderID(item telemetry.SettingsProvider) string {
	return item.ID
}

type observation struct {
	*tracing.Tracer
	*metrics.Registry
}

type PolicyInputs struct {
	Observer  telemetry.Observer
	Providers *SettingsProviders
}

func RegisterPolicy(in PolicyInputs) error {
	obs, ok := in.Observer.(*observation)
	if !ok || obs == nil || obs.Tracer == nil {
		return errors.New("system.observability.policy requires observability runtime observer")
	}
	obs.Tracer.SetSettingsProviders(in.Providers)
	return nil
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
}

type Outputs struct {
	Observer telemetry.Observer
	Metrics  http.Handler
}

func Register(in Inputs) (result Outputs, err error) {
	registry := metrics.New()
	// The control plane has its own pool. It never passes through business
	// instrumentation, inherited proxy settings or credentialed redirects.
	wire := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 2 * time.Second, MaxConnsPerHost: 1,
		MaxIdleConns: 1, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 16 << 10,
	}
	client := &http.Client{Transport: wire, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	trace, err := tracing.New(in.Settings, client, registry.AddExport, func(outcome string, elapsed time.Duration) {
		registry.Record(context.Background(), telemetry.Sample{Signal: "trace.export", Operation: "batch", Outcome: outcome, Duration: elapsed})
	})
	if err != nil {
		return Outputs{}, err
	}
	unit := host.Unit{ID: "system.observability.runtime"}
	if in.Settings.Endpoint != "" {
		unit.Quiesce = trace.Stop
		unit.Init = func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			return resources.Defer("trace exporter", func(ctx context.Context) error {
				defer wire.CloseIdleConnections()
				return trace.Stop(ctx)
			})
		}
		unit.Start = func(ctx context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
			if err := tasks.Go("trace export", false, trace.Run); err != nil {
				return err
			}
			return trace.WaitRunning(ctx)
		}
	}
	if err = in.Units.Add(unit); err != nil {
		return Outputs{}, err
	}
	return Outputs{Observer: &observation{trace, registry}, Metrics: registry.Handler()}, nil
}
