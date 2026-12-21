package pool

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type observedTransport struct {
	next     http.RoundTripper
	observer telemetry.Observer
}

func Observe(next http.RoundTripper, observer telemetry.Observer) http.RoundTripper {
	return &observedTransport{next: next, observer: observer}
}

var dependencyFailure = errors.New("HTTP dependency failed")

// Each RoundTrip is one attempt to one actual destination. Redirects and SDK
// retries each receive their own span and propagation decision.
func (t *observedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, end := t.observer.Start(r.Context(), "http.client")
	start := time.Now()
	outcome, reason := "error", dependencyFailure
	t.observer.Active(ctx, "http.client", 1)
	defer func() {
		t.observer.Active(ctx, "http.client", -1)
		t.observer.Record(ctx, telemetry.Sample{Signal: "http.client", Operation: "request", Outcome: outcome, Duration: time.Since(start)})
		end(reason)
	}()
	next := r.WithContext(ctx)
	next.Header = r.Header.Clone()
	for key := range next.Header {
		if strings.EqualFold(key, "traceparent") || strings.EqualFold(key, "tracestate") || strings.EqualFold(key, "baggage") {
			delete(next.Header, key)
		}
	}
	if parent := t.observer.Inject(ctx, next.URL.Scheme+"://"+next.URL.Host); parent != "" {
		if next.Header == nil {
			next.Header = make(http.Header)
		}
		next.Header.Set("Traceparent", parent)
	}
	response, err := t.next.RoundTrip(next)
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		outcome, reason = "canceled", context.Canceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		outcome, reason = "timeout", context.DeadlineExceeded
	case err != nil || response == nil:
		outcome, reason = "error", dependencyFailure
	case response.StatusCode >= 500:
		outcome, reason = "server_error", dependencyFailure
	case response.StatusCode >= 400:
		outcome, reason = "client_error", dependencyFailure
	default:
		outcome, reason = "success", nil
	}
	return response, err
}

func (t *observedTransport) CloseIdleConnections() {
	if closer, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// Unwrap exposes the underlying RoundTripper so drivers can inspect transport capabilities.
func (t *observedTransport) Unwrap() http.RoundTripper {
	if t == nil {
		return nil
	}
	return t.next
}

// CloneTransport clones the underlying *http.Transport, applies mutate, and re-wraps it with
// the same telemetry observer so driver-specific timeouts keep full observability.
func (t *observedTransport) CloneTransport(mutate func(*http.Transport)) (http.RoundTripper, *http.Transport, bool) {
	if t == nil {
		return nil, nil, false
	}
	cur := t.next
	for cur != nil {
		if baseTr, ok := cur.(*http.Transport); ok {
			cloned := baseTr.Clone()
			if mutate != nil {
				mutate(cloned)
			}
			return &observedTransport{next: cloned, observer: t.observer}, cloned, true
		}
		u, ok := cur.(interface{ Unwrap() http.RoundTripper })
		if !ok {
			break
		}
		cur = u.Unwrap()
	}
	return nil, nil, false
}
