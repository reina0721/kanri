package hub_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/api"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/internal/hub"
)

type memoryBroker struct {
	mu       sync.RWMutex
	nextID   int
	channels map[string]map[int]func(context.Context, []byte)
	subCount atomic.Int32
}

func newMemoryBroker() *memoryBroker {
	return &memoryBroker{
		channels: make(map[string]map[int]func(context.Context, []byte)),
	}
}

func (b *memoryBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.RLock()
	subs := make([]func(context.Context, []byte), 0, len(b.channels[channel]))
	for _, fn := range b.channels[channel] {
		subs = append(subs, fn)
	}
	b.mu.RUnlock()
	for _, fn := range subs {
		fn(ctx, payload)
	}
	return nil
}

func (b *memoryBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.channels[channel] == nil {
		b.channels[channel] = make(map[int]func(context.Context, []byte))
	}
	b.channels[channel][id] = handler
	b.subCount.Add(1)
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			if m := b.channels[channel]; m != nil {
				delete(m, id)
				if len(m) == 0 {
					delete(b.channels, channel)
				}
			}
			b.subCount.Add(-1)
			b.mu.Unlock()
		})
	}, nil
}

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestLoadSettings(t *testing.T) {
	s, err := hub.LoadSettings(t.Context(), nil)
	if err != nil || s.MaxConnsPerAccount != api.DefaultMaxConnsPerAccount {
		t.Fatalf("default settings = %+v, err=%v", s, err)
	}
	s, err = hub.LoadSettings(t.Context(), section{"REALTIME_MAX_CONNS_PER_ACCOUNT": "25"})
	if err != nil || s.MaxConnsPerAccount != 25 {
		t.Fatalf("configured settings = %+v, err=%v", s, err)
	}
	for _, bad := range []string{"0", "-5", "abc", "999999"} {
		_, err = hub.LoadSettings(t.Context(), section{"REALTIME_MAX_CONNS_PER_ACCOUNT": bad})
		var fe *config.FieldError
		if !errors.As(err, &fe) || fe.Field != "REALTIME_MAX_CONNS_PER_ACCOUNT" {
			t.Fatalf("expected FieldError for %q, got %v", bad, err)
		}
	}
}

func TestConcurrent500JoinLeaveRaceSafe(t *testing.T) {
	broker := newMemoryBroker()
	h := hub.New(hub.Options{
		Settings: hub.Settings{MaxConnsPerAccount: 100},
		Broker:   broker,
	})
	defer func() { _ = h.Close(context.Background()) }()

	const clients = 500
	const rooms = 16
	var wg sync.WaitGroup
	for i := range clients {
		wg.Go(func() {
			acct := ""
			if i%2 == 0 {
				acct = "acct-" + strconv.Itoa(i%20)
			}
			sess, err := h.Register(acct)
			if err != nil {
				t.Errorf("register client %d: %v", i, err)
				return
			}
			defer sess.Close()

			r1 := "video:" + strconv.Itoa(i%rooms)
			r2 := "video:" + strconv.Itoa((i+3)%rooms)
			if err := h.JoinRoom(t.Context(), sess.ID, r1); err != nil {
				t.Errorf("join r1: %v", err)
			}
			if err := h.JoinRoom(t.Context(), sess.ID, r2); err != nil {
				t.Errorf("join r2: %v", err)
			}
			_ = h.PublishRoom(t.Context(), r1, "danmaku.new", []byte(`{"t":1}`))
			if acct != "" {
				_ = h.PublishUser(t.Context(), acct, "notify.ping", []byte(`{}`))
			}
			h.LeaveRoom(t.Context(), sess.ID, r1)
		})
	}
	wg.Wait()

	if got := h.ActiveConnections(); got != 0 {
		t.Fatalf("ActiveConnections = %d, want 0", got)
	}
	for r := range rooms {
		rk := "video:" + strconv.Itoa(r)
		if got := h.RoomOnlineCount(rk); got != 0 {
			t.Fatalf("RoomOnlineCount(%s) = %d, want 0", rk, got)
		}
	}
	if got := broker.subCount.Load(); got != 0 {
		t.Fatalf("leaked broker subscriptions = %d, want 0", got)
	}
}

