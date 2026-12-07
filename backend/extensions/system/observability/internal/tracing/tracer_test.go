package tracing

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openzipkin/zipkin-go/model"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/operation"
	oteltrace "go.opentelemetry.io/otel/trace"
)

func dedicatedClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func mustNew(t *testing.T, settings Settings, c *http.Client, count func(string, int64), batch func(string, time.Duration)) *Tracer {
	t.Helper()
	tr, err := New(settings, c, count, batch)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestCollectorDecodesLocalAndPropagatedSpans(t *testing.T) {
	var mu sync.Mutex
	spans := map[string]model.SpanModel{}
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/api/v2/spans" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected collector request")
		}
		for _, k := range []string{"Authorization", "Cookie", "Traceparent", "Tracestate", "Baggage"} {
			if r.Header.Get(k) != "" {
				t.Error("ambient or recursive header on collector request")
			}
		}
		body, err := io.ReadAll(r.Body)
		var batch []model.SpanModel
		if err != nil || bytes.Contains(body, []byte("private-fixture")) || json.Unmarshal(body, &batch) != nil {
			t.Error("cannot safely decode collector batch")
		}
		mu.Lock()
		for _, s := range batch {
			if _, exists := spans[s.Name]; exists || s.LocalEndpoint == nil || s.LocalEndpoint.ServiceName != "kanri" {
				t.Error("duplicate span or wrong service")
			}
			spans[s.Name] = s
		}
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer collector.Close()
	const origin = "https://peer.test:443"
	endpoint := collector.URL + "/api/v2/spans"
	client := dedicatedClient(collector.Client().Transport)
	outgoing := mustNew(t, Settings{Endpoint: endpoint, SampleRatio: 1, AllowedOrigins: []string{origin}}, client, nil, nil)
	peer := mustNew(t, Settings{Endpoint: endpoint, TrustedPeers: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}, client, nil, nil)
	for _, tr := range []*Tracer{outgoing, peer} {
		startWorker(t, tr)
	}
	entry := operation.Info{Owner: "private-fixture-owner", Name: "private-fixture-route", CorrelationID: "private-fixture-correlation"}
	serverCtx, endServer := outgoing.Start(operation.With(t.Context(), entry), "http.server")
	sc := oteltrace.SpanContextFromContext(serverCtx)
	want := entry
	want.TraceLink = sc.TraceID().String()
	if got, ok := operation.From(serverCtx); !ok || got != want || !sc.IsSampled() {
		t.Fatal("trace link lost request identity or sampling")
	}
	clientCtx, endClient := outgoing.Start(serverCtx, "http.client")
	header := outgoing.Inject(clientCtx, "https://PEER.test")
	if len(header) != 55 || !strings.HasSuffix(header, "-01") {
		t.Fatal("missing W3C propagation")
	}
	peerCtx := peer.Extract(t.Context(), "127.0.0.1:8500", header)
	_, endPeer := peer.Start(peerCtx, "mail.delivery")
	_, endUnrelated := peer.Start(t.Context(), "database.transaction")
	_, endUnknown := outgoing.Start(serverCtx, "private-fixture-dynamic")
	_, endProbe := outgoing.Start(t.Context(), "http.server")
	endUnrelated(nil)
	endUnknown(nil)
	endProbe(telemetry.ErrRoutineProbe)
	endPeer(errors.New("private-fixture-cause"))
	endPeer(nil)
	endClient(nil)
	endServer(nil)
	for _, tr := range []*Tracer{outgoing, peer} {
		if err := tr.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	server, outbound, mail := spans["http.server"], spans["http.client"], spans["mail.delivery"]
	if len(spans) != 3 || server.ParentID != nil || outbound.ParentID == nil || mail.ParentID == nil ||
		*outbound.ParentID != server.ID || *mail.ParentID != outbound.ID || server.TraceID != outbound.TraceID ||
		server.TraceID != mail.TraceID || server.TraceID.String() != want.TraceLink || mail.ID == outbound.ID ||
		mail.Tags["error"] != "true" || len(mail.Tags) != 1 || len(server.Tags) != 0 {
		t.Fatal("collector did not receive the three expected causally linked spans")
	}
}

