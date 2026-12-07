package pool

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func Register(out spi.UnitSink, transport http.RoundTripper) (*http.Client, error) {
	return RegisterWithSettings(out, transport, defaults())
}

func RegisterWithSettings(out spi.UnitSink, transport http.RoundTripper, settings Settings) (*http.Client, error) {
	if settings == (Settings{}) {
		settings = defaults()
	}

	var owned *http.Transport
	if base, ok := transport.(*http.Transport); ok {
		owned = base.Clone()
		owned.MaxIdleConns = settings.Idle
		owned.MaxIdleConnsPerHost = settings.IdlePerHost
		owned.MaxConnsPerHost = settings.ConnectionsPerHost
		owned.DialContext = (&net.Dialer{Timeout: settings.Dial, KeepAlive: 30 * time.Second}).DialContext
		owned.ResponseHeaderTimeout = settings.ResponseHeader
		transport = owned
	}
	unit := host.Unit{ID: "system.outboundhttp.client"}
	if owned != nil {
		unit.Init = func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			return resources.Defer("idle HTTP connections", func(context.Context) error { owned.CloseIdleConnections(); return nil })
		}
	}
	if err := out.Add(unit); err != nil {
		return nil, err
	}
	return &http.Client{Transport: transport}, nil
}
