package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func LoadMetricsAddress(ctx context.Context, s config.Section) (string, error) {
	address, _ := s.Lookup("TELEMETRY_METRICS_LISTEN")
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return metricsAddress(address)
}

func metricsAddress(address string) (string, error) {
	if address == "" {
		return "", nil
	}
	target, err := netip.ParseAddrPort(address)
	if err != nil || !target.Addr().IsLoopback() || target.Addr().Zone() != "" {
		return "", &config.FieldError{Field: "TELEMETRY_METRICS_LISTEN"}
	}
	return target.String(), nil
}

type MetricsInputs struct {
	Units   spi.UnitSink
	Address string
	Logger  *slog.Logger
	Handler http.Handler
}

// RegisterMetrics starts an explicitly selected control-plane listener. It
// has no access to business handlers and never observes its own scrapes.
func RegisterMetrics(in MetricsInputs) error {
	const owner = "system.http.metrics"
	if in.Address == "" {
		return in.Units.Add(host.Unit{ID: owner})
	}
	if _, err := metricsAddress(in.Address); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", in.Handler)
	return registerListener(in.Units, Settings{Address: in.Address, TLSMode: "proxy"}, mux, in.Logger, owner, nil)
}
