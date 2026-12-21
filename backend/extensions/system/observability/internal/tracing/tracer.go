// Package tracing owns an instance-local Zipkin tracer and its bounded reporter.
package tracing

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	zipkin "github.com/openzipkin/zipkin-go"
	"github.com/openzipkin/zipkin-go/model"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
)

type Settings struct {
	Endpoint       string
	Protocol       string
	SampleRatio    float64
	TrustedPeers   []netip.Prefix
	AllowedOrigins []string
}

type cachedDynamicPolicy struct {
	loadedAt time.Time
	hasValue bool
	cfg      telemetry.TraceRuntimeSettings
}

type Tracer struct {
	sdk        *zipkin.Tracer
	reporter   *batchReporter
	otelTP     *sdktrace.TracerProvider
	otelTracer oteltrace.Tracer
	dynSampler *dynamicRatioSampler
	peers      []netip.Prefix
	origins    map[string]struct{}

	providers atomic.Pointer[SettingsProviders]
	policyMu  sync.RWMutex
	policy    cachedDynamicPolicy
}

// New performs no I/O. The owner supplies a dedicated, non-instrumented collector client
// and starts Run under the host supervisor only when an endpoint is configured.
func New(s Settings, client *http.Client, count func(string, int64), batch func(string, time.Duration)) (*Tracer, error) {
	if math.IsNaN(s.SampleRatio) || s.SampleRatio < 0 || s.SampleRatio > 1 {
		return nil, errors.New("invalid trace sample ratio")
	}
	if s.Endpoint != "" && (client == nil || client.Transport == nil || client.Timeout <= 0 || client.CheckRedirect == nil) {
		return nil, errors.New("trace collector requires a dedicated bounded client")
	}
	origins := make(map[string]struct{}, len(s.AllowedOrigins))
	for _, raw := range s.AllowedOrigins {
		origin, ok := CanonicalOrigin(raw)
		if !ok {
			return nil, errors.New("invalid trace propagation origin")
		}
		origins[origin] = struct{}{}
	}
	for _, peer := range s.TrustedPeers {
		if !peer.IsValid() {
			return nil, errors.New("invalid trace propagation peer")
		}
	}
	t := &Tracer{
		dynSampler: newDynamicRatioSampler(s.SampleRatio),
		peers:      slices.Clone(s.TrustedPeers),
		origins:    origins,
	}
	if s.Endpoint == "" {
		t.reporter = newReporter("", client, count, batch)
		return t, nil
	}
	if useOTLPProtocol(s) {
		tp, err := newOTLPProvider(s, client, t.dynSampler)
		if err != nil {
			return nil, err
		}
		t.otelTP = tp
		t.otelTracer = tp.Tracer("kanri")
		t.reporter = newReporter("", client, count, batch)
		return t, nil
	}
	t.reporter = newReporter(s.Endpoint, client, count, batch)
	// The high 53 bits of a random 64-bit word permit deterministic sampling of a
	// trace ID without the rounding bias of converting a full uint64 to float64.
	sdk, err := zipkin.NewTracer(t.reporter,
		zipkin.WithLocalEndpoint(&model.Endpoint{ServiceName: "kanri"}),
		zipkin.WithSampler(func(id uint64) bool {
			threshold := uint64(t.dynSampler.Ratio() * (1 << 53))
			return id>>11 < threshold
		}),
		zipkin.WithIDGenerator(secureIDs{}), zipkin.WithSharedSpans(false), zipkin.WithNoopSpan(true))
	if err != nil {
		return nil, errors.New("cannot initialize trace provider")
	}
	t.sdk = sdk
	return t, nil
}

func (t *Tracer) SetSettingsProviders(p *SettingsProviders) {
	t.providers.Store(p)
}

