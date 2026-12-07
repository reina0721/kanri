package pool

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSlowHostUsesItsOwnConnectionAndHeaderBudgets(t *testing.T) {
	entered := make(chan struct{}, 1)
	var active, high atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		used := active.Add(1)
		defer active.Add(-1)
		for prior := high.Load(); used > prior && !high.CompareAndSwap(prior, used); prior = high.Load() {
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ready") }))
	defer fast.Close()
	cfg := defaults()
	cfg.ConnectionsPerHost = 1
	cfg.IdlePerHost = 1
	cfg.ResponseHeader = 350 * time.Millisecond
	var out capture
	c, err := RegisterWithSettings(&out, http.DefaultTransport, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	fail := make(chan error, 1)
	go func() {
		response, err := c.Get(slow.URL)
		if response != nil {
			response.Body.Close()
		}
		fail <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request never started")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", slow.URL, nil)
	if response, err := c.Do(req); response != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(response, err)
	}
	resp, err := c.Get(fast.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "ready" {
		t.Fatal(string(body), err)
	}
	if err := <-fail; err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("slow response headers had no deadline", err)
	}
	if high.Load() != 1 {
		t.Fatal("slow destination exceeded its budget", high.Load())
	}
}

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestOutboundLimitsValidateWithoutDialing(t *testing.T) {
	for _, bad := range []section{{"OUTBOUND_HTTP_IDLE_PER_HOST": "33"}, {"OUTBOUND_HTTP_CONNECTIONS_PER_HOST": "0"}, {"OUTBOUND_HTTP_HEADER_TIMEOUT": "0s"}, {"OUTBOUND_HTTP_DIAL_TIMEOUT": "secret-input"}} {
		if _, err := Load(t.Context(), bad); err == nil {
			t.Fatal("invalid transport budget accepted")
		}
	}
	cfg, err := Load(t.Context(), section{"OUTBOUND_HTTP_IDLE_CONNECTIONS": "5", "OUTBOUND_HTTP_IDLE_PER_HOST": "2", "OUTBOUND_HTTP_CONNECTIONS_PER_HOST": "3", "OUTBOUND_HTTP_HEADER_TIMEOUT": "2s", "OUTBOUND_HTTP_DIAL_TIMEOUT": "1s"})
	if err != nil || cfg.Idle != 5 || cfg.IdlePerHost != 2 || cfg.ConnectionsPerHost != 3 || cfg.Dial != time.Second || cfg.ResponseHeader != 2*time.Second {
		t.Fatal(cfg, err)
	}
}
