package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/transport"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/hub"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/locales"
)

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message},
	})
}
func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeGuard struct{ principal access.Principal }

func (g fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.principal)
	}
}

type memBroker struct {
	mu     sync.Mutex
	nextID int
	subs   map[string]map[int]func(context.Context, []byte)
}

func newMemBroker() *memBroker {
	return &memBroker{subs: map[string]map[int]func(context.Context, []byte){}}
}

func (b *memBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	var list []func(context.Context, []byte)
	for _, fn := range b.subs[channel] {
		list = append(list, fn)
	}
	b.mu.Unlock()
	for _, fn := range list {
		fn(ctx, slices.Clone(payload))
	}
	return nil
}

func (b *memBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	id := b.nextID
	if b.subs[channel] == nil {
		b.subs[channel] = map[int]func(context.Context, []byte){}
	}
	b.subs[channel][id] = handler
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.subs[channel], id)
	}, nil
}

type routeMux struct{ mux *http.ServeMux }

func (r routeMux) AddRoute(rt transport.Route) error {
	r.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}
func (r routeMux) AddStreamRoute(rt transport.StreamRoute) error {
	r.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type testWireFrame struct {
	Channel   string          `json:"channel"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp int64           `json:"timestamp"`
}

func TestGatewayLocalesCatalogValid(t *testing.T) {
	keys, err := locales.Catalog().Validate()
	if err != nil {
		t.Fatalf("gateway locale catalog invalid: %v", err)
	}
	if len(keys) == 0 {
		t.Fatal("expected non-empty gateway locale keys")
	}
}

func TestWebSocketTicketOriginPushPresenceAndDrainClose1001(t *testing.T) {
	broker := newMemBroker()
	authz := hub.NewChannelAuthorizers()
	_ = authz.AddChannelAuthorizer(realtime.ChannelAuthorizer{
		Prefix: "space",
		Authorize: func(context.Context, string, string, bool) (bool, error) {
			return true, nil
		},
	})
	eng, err := hub.NewEngine(hub.Options{
		Settings:         hub.Settings{AllowedOrigins: []string{"https://web.kanri.test"}},
		Broker:           broker,
		Authorizers:      authz,
		PresenceInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	rm := routeMux{mux: mux}
	if err := (httpapi.Handlers{
		Engine:    eng,
		Guard:     fakeGuard{principal: access.Principal{AccountID: "acc-77", UID: 77}},
		Responder: fakeResponder{},
	}).Register(rm); err != nil {
		t.Fatal(err)
	}
	streamH := httpapi.StreamHandlers{
		Engine:            eng,
		Responder:         fakeResponder{},
		HeartbeatInterval: 10 * time.Second,
	}
	if err := streamH.Register(rm); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Legacy unauthenticated video:/room: channels must be rejected.
	legacyResp, err := http.Post(srv.URL+"/api/v1/realtime/tickets", "application/json", bytes.NewBufferString(`{"channels":["video:vid-42"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = legacyResp.Body.Close()
	if legacyResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for legacy video channel, got %d", legacyResp.StatusCode)
	}

	// 1. Issue a one-time ticket via HTTP POST /api/v1/realtime/tickets.
	reqBody := bytes.NewBufferString(`{"channels":["space:sp-42"]}`)
	resp, err := http.Post(srv.URL+"/api/v1/realtime/tickets", "application/json", reqBody)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 ticket grant, got %d", resp.StatusCode)
	}
	var grantEnv struct {
		Data struct {
			Ticket   string   `json:"ticket"`
			Channels []string `json:"channels"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&grantEnv); err != nil {
		t.Fatal(err)
	}
	ticket := grantEnv.Data.Ticket
	if ticket == "" {
		t.Fatal("expected non-empty ticket")
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/realtime/ws?ticket=" + ticket

	// 2. Evil Origin must be rejected BEFORE WebSocket upgrade (CSWSH defense) without consuming ticket.
	badHeaders := http.Header{"Origin": []string{"https://evil.example.com"}}
	if _, badResp, dialErr := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: badHeaders}); dialErr == nil {
		t.Fatal("expected CSWSH bad origin dial to fail")
	} else if badResp == nil || badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 origin_denied, got resp=%v err=%v", badResp, dialErr)
	}

	// 3. Allowed Origin + valid ticket succeeds.
	goodHeaders := http.Header{"Origin": []string{"https://web.kanri.test"}}
	conn, _, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: goodHeaders})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	// Reusing the same one-time ticket must fail with 401.
	if _, reuseResp, reuseErr := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: goodHeaders}); reuseErr == nil {
		t.Fatal("expected reused ticket to fail")
	} else if reuseResp == nil || reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 invalid_ticket on reuse, got resp=%v err=%v", reuseResp, reuseErr)
	}

	readFrame := func() testWireFrame {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("ws read failed: %v", err)
		}
		var f testWireFrame
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatalf("unmarshal frame: %v", err)
		}
		return f
	}

	f0 := readFrame()
	if f0.Event != "connected" {
		t.Fatalf("expected initial connected frame, got %+v", f0)
	}

	if err := eng.PublishUser(t.Context(), "acc-77", "notification", []byte(`{"id":"n1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := eng.PublishRoom(t.Context(), "space:sp-42", "space.updated", []byte(`{"text":"hello"}`)); err != nil {
		t.Fatal(err)
	}

	seenEvents := map[string]bool{}
	deadline := time.Now().Add(3 * time.Second)
	for len(seenEvents) < 2 && time.Now().Before(deadline) {
		f := readFrame()
		seenEvents[f.Event] = true
	}
	for _, want := range []string{"notification", "space.updated"} {
		if !seenEvents[want] {
			t.Fatalf("missing expected WS event %q, saw %v", want, seenEvents)
		}
	}

	// 4. Trigger Drain hook -> client must observe Close 1001 (StatusGoingAway)!
	drainDone := make(chan error, 1)
	go func() {
		drainDone <- streamH.DrainHook().Drain(t.Context(), 3*time.Second)
	}()

	readCtx, cancelRead := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancelRead()
	_, _, closeErr := conn.Read(readCtx)
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusGoingAway {
		t.Fatalf("expected WebSocket Close 1001 (StatusGoingAway) on Drain, got status=%v err=%v", status, closeErr)
	}
	if err := <-drainDone; err != nil {
		t.Fatalf("drain returned error: %v", err)
	}

	if streamH.DrainHook().ID != "realtime-gateway" {
		t.Fatalf("unexpected drain hook ID: %q", streamH.DrainHook().ID)
	}
	var _ realtime.DrainHook = streamH.DrainHook()
}

func TestSSEStreamingAndReconnectEventOnDrain(t *testing.T) {
	authz := hub.NewChannelAuthorizers()
	_ = authz.AddChannelAuthorizer(realtime.ChannelAuthorizer{
		Prefix: "space",
		Authorize: func(context.Context, string, string, bool) (bool, error) {
			return true, nil
		},
	})
	eng, err := hub.NewEngine(hub.Options{
		Authorizers:      authz,
		PresenceInterval: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	rm := routeMux{mux: mux}
	if err := (httpapi.Handlers{
		Engine:    eng,
		Guard:     fakeGuard{principal: access.Principal{AccountID: "acc-77", UID: 77}},
		Responder: fakeResponder{},
	}).Register(rm); err != nil {
		t.Fatal(err)
	}
	streamH := httpapi.StreamHandlers{
		Engine:            eng,
		Responder:         fakeResponder{},
		HeartbeatInterval: 10 * time.Second,
	}
	if err := streamH.Register(rm); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ticketResp, err := http.Post(srv.URL+"/api/v1/realtime/tickets", "application/json", bytes.NewBufferString(`{"channels":["space:sp-sse"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var grantEnv struct {
		Data struct {
			Ticket string `json:"ticket"`
		} `json:"data"`
	}
	_ = json.NewDecoder(ticketResp.Body).Decode(&grantEnv)
	_ = ticketResp.Body.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/realtime/sse?ticket="+grantEnv.Data.Ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE response: status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	scanner := bufio.NewScanner(resp.Body)
	readEvent := func() (string, string) {
		t.Helper()
		var ev, data string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if ev != "" || data != "" {
					return ev, data
				}
				continue
			}
			if after, ok := strings.CutPrefix(line, "event: "); ok {
				ev = after
			} else if after, ok := strings.CutPrefix(line, "data: "); ok {
				data = after
			}
		}
		return ev, data
	}

	ev, _ := readEvent()
	if ev != "connected" {
		t.Fatalf("expected connected SSE event, got %q", ev)
	}

	if err := eng.PublishRoom(t.Context(), "space:sp-sse", "space.updated", []byte(`{"text":"sse-hi"}`)); err != nil {
		t.Fatal(err)
	}

	sawUpdated := false
	for !sawUpdated {
		e, d := readEvent()
		if e == "space.updated" && strings.Contains(d, "sse-hi") {
			sawUpdated = true
		} else if e == "" {
			t.Fatal("SSE stream ended before space.updated event")
		}
	}

	drainDone := make(chan error, 1)
	go func() {
		drainDone <- eng.Drain(t.Context(), 3*time.Second)
	}()

	sawReconnect := false
	for !sawReconnect {
		e, d := readEvent()
		if e == "reconnect" && strings.Contains(d, "server_draining") {
			sawReconnect = true
			break
		}
		if e == "" {
			break
		}
	}
	if !sawReconnect {
		t.Fatal("expected SSE reconnect event on Drain")
	}
	if err := <-drainDone; err != nil {
		t.Fatalf("SSE drain error: %v", err)
	}
}
