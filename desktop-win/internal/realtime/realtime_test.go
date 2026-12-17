package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/api"
)

func TestDispatchRawMapsEventFieldAndDropsControlFrames(t *testing.T) {
	var got []Message
	sub := NewSubscriber(nil, func(m Message) {
		got = append(got, m)
	}, nil, nil)

	sub.dispatchRaw([]byte(`{"event":"connected","data":{}}`))
	sub.dispatchRaw([]byte(`{"type":"pong"}`))
	sub.dispatchRaw([]byte(`{"event":"space.updated","channel":"space:s1","data":{"spaceId":"s1"}}`))

	if len(got) != 1 {
		t.Fatalf("expected 1 dispatched message, got %d: %+v", len(got), got)
	}
	if got[0].Type != "space.updated" || got[0].Channel != "space:s1" {
		t.Fatalf("unexpected message: %+v", got[0])
	}
}

func TestRunPartitionIssuesFreshTicketForSSEFallback(t *testing.T) {
	var ticketCount atomic.Int32
	var sseSeenTicket string
	var mu sync.Mutex
	gotEvent := make(chan Message, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/realtime/tickets":
			n := ticketCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"ticket":  "tk-" + string(rune('0'+n)),
					"wsPath":  "/api/v1/realtime/ws",
					"ssePath": "/api/v1/realtime/sse",
				},
			})
		case "/api/v1/realtime/ws":
			// Reject WS upgrade so client falls back to SSE
			w.WriteHeader(http.StatusBadGateway)
		case "/api/v1/realtime/sse":
			mu.Lock()
			sseSeenTicket = r.URL.Query().Get("ticket")
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			_, _ = w.Write([]byte("data: {\"event\":\"space.updated\",\"channel\":\"space:s1\",\"data\":{\"spaceId\":\"s1\"}}\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	c := api.NewClient(srv.URL, "pat", "cid")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	sub := NewSubscriber(c, func(m Message) {
		select {
		case gotEvent <- m:
		default:
		}
	}, nil, nil)
	sub.SetChannels(ctx, []string{"space:s1"})
	defer sub.Close()

	select {
	case msg := <-gotEvent:
		if msg.Type != "space.updated" {
			t.Fatalf("unexpected event type: %q", msg.Type)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE fallback event")
	}

	if ticketCount.Load() < 2 {
		t.Fatalf("expected fresh ticket issued for SSE fallback, total tickets=%d", ticketCount.Load())
	}
	mu.Lock()
	tk := sseSeenTicket
	mu.Unlock()
	if tk != "tk-2" {
		t.Fatalf("expected SSE to use second fresh ticket tk-2, got %q", tk)
	}
}
