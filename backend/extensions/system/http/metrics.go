package http

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// MetricsSettings controls the dedicated control-plane Prometheus scrape listener.
// By default only numeric loopback addresses are permitted; non-loopback addresses
// require explicit AllowedCIDRs and/or BearerToken access controls.
type MetricsSettings struct {
	Address      string
	AllowedCIDRs []netip.Prefix
	BearerToken  string
}

func LoadMetricsAddress(ctx context.Context, s config.Section) (MetricsSettings, error) {
	address, _ := s.Lookup("TELEMETRY_METRICS_LISTEN")
	rawCIDRs, _ := s.Lookup("TELEMETRY_METRICS_ALLOWED_CIDRS")
	token, _ := s.Lookup("TELEMETRY_METRICS_BEARER_TOKEN")
	if err := ctx.Err(); err != nil {
		return MetricsSettings{}, err
	}
	var cidrs []netip.Prefix
	if strings.TrimSpace(rawCIDRs) != "" {
		for part := range strings.SplitSeq(rawCIDRs, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			prefix, err := netip.ParsePrefix(trimmed)
			if err != nil {
				return MetricsSettings{}, &config.FieldError{Field: "TELEMETRY_METRICS_ALLOWED_CIDRS"}
			}
			cidrs = append(cidrs, prefix.Masked())
		}
	}
	cfg := MetricsSettings{
		Address:      strings.TrimSpace(address),
		AllowedCIDRs: cidrs,
		BearerToken:  strings.TrimSpace(token),
	}
	normalized, err := validateMetricsSettings(cfg)
	if err != nil {
		return MetricsSettings{}, err
	}
	cfg.Address = normalized
	return cfg, nil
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

func validateMetricsSettings(cfg MetricsSettings) (string, error) {
	if cfg.Address == "" {
		return "", nil
	}
	target, err := netip.ParseAddrPort(cfg.Address)
	if err != nil || target.Addr().Zone() != "" {
		return "", &config.FieldError{Field: "TELEMETRY_METRICS_LISTEN"}
	}
	if !target.Addr().IsLoopback() && len(cfg.AllowedCIDRs) == 0 && cfg.BearerToken == "" {
		return "", &config.FieldError{Field: "TELEMETRY_METRICS_LISTEN"}
	}
	return target.String(), nil
}

func protectMetricsHandler(next http.Handler, cidrs []netip.Prefix, bearerToken string) http.Handler {
	if len(cidrs) == 0 && bearerToken == "" {
		return next
	}
	expected := []byte(bearerToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(cidrs) > 0 {
			remote, err := netip.ParseAddrPort(r.RemoteAddr)
			if err != nil {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			addr := remote.Addr().Unmap()
			allowed := addr.IsLoopback()
			for _, prefix := range cidrs {
				if prefix.Contains(addr) {
					allowed = true
					break
				}
			}
			if !allowed {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		if len(expected) > 0 {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			const prefix = "Bearer "
			if !strings.HasPrefix(auth, prefix) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			got := []byte(strings.TrimSpace(strings.TrimPrefix(auth, prefix)))
			if subtle.ConstantTimeCompare(got, expected) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type MetricsInputs struct {
	Units    spi.UnitSink
	Settings MetricsSettings
	Logger   *slog.Logger
	Handler  http.Handler
}

// RegisterMetrics starts an explicitly selected control-plane listener. It
// has no access to business handlers and never observes its own scrapes.
func RegisterMetrics(in MetricsInputs) error {
	const owner = "system.http.metrics"
	if in.Settings.Address == "" {
		return in.Units.Add(host.Unit{ID: owner})
	}
	addr, err := validateMetricsSettings(in.Settings)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", protectMetricsHandler(in.Handler, in.Settings.AllowedCIDRs, in.Settings.BearerToken))
	return registerListener(in.Units, Settings{Address: addr, TLSMode: "proxy"}, mux, in.Logger, owner, nil)
}
