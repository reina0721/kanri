package tracing

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// SettingsProviders collects passive observability settings providers during assembly.
type SettingsProviders struct {
	mu    sync.RWMutex
	items []telemetry.SettingsProvider
	seen  map[string]struct{}
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{seen: make(map[string]struct{})}
}

func (*SettingsProviders) ProviderID(item telemetry.SettingsProvider) string {
	return item.ID
}

func (p *SettingsProviders) AddSettingsProvider(item telemetry.SettingsProvider) error {
	id := strings.TrimSpace(item.ID)
	if id == "" || item.Load == nil {
		return errors.New("observability settings provider requires id and load callback")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.seen[id]; exists {
		return fmt.Errorf("duplicate observability settings provider %q", id)
	}
	p.seen[id] = struct{}{}
	p.items = append(p.items, telemetry.SettingsProvider{ID: id, Load: item.Load})
	return nil
}

func (p *SettingsProviders) load(ctx context.Context) (telemetry.TraceRuntimeSettings, bool) {
	if p == nil {
		return telemetry.TraceRuntimeSettings{}, false
	}
	p.mu.RLock()
	items := slices.Clone(p.items)
	p.mu.RUnlock()
	for _, item := range items {
		cfg, found, err := item.Load(ctx)
		if err == nil && found {
			return cfg, true
		}
	}
	return telemetry.TraceRuntimeSettings{}, false
}

func useOTLPProtocol(s Settings) bool {
	if s.Endpoint == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(s.Protocol)) {
	case "otlp":
		return true
	case "zipkin", "legacy":
		return false
	default:
		return strings.HasSuffix(strings.TrimRight(s.Endpoint, "/"), "/v1/traces")
	}
}

func newOTLPProvider(s Settings, client *http.Client) (*sdktrace.TracerProvider, error) {
	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpointURL(s.Endpoint),
		otlptracehttp.WithTimeout(client.Timeout),
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}),
	}
	if u, err := url.Parse(s.Endpoint); err == nil && u.Scheme == "https" {
		if tr, ok := client.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil {
			opts = append(opts, otlptracehttp.WithTLSClientConfig(tr.TLSClientConfig.Clone()))
		} else {
			opts = append(opts, otlptracehttp.WithTLSClientConfig(&tls.Config{MinVersion: tls.VersionTLS12}))
		}
	}
	exp, err := otlptracehttp.New(context.Background(), opts...)
	if err != nil {
		return nil, fmt.Errorf("cannot initialize otlp trace exporter: %w", err)
	}
	res := resource.NewSchemaless(attribute.String("service.name", "kanri"))
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(
			exp,
			sdktrace.WithMaxQueueSize(queueCapacity),
			sdktrace.WithMaxExportBatchSize(batchCapacity),
			sdktrace.WithBatchTimeout(flushInterval),
			sdktrace.WithExportTimeout(stopBudget),
		),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(s.SampleRatio))),
	)
	return tp, nil
}

func spanGroupOf(name string) (group string, kind oteltrace.SpanKind, ok bool) {
	switch name {
	case "http.server":
		return "http", oteltrace.SpanKindServer, true
	case "http.client":
		return "http", oteltrace.SpanKindClient, true
	case "database.transaction":
		return "database", oteltrace.SpanKindClient, true
	case "mail.delivery":
		return "mail", oteltrace.SpanKindClient, true
	case "blob.op", "storage.mobility":
		return "storage", oteltrace.SpanKindClient, true
	case "search.query":
		return "search", oteltrace.SpanKindInternal, true
	case "preview.convert":
		return "preview", oteltrace.SpanKindInternal, true
	case "domainevents.outbox":
		return "outbox", oteltrace.SpanKindInternal, true
	default:
		if strings.HasPrefix(name, "jobs.") {
			return "jobs", oteltrace.SpanKindInternal, true
		}
		return "", oteltrace.SpanKindInternal, false
	}
}

func (t *Tracer) startOTLP(ctx context.Context, name string, kind oteltrace.SpanKind) (context.Context, func(error)) {
	child, span := t.otelTracer.Start(ctx, name, oteltrace.WithSpanKind(kind))
	sc := span.SpanContext()
	if sc.IsValid() {
		child = link(child, sc)
	}
	var finished sync.Once
	return child, func(err error) {
		finished.Do(func() {
			if name == "http.server" && err == telemetry.ErrRoutineProbe {
				return
			}
			if err != nil {
				span.SetStatus(codes.Error, "error")
			}
			span.End()
		})
	}
}
