package tracing

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/openzipkin/zipkin-go/model"
	"go.opentelemetry.io/otel/propagation"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// CanonicalOrigin compares complete origins, including their effective port.
func CanonicalOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil ||
		u.Hostname() == "" || u.EscapedPath() != "" || strings.ContainsAny(raw, "?#*%") || strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
	} else if strings.ContainsAny(u.Host, "[]") || strings.Contains(host, ":") {
		return "", false
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", false
	}
	return u.Scheme + "://" + net.JoinHostPort(host, strconv.FormatUint(n, 10)), true
}

func (t *Tracer) Extract(ctx context.Context, remoteAddr, traceparent string) context.Context {
	if t.sdk == nil && len(t.peers) == 0 && len(t.origins) == 0 {
		return ctx
	}
	// HTTP supplies the actual connected peer as host:port. Never consult forwarding headers.
	// A previous HTTP adapter's ambient span must not bypass this instance's trust policy.
	if oteltrace.SpanContextFromContext(ctx).IsValid() {
		ctx = oteltrace.ContextWithSpanContext(ctx, oteltrace.SpanContext{})
	}
	if len(t.peers) == 0 || traceparent == "" {
		return ctx
	}
	remote, err := netip.ParseAddrPort(remoteAddr)
	if err != nil || len(traceparent) < 55 || len(traceparent) > 256 || (strings.HasPrefix(traceparent, "00-") && len(traceparent) != 55) {
		return ctx
	}
	for _, prefix := range t.peers {
		if prefix.Contains(remote.Addr()) || prefix.Contains(remote.Addr().Unmap()) {
			return propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": traceparent})
		}
	}
	return ctx
}

func (t *Tracer) Inject(ctx context.Context, destination string) string {
	if len(t.origins) == 0 || !oteltrace.SpanContextFromContext(ctx).IsValid() {
		return ""
	}
	origin, ok := CanonicalOrigin(destination)
	if !ok {
		return ""
	}
	if _, allowed := t.origins[origin]; !allowed {
		return ""
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	return carrier["traceparent"]
}

func toZipkin(sc oteltrace.SpanContext) model.SpanContext {
	tid, sid := sc.TraceID(), sc.SpanID()
	sampled := sc.IsSampled()
	return model.SpanContext{
		TraceID: model.TraceID{High: binary.BigEndian.Uint64(tid[:8]), Low: binary.BigEndian.Uint64(tid[8:])},
		ID:      model.ID(binary.BigEndian.Uint64(sid[:])),
		Sampled: &sampled,
	}
}

func fromZipkin(sc model.SpanContext) oteltrace.SpanContext {
	var tid oteltrace.TraceID
	var sid oteltrace.SpanID
	binary.BigEndian.PutUint64(tid[:8], sc.TraceID.High)
	binary.BigEndian.PutUint64(tid[8:], sc.TraceID.Low)
	binary.BigEndian.PutUint64(sid[:], uint64(sc.ID))
	var flags oteltrace.TraceFlags
	if sc.Sampled != nil && *sc.Sampled {
		flags = oteltrace.FlagsSampled
	}
	return oteltrace.NewSpanContext(oteltrace.SpanContextConfig{TraceID: tid, SpanID: sid, TraceFlags: flags})
}
