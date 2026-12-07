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
	"time"

	zipkin "github.com/openzipkin/zipkin-go"
	"github.com/openzipkin/zipkin-go/model"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
	oteltrace "go.opentelemetry.io/otel/trace"
)

type Settings struct {
	Endpoint       string
	SampleRatio    float64
	TrustedPeers   []netip.Prefix
	AllowedOrigins []string
}

type Tracer struct {
	sdk      *zipkin.Tracer
	reporter *batchReporter
	peers    []netip.Prefix
	origins  map[string]struct{}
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
		reporter: newReporter(s.Endpoint, client, count, batch),
		peers:    slices.Clone(s.TrustedPeers), origins: origins,
	}
	if s.Endpoint == "" {
		return t, nil
	}
	// The high 53 bits of a random 64-bit word permit deterministic sampling of a
	// trace ID without the rounding bias of converting a full uint64 to float64.
	threshold := uint64(s.SampleRatio * (1 << 53))
	sdk, err := zipkin.NewTracer(t.reporter,
		zipkin.WithLocalEndpoint(&model.Endpoint{ServiceName: "kanri"}),
		zipkin.WithSampler(func(id uint64) bool { return id>>11 < threshold }),
		zipkin.WithIDGenerator(secureIDs{}), zipkin.WithSharedSpans(false), zipkin.WithNoopSpan(true))
	if err != nil {
		return nil, errors.New("cannot initialize trace provider")
	}
	t.sdk = sdk
	return t, nil
}

func (t *Tracer) Run(ctx context.Context) error  { return t.reporter.run(ctx) }
func (t *Tracer) Stop(ctx context.Context) error { return t.reporter.stop(ctx) }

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
	if t.sdk == nil && len(t.peers) == 0 && len(t.origins) == 0 {
		return ctx, ignoreEnd
	}
	var kind model.Kind
	switch name {
	case "http.server":
		kind = model.Server
	case "http.client", "database.transaction", "mail.delivery":
		kind = model.Client
	default:
		return ctx, ignoreEnd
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
