package broker_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/pubsub/internal/broker"
)

type spyGate struct {
	begins   atomic.Int32
	finishes atomic.Int32
	failures atomic.Int32
}

func (g *spyGate) Begin(ctx context.Context) (context.Context, func(bool), error) {
	g.begins.Add(1)
	return ctx, func(failed bool) {
		g.finishes.Add(1)
		if failed {
			g.failures.Add(1)
		}
	}, nil
}

func TestLoadSettingsDefaultsAndValidation(t *testing.T) {
	cfg, err := broker.Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if cfg.Driver != broker.DriverMemory || cfg.DB != 0 || cfg.Addr != "" || cfg.ChannelPrefix != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfg, err = broker.Load(t.Context(), configport.Values{
		"PUBSUB_DRIVER":         "  REDIS ",
		"PUBSUB_ADDR":           "127.0.0.1:6379",
		"PUBSUB_PASSWORD":       "s3cr3t",
		"PUBSUB_DB":             "3",
		"PUBSUB_CHANNEL_PREFIX": "prod",
	})
	if err != nil {
		t.Fatalf("Load redis: %v", err)
	}
	if cfg.Driver != broker.DriverRedis || cfg.Addr != "127.0.0.1:6379" || cfg.Password != "s3cr3t" || cfg.DB != 3 || cfg.ChannelPrefix != "prod" {
		t.Fatalf("unexpected parsed settings: %+v", cfg)
	}

	cfg, err = broker.Load(t.Context(), configport.Values{
		"PUBSUB_DRIVER": "nats",
		"PUBSUB_ADDR":   "nats://127.0.0.1:4222",
	})
	if err != nil || cfg.Driver != broker.DriverNATS {
		t.Fatalf("Load nats: cfg=%+v err=%v", cfg, err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := broker.Load(canceled, configport.Values{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestQualifyChannel(t *testing.T) {
	cases := []struct {
		prefix, ch, want string
	}{
		{"", "room:1", "room:1"},
		{"app", "room:1", "app:room:1"},
		{"app:", "room:1", "app:room:1"},
		{"app.", "room.1", "app.room.1"},
		{"app/", "room/1", "app/room/1"},
		{"app", "", ""},
	}
	for _, tc := range cases {
		b := broker.New(broker.Settings{Driver: broker.DriverMemory, ChannelPrefix: tc.prefix}, nil)
		if got := b.QualifyChannel(tc.ch); got != tc.want {
			t.Errorf("QualifyChannel(%q, %q) = %q, want %q", tc.prefix, tc.ch, got, tc.want)
		}
	}
}

func TestMemoryFanoutUnsubscribeAndPayloadIsolation(t *testing.T) {
	b := broker.New(broker.Settings{Driver: broker.DriverMemory, ChannelPrefix: "live"}, nil)
	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		if err := b.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	got1 := make(chan string, 4)
	got2 := make(chan string, 4)
	gotOther := make(chan string, 4)

	unsub1, err := b.Subscribe(t.Context(), "room:42", func(_ context.Context, payload []byte) {
		// Mutate payload in place to prove per-subscriber defensive copying.
		val := string(payload)
		if len(payload) > 0 {
			payload[0] = 'X'
		}
		got1 <- val
	})
	if err != nil {
		t.Fatalf("Subscribe 1: %v", err)
	}
	unsub2, err := b.Subscribe(t.Context(), "room:42", func(_ context.Context, payload []byte) {
		got2 <- string(payload)
	})
	if err != nil {
		t.Fatalf("Subscribe 2: %v", err)
	}
	unsubOther, err := b.Subscribe(t.Context(), "room:99", func(_ context.Context, payload []byte) {
		gotOther <- string(payload)
	})
	if err != nil {
		t.Fatalf("Subscribe other: %v", err)
	}
	defer unsubOther()

	src := []byte("alpha")
	if err := b.Publish(t.Context(), "room:42", src); err != nil {
		t.Fatalf("Publish 1: %v", err)
	}
	src[0] = 'Z' // Caller mutation after Publish must not race or affect subscribers.

	if v := <-got1; v != "alpha" {
		t.Fatalf("sub1 got %q, want alpha", v)
	}
	if v := <-got2; v != "alpha" {
		t.Fatalf("sub2 got %q, want alpha", v)
	}

	// Unsubscribe sub1 (calling twice must be idempotent).
	unsub1()
	unsub1()

	if err := b.Publish(t.Context(), "room:42", []byte("beta")); err != nil {
		t.Fatalf("Publish 2: %v", err)
	}
	if v := <-got2; v != "beta" {
		t.Fatalf("sub2 got %q, want beta", v)
	}

	select {
	case v := <-got1:
		t.Fatalf("unsubscribed sub1 received %q", v)
	default:
	}
	select {
	case v := <-gotOther:
		t.Fatalf("unrelated channel received %q", v)
	default:
	}

	unsub2()
}

func TestMemoryUnsubscribeInsideHandlerDoesNotDeadlock(t *testing.T) {
	b := broker.New(broker.Settings{Driver: broker.DriverMemory}, nil)
	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := b.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	var unsub func()
	ready := make(chan struct{})
	done := make(chan struct{})
	var err error
	unsub, err = b.Subscribe(t.Context(), "self", func(_ context.Context, _ []byte) {
		<-ready
		unsub()
		close(done)
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	close(ready)
	if err := b.Publish(t.Context(), "self", []byte("once")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("unsubscribe inside handler deadlocked")
	}
}

func TestMemoryNonBlockingSlowSubscriberDoesNotStallFastSubscriber(t *testing.T) {
	b := broker.New(broker.Settings{Driver: broker.DriverMemory}, nil)
	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := b.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSlow) }) }
	defer release()

	var slowOnce sync.Once
	unsubSlow, err := b.Subscribe(t.Context(), "burst", func(_ context.Context, _ []byte) {
		slowOnce.Do(func() { close(slowStarted) })
		<-releaseSlow
	})
	if err != nil {
		t.Fatalf("Subscribe slow: %v", err)
	}

	const total = 150
	fastAck := make(chan string, 1)
	unsubFast, err := b.Subscribe(t.Context(), "burst", func(_ context.Context, payload []byte) {
		fastAck <- string(payload)
	})
	if err != nil {
		t.Fatalf("Subscribe fast: %v", err)
	}
	defer unsubFast()

	if err := b.Publish(t.Context(), "burst", []byte("0")); err != nil {
		t.Fatalf("Publish 0: %v", err)
	}
	<-slowStarted
	if got := <-fastAck; got != "0" {
		t.Fatalf("fast subscriber got %q, want 0", got)
	}

	// Publish far more messages than the per-subscriber buffer capacity (64) while
	// the slow subscriber stays completely blocked. Every publish must stay
	// non-blocking and deliver cleanly to the fast subscriber.
	for i := 1; i < total; i++ {
		want := strconv.Itoa(i)
		if err := b.Publish(t.Context(), "burst", []byte(want)); err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
		select {
		case got := <-fastAck:
			if got != want {
				t.Fatalf("fast subscriber got %q, want %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("fast subscriber stalled on message %d/%d", i, total)
		}
	}

	release()
	unsubSlow()
}

func TestMemoryQuiesceWaitsForInFlightHandlersAndRejectsNewWork(t *testing.T) {
	b := broker.New(broker.Settings{Driver: broker.DriverMemory}, nil)
	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}

	inHandler := make(chan struct{})
	handlerCanceled := make(chan struct{})
	releaseHandler := make(chan struct{})
	_, err := b.Subscribe(t.Context(), "drain", func(ctx context.Context, _ []byte) {
		close(inHandler)
		<-ctx.Done()
		close(handlerCanceled)
		<-releaseHandler
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if err := b.Publish(t.Context(), "drain", []byte("work")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	<-inHandler

	quiesceDone := make(chan error, 1)
	go func() {
		quiesceDone <- b.Quiesce(t.Context())
	}()

	<-handlerCanceled
	// While handler is still finishing, Quiesce must not return yet, and new ops must be rejected.
	if err := b.Publish(t.Context(), "drain", []byte("late")); !errors.Is(err, broker.ErrClosed) {
		t.Fatalf("expected ErrClosed on Publish during Quiesce, got %v", err)
	}
	if _, err := b.Subscribe(t.Context(), "drain", func(context.Context, []byte) {}); !errors.Is(err, broker.ErrClosed) {
		t.Fatalf("expected ErrClosed on Subscribe during Quiesce, got %v", err)
	}
	select {
	case err := <-quiesceDone:
		t.Fatalf("Quiesce returned before in-flight handler settled: %v", err)
	default:
	}

	close(releaseHandler)
	select {
	case err := <-quiesceDone:
		if err != nil {
			t.Fatalf("Quiesce returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Quiesce did not complete after handler finished")
	}

	if err := b.Close(context.Background()); err != nil {
		t.Fatalf("Close after Quiesce: %v", err)
	}
}

func TestMemoryQuiesceHonorsContextDeadline(t *testing.T) {
	b := broker.New(broker.Settings{Driver: broker.DriverMemory}, nil)
	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}

	inHandler := make(chan struct{})
	releaseHandler := make(chan struct{})
	defer close(releaseHandler)
	_, err := b.Subscribe(t.Context(), "stuck", func(_ context.Context, _ []byte) {
		close(inHandler)
		<-releaseHandler
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if err := b.Publish(t.Context(), "stuck", []byte("x")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	<-inHandler

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := b.Quiesce(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
}

func TestExternalDriversRequireAddrInOpenNotNew(t *testing.T) {
	for _, driver := range []string{broker.DriverRedis, broker.DriverNATS} {
		t.Run(driver, func(t *testing.T) {
			b := broker.New(broker.Settings{Driver: driver}, nil)
			if err := b.Publish(t.Context(), "room:1", []byte("x")); !errors.Is(err, broker.ErrNotInitialized) {
				t.Fatalf("expected ErrNotInitialized before Open, got %v", err)
			}
			if _, err := b.Subscribe(t.Context(), "room:1", func(context.Context, []byte) {}); !errors.Is(err, broker.ErrNotInitialized) {
				t.Fatalf("expected ErrNotInitialized on Subscribe before Open, got %v", err)
			}
			if err := b.Open(t.Context()); !errors.Is(err, broker.ErrMissingAddr) {
				t.Fatalf("expected ErrMissingAddr in Open, got %v", err)
			}
		})
	}
}

func TestRedisDriverOpenPublishAndCloseOverLoopbackStub(t *testing.T) {
	var mu sync.Mutex
	var published []string

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeRESP(conn, func(cmd []string) string {
				if len(cmd) == 0 {
					return "-ERR empty\r\n"
				}
				switch strings.ToUpper(cmd[0]) {
				case "HELLO":
					return "-ERR unknown command 'HELLO'\r\n"
				case "CLIENT":
					return "+OK\r\n"
				case "PING":
					return "+PONG\r\n"
				case "PUBLISH":
					if len(cmd) >= 3 {
						mu.Lock()
						published = append(published, cmd[1]+"="+cmd[2])
						mu.Unlock()
					}
					return ":1\r\n"
				default:
					return "+OK\r\n"
				}
			})
		}
	}()

	gate := &spyGate{}
	b := broker.New(broker.Settings{
		Driver:        broker.DriverRedis,
		Addr:          ln.Addr().String(),
		ChannelPrefix: "cluster",
	}, gate)

	if err := b.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := b.Publish(t.Context(), "room:7", []byte("hi")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if err := b.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(published) != 1 || published[0] != "cluster:room:7=hi" {
		t.Fatalf("unexpected published commands: %v", published)
	}
	if gate.begins.Load() < 2 || gate.finishes.Load() != gate.begins.Load() || gate.failures.Load() != 0 {
		t.Fatalf("unexpected gate counts: begins=%d finishes=%d failures=%d",
			gate.begins.Load(), gate.finishes.Load(), gate.failures.Load())
	}
}

func serveFakeRESP(conn net.Conn, handle func([]string) string) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		cmd, err := readRESPArray(r)
		if err != nil {
			return
		}
		reply := handle(cmd)
		if _, err := io.WriteString(conn, reply); err != nil {
			return
		}
	}
}

func readRESPArray(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("unexpected RESP line: %q", line)
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for range n {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		hdr = strings.TrimRight(hdr, "\r\n")
		if !strings.HasPrefix(hdr, "$") {
			return nil, fmt.Errorf("unexpected bulk header: %q", hdr)
		}
		size, err := strconv.Atoi(hdr[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:size]))
	}
	return out, nil
}
