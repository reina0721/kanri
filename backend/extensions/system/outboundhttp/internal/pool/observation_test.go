package pool

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type spanKey struct{}

type recordingObserver struct {
	allowed string
	peers   []string
	samples []telemetry.Sample
	changes []int64
	ended   []error
}

func (o *recordingObserver) Start(ctx context.Context, name string) (context.Context, func(error)) {
	return context.WithValue(ctx, spanKey{}, name), func(err error) { o.ended = append(o.ended, err) }
}
func (o *recordingObserver) Record(_ context.Context, s telemetry.Sample) {
	o.samples = append(o.samples, s)
}
func (o *recordingObserver) Active(_ context.Context, _ string, n int64) {
	o.changes = append(o.changes, n)
}
func (o *recordingObserver) Extract(ctx context.Context, _, _ string) context.Context { return ctx }
func (o *recordingObserver) Inject(ctx context.Context, origin string) string {
	o.peers = append(o.peers, origin)
	if origin == o.allowed && ctx.Value(spanKey{}) == "http.client" {
		return "00-11111111111111111111111111111111-2222222222222222-01"
	}
	return ""
}

func TestObserveRechecksOriginOnRedirectWithoutSharingHeadersOrRawData(t *testing.T) {
	// Ensure even a fast loopback response spans a measurable clock tick.
	const responseDelay = 5 * time.Millisecond
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(responseDelay)
		if r.Header.Get("Traceparent") != "" || r.Header.Get("Baggage") != "" || r.Header.Get("Tracestate") != "" {
			t.Error("trace fields reached unselected origin")
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "provider-body")
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(responseDelay)
		if r.Header.Get("Traceparent") != "00-11111111111111111111111111111111-2222222222222222-01" || r.Header.Get("Baggage") != "" {
			t.Error("selected origin received the wrong propagation")
		}
		http.Redirect(w, r, destination.URL+"/private-path?input=private-value", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	o := &recordingObserver{allowed: source.URL}
	client := &http.Client{Transport: Observe(http.DefaultTransport.(*http.Transport).Clone(), o)}
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, source.URL+"/private-path?input=private-value", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header["traceparent"] = []string{"caller-supplied"}
	request.Header.Set("Baggage", "private-baggage")
	request.Header.Set("Tracestate", "private-state")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusServiceUnavailable || string(body) != "provider-body" {
		t.Fatal("transport changed the dependency response")
	}
	if !slices.Equal(o.peers, []string{source.URL, destination.URL}) || !slices.Equal(o.changes, []int64{1, -1, 1, -1}) {
		t.Fatal("origin decisions or in-flight balance changed")
	}
	if len(o.samples) != 2 || o.samples[0].Outcome != "success" || o.samples[1].Outcome != "server_error" || o.ended[0] != nil || !errors.Is(o.ended[1], dependencyFailure) {
		t.Fatal("redirect and dependency failure must be separate observations")
	}
	for _, sample := range o.samples {
		if sample.Signal != "http.client" || sample.Operation != "request" || strings.Contains(sample.Outcome, "private") || sample.Duration < responseDelay {
			t.Fatalf("outbound observation contains an invalid dimension: %+v", sample)
		}
	}
	if request.Header.Get("Baggage") != "private-baggage" || request.Header["traceparent"][0] != "caller-supplied" {
		t.Fatal("outbound transport mutated caller-owned headers")
	}
}
