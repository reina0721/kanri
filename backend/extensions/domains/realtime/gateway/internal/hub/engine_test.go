package hub

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

type fakeRemoteCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (f *fakeRemoteCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.data[key]
	return v, ok, nil
}
func (f *fakeRemoteCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[key] = append([]byte(nil), value...)
	return nil
}
func (f *fakeRemoteCache) Delete(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.data, k)
	}
	return nil
}

type fakePlatformHub struct {
	mu    sync.Mutex
	rooms map[string]map[string]chan realtime.Envelope
	users map[string]map[string]chan realtime.Envelope
	dones map[string]chan struct{}
	seq   int
}

func newFakePlatformHub() *fakePlatformHub {
	return &fakePlatformHub{
		rooms: map[string]map[string]chan realtime.Envelope{},
		users: map[string]map[string]chan realtime.Envelope{},
		dones: map[string]chan struct{}{},
	}
}

func (h *fakePlatformHub) Register(accountID string) (HubSessionHandle, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	id := "hub-" + string(rune('a'+h.seq))
	ch := make(chan realtime.Envelope, 16)
	done := make(chan struct{})
	h.dones[id] = done
	if accountID != "" {
		if h.users[accountID] == nil {
			h.users[accountID] = map[string]chan realtime.Envelope{}
		}
		h.users[accountID][id] = ch
	}
	return HubSessionHandle{
		ID:          id,
		AccountID:   accountID,
		Send:        ch,
		Done:        done,
		CloseReason: func() string { return "closed" },
		Close:       func() { h.Unregister(id) },
	}, nil
}

func (h *fakePlatformHub) Unregister(connID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d, ok := h.dones[connID]; ok {
		delete(h.dones, connID)
		close(d)
	}
	for _, m := range h.rooms {
		delete(m, connID)
	}
	for _, m := range h.users {
		delete(m, connID)
	}
}

func (h *fakePlatformHub) JoinRoom(_ context.Context, connID, roomKey string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ch chan realtime.Envelope
	for _, m := range h.users {
		if c, ok := m[connID]; ok {
			ch = c
			break
		}
	}
	if h.rooms[roomKey] == nil {
		h.rooms[roomKey] = map[string]chan realtime.Envelope{}
	}
	h.rooms[roomKey][connID] = ch
	return nil
}

func (h *fakePlatformHub) LeaveRoom(_ context.Context, connID, roomKey string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.rooms[roomKey]; m != nil {
		delete(m, connID)
	}
}

func (h *fakePlatformHub) PublishRoom(_ context.Context, roomKey, event string, payload []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.rooms[roomKey] {
		ch <- realtime.Envelope{Channel: roomKey, Event: event, Payload: payload, Timestamp: 123}
	}
	return nil
}

func (h *fakePlatformHub) PublishUser(_ context.Context, accountID, event string, payload []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.users[accountID] {
		ch <- realtime.Envelope{Channel: "user:" + accountID, Event: event, Payload: payload, Timestamp: 123}
	}
	return nil
}

func (h *fakePlatformHub) RoomOnlineCount(roomKey string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rooms[roomKey])
}

func (h *fakePlatformHub) Drain(_ context.Context, _ time.Duration) error { return nil }

func TestEngineUnifiedHubChannelAuthAndRemoteTickets(t *testing.T) {
	auths := NewChannelAuthorizers()
	if err := auths.AddChannelAuthorizer(realtime.ChannelAuthorizer{
		Prefix: "space",
		Authorize: func(_ context.Context, accountID, channel string, _ bool) (bool, error) {
			return accountID == "acc-allowed" && channel == "space:spc-1", nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	remote := &fakeRemoteCache{}
	platHub := newFakePlatformHub()

	engA, err := NewEngine(Options{Hub: platHub, RemoteCache: remote, Authorizers: auths})
	if err != nil {
		t.Fatal(err)
	}
	engB, err := NewEngine(Options{Hub: platHub, RemoteCache: remote, Authorizers: auths})
	if err != nil {
		t.Fatal(err)
	}

	// Unauthorized user must fail closed on space:spc-1.
	if _, err := engA.IssueTicket(t.Context(), "acc-denied", 2, []string{"space:spc-1"}); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden for unauthorized user, got %v", err)
	}

	// Authorized user gets ticket on replica A and redeems on replica B via RemoteCache.
	grant, err := engA.IssueTicket(t.Context(), "acc-allowed", 1, []string{"space:spc-1"})
	if err != nil {
		t.Fatalf("IssueTicket failed: %v", err)
	}
	id, ok := engB.RedeemTicket(t.Context(), grant.Ticket)
	if !ok || id.AccountID != "acc-allowed" {
		t.Fatalf("cross-replica ticket redemption failed: ok=%v id=%+v", ok, id)
	}
	if _, replay := engB.RedeemTicket(t.Context(), grant.Ticket); replay {
		t.Fatal("expected single-use ticket replay to fail")
	}

	// Open session wired through platform hub and verify realtime.publish@1 delivers both room & user events.
	sess, err := engB.OpenSession(t.Context(), "acc-allowed", 1, []string{"space:spc-1"})
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	defer sess.Close()

	if err := platHub.PublishRoom(t.Context(), "space:spc-1", "space.updated", []byte(`{"rev":7}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case frame := <-sess.Send():
		if frame.Channel != "space:spc-1" || frame.Event != "space.updated" {
			t.Fatalf("unexpected room frame: %+v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for room frame via platform realtimehub")
	}

	if err := platHub.PublishUser(t.Context(), "acc-allowed", "notification.created", []byte(`{"id":"n1"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case frame := <-sess.Send():
		if frame.Channel != "user:acc-allowed" || frame.Event != "notification.created" {
			t.Fatalf("unexpected user frame: %+v", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for user frame via platform realtimehub")
	}
}

type gatewayConfig string

func (c gatewayConfig) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	return []byte(c), 1, namespace == "realtime.gateway", nil
}

func TestGatewayPolicyHotReload(t *testing.T) {
	engine := &Engine{defaultTicketTTL: 45 * time.Second, staticOrigins: []string{"https://static.example"}}
	engine.runtimeCfg = gatewayConfig(`{"allowedOrigins":["https://dynamic.example"],"maxConnsPerAccount":3,"heartbeatSeconds":12,"ticketTtlSeconds":15}`)
	policy := engine.policy(t.Context())
	if policy.ticketTTL != 15*time.Second || policy.maxConnsPerAccount != 3 || engine.HeartbeatInterval(t.Context()) != 12*time.Second || !slices.Equal(engine.AllowedOrigins(t.Context()), []string{"https://dynamic.example"}) {
		t.Fatalf("overrides: %+v", policy)
	}
	engine.runtimeCfg = gatewayConfig(`{"heartbeatSeconds":"invalid"}`)
	policy = engine.policy(t.Context())
	if policy.ticketTTL != engine.defaultTicketTTL || policy.maxConnsPerAccount != DefaultMaxConnsAccount || engine.HeartbeatInterval(t.Context()) != DefaultHeartbeatSeconds*time.Second || !slices.Equal(engine.AllowedOrigins(t.Context()), engine.staticOrigins) {
		t.Fatalf("fallback: %+v", policy)
	}
}