func TestTrustSamplingAndConfigurationIsolation(t *testing.T) {
	const header = "00-0000000000000000ffffffffffffffff-2222222222222222-00"
	peers := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	origins := []string{"https://example.test:443"}
	tr := mustNew(t, Settings{SampleRatio: 1, TrustedPeers: peers, AllowedOrigins: origins}, nil, nil, nil)
	peers[0], origins[0] = netip.MustParsePrefix("198.51.100.0/24"), "http://foreign.test"
	parent := tr.Extract(t.Context(), "192.0.2.3:1234", header)
	ctx, end := tr.Start(parent, "http.client")
	defer end(nil)
	if got := tr.Inject(ctx, "https://example.test"); got != header {
		t.Fatal("propagation-only instance changed the unexported hop's parent")
	}
	if info, _ := operation.From(ctx); info.TraceLink != header[3:35] {
		t.Fatal("propagation-only instance lost the upstream trace link")
	}
	for _, target := range []string{"https://other.example.test", "https://example.test:8443", "https://example.test/", "https://example.test?", "https://example.test#", "http://example.test", "https://example.test@foreign.test", "https://*.example.test", "https://[example.test]"} {
		if tr.Inject(ctx, target) != "" {
			t.Error("propagation escaped exact origin")
		}
	}
	for _, remote := range []string{"198.51.100.3:1234", "192.0.2.3", "unverified"} {
		if oteltrace.SpanContextFromContext(tr.Extract(ctx, remote, header)).IsValid() {
			t.Error("foreign or preexisting parent survived untrusted extraction")
		}
	}
	for _, input := range []string{strings.ToUpper(header), strings.Repeat("a", 1024), header + "-", "00-00000000000000000000000000000000-2222222222222222-01"} {
		if oteltrace.SpanContextFromContext(tr.Extract(ctx, "192.0.2.3:1234", input)).IsValid() {
			t.Error("invalid parent survived extraction")
		}
	}
	fresh := mustNew(t, Settings{}, nil, nil, nil)
	root, finish := fresh.Start(t.Context(), "http.server")
	defer finish(nil)
	other := oteltrace.SpanContextFromContext(root)
	if root != t.Context() || other.IsValid() || fresh.Inject(ctx, "https://example.test") != "" {
		t.Fatal("isolated instance inherited sampling or a peer policy")
	}
	local, finishLocal := tr.Start(t.Context(), "http.server")
	finishLocal(nil)
	if local != t.Context() || tr.Inject(local, "https://example.test") != "" {
		t.Fatal("propagation-only instance manufactured an unexported parent")
	}
	for _, ratio := range []float64{math.NaN(), math.Inf(1), -0.01, 1.01} {
		if _, err := New(Settings{SampleRatio: ratio}, nil, nil, nil); err == nil {
			t.Fatal("invalid sample ratio accepted")
		}
	}
}

func TestDefaultTracePathPreservesContextWithoutAllocations(t *testing.T) {
	tr := mustNew(t, Settings{SampleRatio: 0.1}, nil, nil, nil)
	ctx := operation.With(t.Context(), operation.Info{Owner: "fixture", TraceLink: "existing"})
	n := testing.AllocsPerRun(1000, func() {
		got := tr.Extract(ctx, "192.0.2.5:4100", "00-11111111111111111111111111111111-2222222222222222-01")
		got, finish := tr.Start(got, "http.server")
		finish(nil)
		if got != ctx || tr.Inject(got, "https://example.test") != "" {
			t.Fatal("default tracing modified the caller's context")
		}
	})
	if n != 0 {
		t.Fatalf("disabled trace allocated %v objects per request", n)
	}
}
