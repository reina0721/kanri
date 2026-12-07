package tracing

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func startWorker(t *testing.T, tr *Tracer) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := tr.Run(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		tr.Stop(ctx)
		select {
		case <-done:
		case <-ctx.Done():
			t.Error("reporter task did not terminate")
		}
	})
	startup, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := tr.WaitRunning(startup); err != nil {
		t.Fatal(err)
	}
	return done
}

type outcomes struct {
	mu     sync.Mutex
	counts map[string]int64
	calls  map[string]int
}

func (o *outcomes) count(outcome string, n int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.counts[outcome] += n
}

func (o *outcomes) batch(outcome string, _ time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls[outcome]++
}

func finishSpans(t *testing.T, tr *Tracer, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		_, finish := tr.Start(t.Context(), "http.client")
		finish(nil)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestQueueBackpressureAndShutdownAccountForEverySpan(t *testing.T) {
	entered := make(chan struct{})
	client := dedicatedClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		close(entered)
		<-req.Context().Done()
		return nil, req.Context().Err()
	}))
	counts := outcomes{counts: map[string]int64{}, calls: map[string]int{}}
	tr := mustNew(t, Settings{Endpoint: "https://collector.test/api/v2/spans", SampleRatio: 1}, client, counts.count, counts.batch)
	finishSpans(t, tr, batchCapacity)
	select {
	case <-entered:
		t.Fatal("sending before host Start")
	default:
	}
	done := startWorker(t, tr)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("worker never attempted the batch")
	}
	const overflow = 5
	finishSpans(t, tr, queueCapacity+overflow)
	counts.mu.Lock()
	dropped := counts.counts["dropped"]
	counts.mu.Unlock()
	if dropped != overflow {
		t.Fatal("queue overflows were not counted")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if !errors.Is(tr.Stop(ctx), context.DeadlineExceeded) {
		t.Fatal("stalled collector ignored the shutdown deadline")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("in-flight transport did not observe cancellation")
	}
	finishSpans(t, tr, 1)
	if err := tr.reporter.Close(); err != nil {
		t.Fatal(err)
	}
	counts.mu.Lock()
	defer counts.mu.Unlock()
	if counts.counts["dropped"] != batchCapacity+queueCapacity+overflow+1 || counts.calls["dropped"] != 1 || len(counts.counts) != 1 {
		t.Fatal("backpressure, aborted batch and post-stop samples were not accounted for exactly once")
	}
}

func TestRejectedBatchesDoNotRetryOrFollowRedirects(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTemporaryRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var attempts atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if r.URL.Path != "/api/v2/spans" {
					t.Error("redirect transmitted the batch to an unselected collector path")
				}
				w.Header().Set("Location", "/forbidden")
				w.WriteHeader(status)
				io.WriteString(w, "private-fixture-remote-error")
			}))
			defer srv.Close()
			o := outcomes{counts: map[string]int64{}, calls: map[string]int{}}
			tr := mustNew(t, Settings{Endpoint: srv.URL + "/api/v2/spans", SampleRatio: 1}, dedicatedClient(srv.Client().Transport), o.count, o.batch)
			startWorker(t, tr)
			finishSpans(t, tr, 3)
			if err := tr.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			if attempts.Load() != 1 || o.counts["error"] != 3 || o.calls["error"] != 1 {
				t.Fatal("rejected batch did not produce one bounded diagnostic and three failed spans")
			}
		})
	}
}

func TestRollbackBeforeTaskStartDoesNotSend(t *testing.T) {
	client := dedicatedClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("collector contacted before Start")
		return nil, nil
	}))
	o := outcomes{counts: map[string]int64{}, calls: map[string]int{}}
	tr := mustNew(t, Settings{Endpoint: "https://collector.test/api/v2/spans", SampleRatio: 1}, client, o.count, o.batch)
	finishSpans(t, tr, 2)
	if err := tr.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := tr.Run(t.Context()); err != nil || o.counts["dropped"] != 2 || len(o.calls) != 0 {
		t.Fatal("startup rollback lost its queued count or contacted the receiver")
	}
	if err := tr.WaitRunning(t.Context()); err == nil {
		t.Fatal("rolled-back worker acknowledged startup")
	}
}

func TestRealTracerIgnoresProcessConfiguration(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Use fresh processes to exercise SDK package initialization and never pass
	// real credentials or network settings into the child.
	for _, tc := range []struct {
		name string
		env  []string
	}{
		{"clean", []string{}},
		{"sampler", []string{"OTEL_TRACES_SAMPLER=private-fixture-invalid"}},
		{"resource", []string{"OTEL_RESOURCE_ATTRIBUTES=private-fixture-invalid"}},
		{"attributes", []string{"OTEL_RESOURCE_ATTRIBUTES=service.name=private-fixture-service"}},
		{"network", []string{"OTEL_EXPORTER_OTLP_HEADERS=Authorization=private-fixture-header", "ZIPKIN_ENDPOINT=http://127.0.0.1:9", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, program, "-test.run=^TestCollectorDecodesLocalAndPropagatedSpans$")
			child.Env = tc.env
			var stdout, stderr bytes.Buffer
			child.Stdout, child.Stderr = &stdout, &stderr
			if err := child.Run(); err != nil || stderr.Len() != 0 || !bytes.Equal(bytes.TrimSpace(stdout.Bytes()), []byte("PASS")) {
				t.Fatal("isolated tracer process emitted an unexpected diagnostic or failed the decoded collector checks")
			}
		})
	}
}
