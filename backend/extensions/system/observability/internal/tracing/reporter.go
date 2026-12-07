package tracing

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/openzipkin/zipkin-go/model"
	"github.com/openzipkin/zipkin-go/reporter"
)

const (
	queueCapacity = 256
	batchCapacity = 32
	flushInterval = 250 * time.Millisecond
	stopBudget    = 3 * time.Second
)

type batchReporter struct {
	endpoint string
	client   *http.Client
	count    func(string, int64)
	batch    func(string, time.Duration)

	mu      sync.Mutex
	queue   chan model.SpanModel
	ready   chan struct{}
	done    chan struct{}
	started bool
	closed  bool
	cancel  context.CancelFunc
}

func newReporter(endpoint string, client *http.Client, count func(string, int64), batch func(string, time.Duration)) *batchReporter {
	r := &batchReporter{endpoint: endpoint, client: client, count: count, batch: batch}
	if endpoint != "" {
		r.queue = make(chan model.SpanModel, queueCapacity)
		r.ready = make(chan struct{})
		r.done = make(chan struct{})
	}
	return r
}

// Send is called by the SDK on the caller's goroutine. Network work belongs to Run.
func (r *batchReporter) Send(s model.SpanModel) {
	if r.queue == nil {
		return
	}
	r.mu.Lock()
	if !r.closed {
		select {
		case r.queue <- s:
			r.mu.Unlock()
			return
		default:
		}
	}
	r.mu.Unlock()
	r.recordCount("dropped", 1)
}

func (r *batchReporter) recordCount(outcome string, n int) {
	if n > 0 && r.count != nil {
		r.count(outcome, int64(n))
	}
}

// Close satisfies the upstream Reporter interface, including its lack of a context.
// The host calls stop with its own, possibly shorter, shutdown deadline.
func (r *batchReporter) Close() error { return r.stop(context.Background()) }

func (r *batchReporter) stop(ctx context.Context) error {
	if r.queue == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, stopBudget)
	defer cancel()
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.queue)
		if !r.started {
			// Startup rolled back before the task acquired the queue.
			n := len(r.queue)
			for range r.queue {
			}
			r.mu.Unlock()
			r.recordCount("dropped", n)
			close(r.done)
			return nil
		}
	}
	interrupt := r.cancel
	r.mu.Unlock()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		select {
		case <-r.done:
			return nil
		default:
		}
		if interrupt != nil {
			interrupt()
		}
		return ctx.Err()
	}
}

func (r *batchReporter) run(ctx context.Context) error {
	if r.queue == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	if r.started {
		r.mu.Unlock()
		return errors.New("trace reporter already started")
	}
	ctx, cancel := context.WithCancel(ctx)
	r.cancel, r.started = cancel, true
	close(r.ready)
	r.mu.Unlock()

	spans := make([]*model.SpanModel, 0, batchCapacity)
	flush := func() {
		if len(spans) != 0 {
			r.export(ctx, spans)
			clear(spans)
			spans = spans[:0]
		}
	}
	defer func() {
		cancel()
		r.mu.Lock()
		if !r.closed {
			r.closed = true
			close(r.queue)
		}
		n := len(spans) + len(r.queue)
		for range r.queue {
		}
		r.mu.Unlock()
		r.recordCount("dropped", n)
		close(r.done)
	}()
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case span, open := <-r.queue:
			if !open {
				flush()
				return nil
			}
			spans = append(spans, &span)
			if len(spans) == cap(spans) {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
	return nil
}

// A batch is attempted once. The outcome and duration are the only outputs exposed
// to diagnostics; neither remote response data nor transport errors leave the exporter.
func (r *batchReporter) export(ctx context.Context, spans []*model.SpanModel) {
	started := time.Now()
	outcome := "error"
	defer func() {
		r.recordCount(outcome, len(spans))
		if r.batch != nil {
			r.batch(outcome, time.Since(started))
		}
	}()
	wire := reporter.JSONSerializer{}
	data, err := wire.Serialize(spans)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", wire.ContentType())
	res, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			outcome = "dropped"
		}
		return
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		outcome = "ok"
	}
}
