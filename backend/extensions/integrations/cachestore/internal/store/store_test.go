package store_test

import (
	"bufio"
	"bytes"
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
	"github.com/reina0721/kanri/backend/extensions/integrations/cachestore/internal/store"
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

func TestLoadSettings(t *testing.T) {
	cfg, err := store.Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if cfg != (store.Settings{}) {
		t.Fatalf("unexpected default settings: %+v", cfg)
	}

	cfg, err = store.Load(t.Context(), configport.Values{
		"CACHESTORE_ADDR":       "127.0.0.1:6379",
		"CACHESTORE_PASSWORD":   "pw",
		"CACHESTORE_DB":         "2",
		"CACHESTORE_KEY_PREFIX": "l2",
	})
	if err != nil {
		t.Fatalf("Load valid: %v", err)
	}
	if cfg.Addr != "127.0.0.1:6379" || cfg.Password != "pw" || cfg.DB != 2 || cfg.KeyPrefix != "l2" {
		t.Fatalf("unexpected settings: %+v", cfg)
	}

	for _, tc := range []struct {
		name   string
		values configport.Values
		field  string
	}{
		{"negative db", configport.Values{"CACHESTORE_DB": "-2"}, "CACHESTORE_DB"},
		{"invalid db", configport.Values{"CACHESTORE_DB": "NaN"}, "CACHESTORE_DB"},
		{"addr whitespace", configport.Values{"CACHESTORE_ADDR": "a b"}, "CACHESTORE_ADDR"},
		{"prefix whitespace", configport.Values{"CACHESTORE_KEY_PREFIX": "a b"}, "CACHESTORE_KEY_PREFIX"},
		{"password null", configport.Values{"CACHESTORE_PASSWORD": "a\x00b"}, "CACHESTORE_PASSWORD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Load(t.Context(), tc.values)
			var fe *configport.FieldError
			if !errors.As(err, &fe) || fe.Field != tc.field {
				t.Fatalf("Load err = %v, want FieldError(%q)", err, tc.field)
			}
		})
	}
}

func TestQualifyKey(t *testing.T) {
	cases := []struct {
		prefix, key, want string
	}{
		{"", "video:1", "video:1"},
		{"prod", "video:1", "prod:video:1"},
		{"prod:", "video:1", "prod:video:1"},
		{"prod.", "video.1", "prod.video.1"},
		{"prod/", "video/1", "prod/video/1"},
		{"prod", "", ""},
	}
	for _, tc := range cases {
		st := store.New(store.Settings{KeyPrefix: tc.prefix}, nil)
		if got := st.QualifyKey(tc.key); got != tc.want {
			t.Errorf("QualifyKey(%q, %q) = %q, want %q", tc.prefix, tc.key, got, tc.want)
		}
	}
}

func TestDisabledStoreNoOpAndContextCheck(t *testing.T) {
	st := store.New(store.Settings{}, nil)
	if st.Enabled() {
		t.Fatal("expected Enabled() == false when addr is empty")
	}
	if err := st.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	val, ok, err := st.Get(t.Context(), "k1")
	if err != nil || ok || val != nil {
		t.Fatalf("Get = (%v, %v, %v), want (nil, false, nil)", val, ok, err)
	}
	if err := st.Set(t.Context(), "k1", []byte("v"), time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := st.Delete(t.Context(), "k1", "k2"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := st.Get(canceled, "k1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestRedisStoreOperationsPrefixAndLifecycleOverLoopbackStub(t *testing.T) {
	var mu sync.Mutex
	kv := map[string]string{}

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
				case "SET":
					if len(cmd) < 3 {
						return "-ERR wrong args\r\n"
					}
					mu.Lock()
					kv[cmd[1]] = cmd[2]
					mu.Unlock()
					return "+OK\r\n"
				case "GET":
					if len(cmd) < 2 {
						return "-ERR wrong args\r\n"
					}
					mu.Lock()
					v, ok := kv[cmd[1]]
					mu.Unlock()
					if !ok {
						return "$-1\r\n"
					}
					return fmt.Sprintf("$%d\r\n%s\r\n", len(v), v)
				case "DEL":
					mu.Lock()
					var deleted int
					for _, k := range cmd[1:] {
						if _, ok := kv[k]; ok {
							delete(kv, k)
							deleted++
						}
					}
					mu.Unlock()
					return fmt.Sprintf(":%d\r\n", deleted)
				default:
					return "+OK\r\n"
				}
			})
		}
	}()

	gate := &spyGate{}
	st := store.New(store.Settings{
		Addr:      ln.Addr().String(),
		KeyPrefix: "doki",
	}, gate)

	// Before Open, operations must fail cleanly with ErrNotInitialized.
	if _, _, err := st.Get(t.Context(), "a"); !errors.Is(err, store.ErrNotInitialized) {
		t.Fatalf("Get before Open = %v, want ErrNotInitialized", err)
	}

	if err := st.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Cache miss must return (nil, false, nil) and NOT count as gate failure.
	if v, ok, err := st.Get(t.Context(), "missing"); err != nil || ok || v != nil {
		t.Fatalf("Get missing = (%v, %v, %v), want (nil, false, nil)", v, ok, err)
	}

	// Negative TTL must be rejected locally.
	if err := st.Set(t.Context(), "k1", []byte("v1"), -time.Second); !errors.Is(err, store.ErrInvalidTTL) {
		t.Fatalf("Set negative ttl = %v, want ErrInvalidTTL", err)
	}

	if err := st.Set(t.Context(), "k1", []byte("hello"), 30*time.Second); err != nil {
		t.Fatalf("Set: %v", err)
	}
	val, ok, err := st.Get(t.Context(), "k1")
	if err != nil || !ok || !bytes.Equal(val, []byte("hello")) {
		t.Fatalf("Get k1 = (%q, %v, %v), want (hello, true, nil)", val, ok, err)
	}

	mu.Lock()
	_, storedPrefixed := kv["doki:k1"]
	mu.Unlock()
	if !storedPrefixed {
		t.Fatalf("expected stored key under prefix 'doki:k1', got keys %v", kv)
	}

	if err := st.Delete(t.Context(), "k1", ""); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := st.Get(t.Context(), "k1"); err != nil || ok {
		t.Fatalf("expected miss after Delete, got ok=%v err=%v", ok, err)
	}

	if gate.failures.Load() != 0 || gate.begins.Load() != gate.finishes.Load() {
		t.Fatalf("unexpected gate counts: begins=%d finishes=%d failures=%d",
			gate.begins.Load(), gate.finishes.Load(), gate.failures.Load())
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, _, err := st.Get(t.Context(), "k1"); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("Get after Close = %v, want ErrClosed", err)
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
