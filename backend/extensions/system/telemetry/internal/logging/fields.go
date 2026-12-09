package logging

import (
	"log/slog"
	"math"
	"net/netip"
	"strings"
)

// Each admitted message has a static category and an event-specific set of
// fields. Unknown text, attribute keys and application objects never reach JSON.
func event(msg string) (string, string) {
	switch msg {
	case "http request":
		return msg, "access"
	case "request panicked", "HTTP server error", "HTTP handlers still running after drain", "metrics listener unavailable", "log control listener unavailable":
		return msg, "fault"
	case "using a temporary localhost TLS certificate", "HTTP listening", "metrics listening", "log control listening":
		return msg, "lifecycle"
	case "setup activation failed", "general verification email expiry copy mismatch", "two-factor verification email expiry copy mismatch":
		return msg, "configuration"
	case "audit persistence unavailable", "audit journal full", "audit replay unavailable", "audit fact queued":
		return msg, "audit_health"
	case "video search index reconciliation failed":
		return msg, "repair"
	default:
		return "unclassified event", "application"
	}
}

const maxAttrs = 32

type fields struct {
	method, status, duration, address, tls, count slog.Value
	stage, reason, timeoutSeconds                 slog.Value
}

func (f *fields) collect(a slog.Attr, budget *int, depth int) {
	if *budget == 0 {
		return
	}
	*budget = *budget - 1
	v := a.Value
	if a.Key == "" && v.Kind() == slog.KindGroup && depth < 4 {
		for _, sub := range v.Group() {
			f.collect(sub, budget, depth+1)
			if *budget == 0 {
				break
			}
		}
		return
	}
	// Inspect only native values. In particular, never Resolve a LogValuer
	// or hand a KindAny to a formatter, marshaler or downstream handler.
	switch a.Key {
	case "stage":
		if v.Kind() == slog.KindString {
			switch v.String() {
			case "probe", "persist", "build", "host", "start", "bootstrap", "commit":
				f.stage = slog.StringValue(strings.Clone(v.String()))
			}
		}
	case "reason":
		if v.Kind() == slog.KindString {
			switch v.String() {
			case "setup.probe_failed", "setup.apply_failed", "setup.timeout", "setup.canceled", "setup.rollback_failed", "permission_denied":
				f.reason = slog.StringValue(strings.Clone(v.String()))
			}
		}
	case "timeoutSeconds":
		if v.Kind() == slog.KindFloat64 && v.Float64() >= 0 && !math.IsInf(v.Float64(), 1) {
			f.timeoutSeconds = v
		}
	case "method":
		if v.Kind() != slog.KindString {
			return
		}
		switch v.String() {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE":
			f.method = slog.StringValue(strings.Clone(v.String()))
		default:
			f.method = slog.StringValue("OTHER")
		}
	case "status":
		if v.Kind() == slog.KindInt64 && v.Int64() >= 100 && v.Int64() <= 599 {
			f.status = v
		}
	case "duration":
		if v.Kind() == slog.KindDuration && v.Duration() >= 0 {
			f.duration = v
		}
	case "tls":
		if v.Kind() == slog.KindBool {
			f.tls = v
		}
	case "count":
		if v.Kind() == slog.KindInt64 && v.Int64() >= 0 {
			f.count = v
		}
	case "address":
		if v.Kind() == slog.KindString && len(v.String()) <= 128 {
			if ap, err := netip.ParseAddrPort(v.String()); err == nil && ap.Port() > 0 {
				f.address = slog.StringValue(netip.AddrPortFrom(ap.Addr().WithZone(""), ap.Port()).String())
			}
		}
	}
}

func (f fields) appendTo(r *slog.Record, msg string) {
	add := func(key string, value slog.Value) {
		if value.Kind() != slog.KindAny {
			r.AddAttrs(slog.Attr{Key: key, Value: value})
		}
	}
	switch msg {
	case "setup activation failed":
		add("stage", f.stage)
		add("reason", f.reason)
		add("timeoutSeconds", f.timeoutSeconds)
	case "http request":
		add("method", f.method)
		add("status", f.status)
		add("duration", f.duration)
	case "request panicked":
		add("method", f.method)
	case "HTTP listening":
		add("address", f.address)
		add("tls", f.tls)
	case "metrics listening":
		add("metrics_address", f.address)
	case "log control listening":
		add("control_address", f.address)
	case "HTTP handlers still running after drain":
		add("count", f.count)
	}
}
