package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/tmaxmax/go-sse"
)

// Message represents a realtime event delivered from Kanri backend over WebSocket or SSE.
type Message struct {
	Type    string          `json:"type"`
	Event   string          `json:"event,omitempty"`
	Channel string          `json:"channel,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ClientRevokedPayload is pushed on user:<accountId> when an admin or user revokes/wipes this device.
type ClientRevokedPayload struct {
	ClientID   string `json:"clientId"`
	RemoteWipe bool   `json:"remoteWipe"`
	WipePolicy string `json:"wipePolicy"`
	RevokedAt  int64  `json:"revokedAt"`
}

// Subscriber maintains a resilient realtime connection (WebSocket primary -> SSE fallback -> Poll timer)
// with automatic chunking if channels exceed MaxChannelsPerSession.
type Subscriber struct {
	apiClient    *api.Client
	onMessage    func(Message)
	onPollTick   func()
	pollInterval func() time.Duration

	mu       sync.Mutex
	channels []string
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func NewSubscriber(apiClient *api.Client, onMessage func(Message), onPollTick func(), pollInterval func() time.Duration) *Subscriber {
	return &Subscriber{
		apiClient:    apiClient,
		onMessage:    onMessage,
		onPollTick:   onPollTick,
		pollInterval: pollInterval,
	}
}

// SetChannels restarts realtime listeners for the updated set of channels (e.g. user:<id>, space:<id>...).
func (s *Subscriber) SetChannels(parentCtx context.Context, channels []string) {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.channels = append([]string(nil), channels...)
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancel = cancel
	s.mu.Unlock()

	if len(channels) == 0 {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(ctx, channels)
	}()
}

func (s *Subscriber) Close() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *Subscriber) run(ctx context.Context, channels []string) {
	// Chunk channels conservatively (max 14 per connection) to stay strictly under backend MaxChannelsPerSession (16, including user:<id>).
	const maxPerConn = 14
	var wg sync.WaitGroup
	for i := 0; i < len(channels); i += maxPerConn {
		end := min(i+maxPerConn, len(channels))
		batch := channels[i:end]
		wg.Add(1)
		go func(chList []string) {
			defer wg.Done()
			s.runPartition(ctx, chList)
		}(batch)
	}
	wg.Wait()
}

func (s *Subscriber) runPartition(ctx context.Context, channels []string) {
	backoffDelay := 1 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		ticket, err := s.apiClient.IssueRealtimeTicket(ctx, channels)
		if err != nil {
			// Fall back to periodic polling until realtime recovers.
			if s.onPollTick != nil {
				s.onPollTick()
			}
			s.sleep(ctx, s.currentPollInterval())
			continue
		}

		// 1. Primary: WebSocket
		wsErr := s.connectWS(ctx, ticket)
		if ctx.Err() != nil {
			return
		}
		if wsErr == nil {
			backoffDelay = 1 * time.Second
			continue
		}

		// 2. Secondary: SSE fallback (issue a fresh single-use realtime ticket because WS may have redeemed the first one)
		sseTicket, sseTicketErr := s.apiClient.IssueRealtimeTicket(ctx, channels)
		if sseTicketErr == nil {
			sseErr := s.connectSSE(ctx, sseTicket)
			if ctx.Err() != nil {
				return
			}
			if sseErr == nil {
				backoffDelay = 1 * time.Second
				continue
			}
		}

		// 3. Tertiary: Dynamic poll fallback before retry
		if s.onPollTick != nil {
			s.onPollTick()
		}
		s.sleep(ctx, backoffDelay)
		if backoffDelay < 30*time.Second {
			backoffDelay *= 2
		}
	}
}

func (s *Subscriber) connectWS(ctx context.Context, ticket api.RealtimeTicket) error {
	wsPath := ticket.WSPath
	if wsPath == "" {
		wsPath = "/api/v1/realtime/ws"
	}
	rawURL := s.apiClient.ResolveURL(wsPath)
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	q := u.Query()
	q.Set("ticket", ticket.Ticket)
	u.RawQuery = q.Encode()

	conn, _, err := websocket.Dial(ctx, u.String(), nil)
	if err != nil {
		return err
	}
	defer conn.Close(websocket.StatusNormalClosure, "bye")

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		s.dispatchRaw(data)
	}
}

func (s *Subscriber) connectSSE(ctx context.Context, ticket api.RealtimeTicket) error {
	ssePath := ticket.SSEPath
	if ssePath == "" {
		ssePath = "/api/v1/realtime/sse"
	}
	rawURL := s.apiClient.ResolveURL(ssePath)
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("ticket", ticket.Ticket)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := s.apiClient.HTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("realtime sse HTTP %d", resp.StatusCode)
	}

	for ev, err := range sse.Read(resp.Body, nil) {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.TrimSpace(ev.Data) == "" {
			continue
		}
		s.dispatchRaw([]byte(ev.Data))
	}
	return nil
}

func (s *Subscriber) dispatchRaw(raw []byte) {
	if s.onMessage == nil {
		return
	}
	var msg Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	if msg.Type == "" {
		msg.Type = msg.Event
	}
	switch msg.Type {
	case "", "ping", "pong", "heartbeat", "connected":
		return
	}
	if len(msg.Payload) == 0 && len(msg.Data) > 0 {
		msg.Payload = msg.Data
	}
	s.onMessage(msg)
}

func (s *Subscriber) currentPollInterval() time.Duration {
	if s.pollInterval != nil {
		if d := s.pollInterval(); d >= 5*time.Second {
			return d
		}
	}
	return 30 * time.Second
}

func (s *Subscriber) sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
