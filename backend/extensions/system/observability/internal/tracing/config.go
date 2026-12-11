package tracing

import (
	"context"
	"math"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

func Load(ctx context.Context, section config.Section) (Settings, error) {
	var cfg Settings
	if err := ctx.Err(); err != nil {
		return cfg, err
	}
	cfg.Endpoint, _ = section.Lookup("TELEMETRY_TRACE_ENDPOINT")
	if cfg.Endpoint != "" && !validEndpoint(cfg.Endpoint) {
		return Settings{}, &config.FieldError{Field: "TELEMETRY_TRACE_ENDPOINT"}
	}
	if raw, _ := section.Lookup("TELEMETRY_TRACE_PROTOCOL"); strings.TrimSpace(raw) != "" {
		proto := strings.ToLower(strings.TrimSpace(raw))
		switch proto {
		case "auto", "otlp", "legacy", "zipkin":
			cfg.Protocol = proto
		default:
			return Settings{}, &config.FieldError{Field: "TELEMETRY_TRACE_PROTOCOL"}
		}
	}
	cfg.SampleRatio = 0.1
	if raw, _ := section.Lookup("TELEMETRY_TRACE_SAMPLE_RATIO"); raw != "" {
		ratio, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
			return Settings{}, &config.FieldError{Field: "TELEMETRY_TRACE_SAMPLE_RATIO"}
		}
		cfg.SampleRatio = ratio
	}
	if raw, _ := section.Lookup("TELEMETRY_TRUSTED_PEERS"); raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(part))
			if err != nil {
				return Settings{}, &config.FieldError{Field: "TELEMETRY_TRUSTED_PEERS"}
			}
			cfg.TrustedPeers = append(cfg.TrustedPeers, prefix.Masked())
		}
	}
	if raw, _ := section.Lookup("TELEMETRY_TRACE_ORIGINS"); raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			origin, ok := CanonicalOrigin(strings.TrimSpace(part))
			if !ok {
				return Settings{}, &config.FieldError{Field: "TELEMETRY_TRACE_ORIGINS"}
			}
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		}
	}
	return cfg, nil
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") || u.Path == "" {
		return false
	}
	if _, ok := CanonicalOrigin(u.Scheme + "://" + u.Host); !ok {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "http" && err == nil && ip.IsLoopback()
}