func (t *Tracer) dynamicAllowed(ctx context.Context, group string) bool {
	p := t.providers.Load()
	if p == nil {
		return true
	}
	now := time.Now()
	t.policyMu.RLock()
	cached := t.policy
	t.policyMu.RUnlock()
	if !cached.loadedAt.IsZero() && now.Sub(cached.loadedAt) < 5*time.Second {
		if !cached.hasValue {
			return true
		}
		if !cached.cfg.Enabled {
			return false
		}
		return len(cached.cfg.EnabledSpanGroups) == 0 || slices.Contains(cached.cfg.EnabledSpanGroups, group)
	}
	cfg, found := p.load(ctx)
	t.policyMu.Lock()
	t.policy = cachedDynamicPolicy{loadedAt: now, hasValue: found, cfg: cfg}
	t.policyMu.Unlock()
	if !found {
		return true
	}
	if t.dynSampler != nil && !math.IsNaN(cfg.SampleRatio) && cfg.SampleRatio >= 0 && cfg.SampleRatio <= 1 {
		t.dynSampler.SetRatio(cfg.SampleRatio)
	}
	if !cfg.Enabled {
		return false
	}
	return len(cfg.EnabledSpanGroups) == 0 || slices.Contains(cfg.EnabledSpanGroups, group)
}

func (t *Tracer) Run(ctx context.Context) error {
	if t.otelTP != nil {
		<-ctx.Done()
		return nil
	}
	return t.reporter.run(ctx)
}

func (t *Tracer) Stop(ctx context.Context) error {
	if t.otelTP != nil {
		stopCtx, cancel := context.WithTimeout(ctx, stopBudget)
		defer cancel()
		return t.otelTP.Shutdown(stopCtx)
	}
	return t.reporter.stop(ctx)
}

// WaitRunning lets host Start publish readiness only after the task has claimed its queue.
func (t *Tracer) WaitRunning(ctx context.Context) error {
	if t.reporter.ready == nil {
		return nil
	}
	select {
	case <-t.reporter.ready:
		return nil
	case <-t.reporter.done:
		return errors.New("trace reporter stopped before startup")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *Tracer) Start(ctx context.Context, name string) (context.Context, func(error)) {
	if t.sdk == nil && t.otelTracer == nil && len(t.peers) == 0 && len(t.origins) == 0 {
		return ctx, ignoreEnd
	}
	group, otelKind, ok := spanGroupOf(name)
	if !ok {
		return ctx, ignoreEnd
	}
	if !t.dynamicAllowed(ctx, group) {
		return ctx, ignoreEnd
	}
	if t.otelTracer != nil {
		return t.startOTLP(ctx, name, otelKind)
	}
	var kind model.Kind
	if otelKind == oteltrace.SpanKindServer {
		kind = model.Server
	} else {
		kind = model.Client
	}
	parent := oteltrace.SpanContextFromContext(ctx)
	if t.sdk == nil {
		// A relay without a receiver preserves the real upstream span ID so the
		// next recording service can link to a span that was actually exported.
		if parent.IsValid() {
			ctx = link(ctx, parent)
		}
		return ctx, ignoreEnd
	}
	opts := []zipkin.SpanOption{zipkin.Kind(kind)}
	if parent.IsValid() {
		opts = append(opts, zipkin.Parent(toZipkin(parent)))
	}
	span := t.sdk.StartSpan(name, opts...)
	current := fromZipkin(span.Context())
	child := link(oteltrace.ContextWithSpanContext(ctx, current), current)
	var finished sync.Once
	return child, func(err error) {
		finished.Do(func() {
			if name == "http.server" && err == telemetry.ErrRoutineProbe {
				return
			}
			if err != nil {
				span.Tag("error", "true")
			}
			span.Finish()
		})
	}
}

func ignoreEnd(error) {}

func link(ctx context.Context, sc oteltrace.SpanContext) context.Context {
	info, _ := operation.From(ctx)
	id := sc.TraceID().String()
	if info.TraceLink == id {
		return ctx
	}
	info.TraceLink = id
	return operation.With(ctx, info)
}

type secureIDs struct{}

func randomWord() uint64 {
	var b [8]byte
	for {
		rand.Read(b[:])
		if n := binary.BigEndian.Uint64(b[:]); n != 0 {
			return n
		}
	}
}

func (secureIDs) TraceID() model.TraceID {
	return model.TraceID{High: randomWord(), Low: randomWord()}
}
func (secureIDs) SpanID(model.TraceID) model.ID { return model.ID(randomWord()) }
