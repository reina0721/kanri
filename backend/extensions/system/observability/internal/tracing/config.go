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
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") {
		return false
	}
	if _, ok := CanonicalOrigin(u.Scheme + "://" + u.Host); !ok {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if u.Scheme == "https" {
		return isValidEndpointHost(host)
	}
	if u.Scheme != "http" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return isInternalHTTPCollectorHost(host)
}

func isValidEndpointHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsValid() {
		return true
	}
	return isRFC1123Hostname(host)
}

func isInternalHTTPCollectorHost(host string) bool {
	if !isRFC1123Hostname(host) {
		return false
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		// Single-label Docker/Compose/K8s service names (e.g. otel-collector, jaeger, tempo) or localhost.
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".svc", ".cluster.local", ".lan", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func isRFC1123Hostname(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}