func TestSlowConsumerIsolation100Fast1Stalled(t *testing.T) {
	h := hub.New(hub.Options{Settings: hub.Settings{MaxConnsPerAccount: 200}})
	defer func() { _ = h.Close(context.Background()) }()

	const fastCount = 100
	const totalFrames = 1000
	const roomKey = "video:hot-room"

	var received [fastCount]atomic.Int32
	var readerWG sync.WaitGroup
	fastSessions := make([]api.SessionHandle, fastCount)

	for i := range fastCount {
		s, err := h.Register("")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.JoinRoom(t.Context(), s.ID, roomKey); err != nil {
			t.Fatal(err)
		}
		fastSessions[i] = s
		idx := i
		readerWG.Go(func() {
			defer s.Close()
			for {
				select {
				case <-s.Done:
					return
				case <-s.Send:
					if received[idx].Add(1) == totalFrames {
						return
					}
				}
			}
		})
	}

	// Register 1 stalled consumer that NEVER reads from s.Send.
	stalled, err := h.Register("acct-stalled")
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close()
	if err := h.JoinRoom(t.Context(), stalled.ID, roomKey); err != nil {
		t.Fatal(err)
	}

	if got := h.RoomOnlineCount(roomKey); got != fastCount+1 {
		t.Fatalf("initial RoomOnlineCount = %d, want %d", got, fastCount+1)
	}

	// Broadcast 1000 frames rapidly with small pacing so fast goroutines drain their 64-frame buffers.
	payload := []byte(`{"text":"hello"}`)
	for i := range totalFrames {
		if err := h.PublishRoom(t.Context(), roomKey, "danmaku.new", payload); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
		if i%32 == 31 {
			time.Sleep(time.Millisecond)
		}
	}

	// Stalled consumer must have been kicked cleanly with CloseReasonSlowConsumer.
	select {
	case <-stalled.Done:
		if reason := stalled.CloseReason(); reason != api.CloseReasonSlowConsumer {
			t.Fatalf("stalled CloseReason = %q, want %q", reason, api.CloseReasonSlowConsumer)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stalled slow consumer was not kicked")
	}

	// Wait for fast consumers; they must not be blocked by the stalled consumer.
	doneCh := make(chan struct{})
	go func() {
		readerWG.Wait()
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		for _, s := range fastSessions {
			s.Close()
		}
		t.Fatal("fast consumers did not complete in time")
	}

	for i := range fastCount {
		if got := received[i].Load(); got < totalFrames-10 {
			t.Fatalf("fast consumer %d received only %d/%d frames", i, got, totalFrames)
		}
	}
}

func TestPerAccountConnectionQuotaAndMaxFrameSize(t *testing.T) {
	h := hub.New(hub.Options{Settings: hub.Settings{MaxConnsPerAccount: 3}})
	defer func() { _ = h.Close(context.Background()) }()

	var conns []api.SessionHandle
	for range 3 {
		s, err := h.Register("acct-1")
		if err != nil {
			t.Fatalf("register within quota failed: %v", err)
		}
		conns = append(conns, s)
	}
	if _, err := h.Register("acct-1"); !errors.Is(err, api.ErrTooManyConnections) {
		t.Fatalf("4th connection err = %v, want ErrTooManyConnections", err)
	}
	// Release one connection -> quota opens up again.
	conns[0].Close()
	s4, err := h.Register("acct-1")
	if err != nil {
		t.Fatalf("register after release failed: %v", err)
	}
	defer s4.Close()
	conns[1].Close()
	conns[2].Close()

	oversized := make([]byte, api.MaxFrameBytes+1)
	if err := h.PublishRoom(t.Context(), "video:1", "evt", oversized); !errors.Is(err, api.ErrFrameTooLarge) {
		t.Fatalf("oversized room publish err = %v, want ErrFrameTooLarge", err)
	}
	if err := h.PublishUser(t.Context(), "acct-1", "evt", oversized); !errors.Is(err, api.ErrFrameTooLarge) {
		t.Fatalf("oversized user publish err = %v, want ErrFrameTooLarge", err)
	}
	if ok := h.SendToConn(s4.ID, "evt", oversized); ok {
		t.Fatal("oversized SendToConn unexpectedly succeeded")
	}
}

func TestGracefulDrainSignalsGoingAwayAndReachesZero(t *testing.T) {
	h := hub.New(hub.Options{Settings: hub.Settings{MaxConnsPerAccount: 250}})

	const sessionCount = 200
	var goingAwayCount atomic.Int32
	for i := range sessionCount {
		s, err := h.Register("acct-" + strconv.Itoa(i%10))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.JoinRoom(t.Context(), s.ID, "video:drain-test"); err != nil {
			t.Fatal(err)
		}
		go func(sess api.SessionHandle) {
			defer sess.Close()
			<-sess.Done
			if sess.CloseReason() == api.CloseReasonGoingAway {
				goingAwayCount.Add(1)
			}
		}(s)
	}

	if got := h.ActiveConnections(); got != sessionCount {
		t.Fatalf("ActiveConnections before Drain = %d, want %d", got, sessionCount)
	}

	if err := h.Drain(t.Context(), 5*time.Second); err != nil {
		t.Fatalf("Drain returned error: %v", err)
	}
	if got := h.ActiveConnections(); got != 0 {
		t.Fatalf("ActiveConnections after Drain = %d, want 0", got)
	}
	if got := h.RoomOnlineCount("video:drain-test"); got != 0 {
		t.Fatalf("RoomOnlineCount after Drain = %d, want 0", got)
	}
	if got := goingAwayCount.Load(); got != sessionCount {
		t.Fatalf("goingAwayCount = %d, want %d", got, sessionCount)
	}
	if _, err := h.Register("acct-new"); !errors.Is(err, api.ErrDraining) {
		t.Fatalf("Register after Drain err = %v, want ErrDraining", err)
	}
}

func TestCrossNodeBrokerFanoutWithOwnNodeDeduplication(t *testing.T) {
	broker := newMemoryBroker()
	nodeA := hub.New(hub.Options{NodeID: "node-a", Broker: broker})
	nodeB := hub.New(hub.Options{NodeID: "node-b", Broker: broker})
	defer func() {
		_ = nodeA.Close(context.Background())
		_ = nodeB.Close(context.Background())
	}()

	sessA, err := nodeA.Register("acct-shared")
	if err != nil {
		t.Fatal(err)
	}
	defer sessA.Close()
	sessB, err := nodeB.Register("acct-shared")
	if err != nil {
		t.Fatal(err)
	}
	defer sessB.Close()

	if err := nodeA.JoinRoom(t.Context(), sessA.ID, "video:cross"); err != nil {
		t.Fatal(err)
	}
	if err := nodeB.JoinRoom(t.Context(), sessB.ID, "video:cross"); err != nil {
		t.Fatal(err)
	}

	// PublishRoom on nodeA must reach sessA once (deduped) and sessB once (via broker).
	if err := nodeA.PublishRoom(t.Context(), "video:cross", "danmaku.new", []byte(`{"id":1}`)); err != nil {
		t.Fatal(err)
	}
	assertReceiveOnce := func(name string, ch <-chan realtime.Envelope, wantEvent, wantPayload string) {
		t.Helper()
		select {
		case env := <-ch:
			if env.Event != wantEvent || string(env.Payload) != wantPayload {
				t.Fatalf("%s got unexpected envelope %+v", name, env)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not receive expected frame", name)
		}
		select {
		case dup := <-ch:
			t.Fatalf("%s received duplicate frame %+v", name, dup)
		default:
		}
	}
	assertReceiveOnce("nodeA room", sessA.Send, "danmaku.new", `{"id":1}`)
	assertReceiveOnce("nodeB room", sessB.Send, "danmaku.new", `{"id":1}`)

	// PublishUser on nodeB must reach sessB once (deduped) and sessA once (via broker).
	if err := nodeB.PublishUser(t.Context(), "acct-shared", "notify.badge", []byte(`{"unread":3}`)); err != nil {
		t.Fatal(err)
	}
	assertReceiveOnce("nodeB user", sessB.Send, "notify.badge", `{"unread":3}`)
	assertReceiveOnce("nodeA user", sessA.Send, "notify.badge", `{"unread":3}`)

	// Leaving and closing cleans up all broker subscriptions.
	sessA.Close()
	sessB.Close()
	if got := broker.subCount.Load(); got != 0 {
		t.Fatalf("remaining broker subscriptions = %d, want 0", got)
	}
}

func TestSessionRevocationBroadcastDisconnectsRealtimeConnections(t *testing.T) {
	broker := newMemoryBroker()
	h := hub.New(hub.Options{NodeID: "node-rev", Broker: broker})
	defer func() {
		_ = h.Close(context.Background())
	}()

	if err := h.SubscribeSessionRevocations(t.Context()); err != nil {
		t.Fatalf("SubscribeSessionRevocations failed: %v", err)
	}
	sess1, err := h.Register("acct-victim")
	if err != nil {
		t.Fatal(err)
	}
	defer sess1.Close()
	sess2, err := h.Register("acct-other")
	if err != nil {
		t.Fatal(err)
	}
	defer sess2.Close()

	// Non-disconnect invalidation (e.g. restore/unlock) must not kick connections.
	if err := broker.Publish(t.Context(), realtime.ChannelSessionRevoked, []byte(`{"accountId":"acct-victim","disconnectRealtime":false}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sess1.Done:
		t.Fatal("connection closed on non-disconnect invalidation")
	default:
	}

	// Disconnect broadcast must immediately close only the target account's connections.
	if err := broker.Publish(t.Context(), realtime.ChannelSessionRevoked, []byte(`{"accountId":"acct-victim","disconnectRealtime":true}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sess1.Done:
		if got := sess1.CloseReason(); got != api.CloseReasonSessionRevoked {
			t.Fatalf("CloseReason = %q, want %q", got, api.CloseReasonSessionRevoked)
		}
	case <-time.After(time.Second):
		t.Fatal("target connection was not closed on session revocation broadcast")
	}
	select {
	case <-sess2.Done:
		t.Fatal("unrelated account connection was unexpectedly closed")
	default:
	}
}
