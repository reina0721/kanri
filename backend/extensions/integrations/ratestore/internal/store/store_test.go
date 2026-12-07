package store_test

import (
	"bufio"
	"context"
	"encoding/hex"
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

	"github.com/redis/go-redis/v9"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/ratestore/internal/store"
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
		"RATESTORE_ADDR":       "127.0.0.1:6379",
		"RATESTORE_PASSWORD":   "secret",
		"RATESTORE_DB":         "4",
		"RATESTORE_KEY_PREFIX": "rate",
	})
	if err != nil {
		t.Fatalf("Load valid: %v", err)
	}
	if cfg.Addr != "127.0.0.1:6379" || cfg.Password != "secret" || cfg.DB != 4 || cfg.KeyPrefix != "rate" {
		t.Fatalf("unexpected settings: %+v", cfg)
	}

	for _, tc := range []struct {
		name   string
		values configport.Values
		field  string
	}{
		{"negative db", configport.Values{"RATESTORE_DB": "-1"}, "RATESTORE_DB"},
		{"invalid db", configport.Values{"RATESTORE_DB": "xyz"}, "RATESTORE_DB"},
		{"addr whitespace", configport.Values{"RATESTORE_ADDR": "127.0.0.1 6379"}, "RATESTORE_ADDR"},
		{"prefix whitespace", configport.Values{"RATESTORE_KEY_PREFIX": "bad prefix"}, "RATESTORE_KEY_PREFIX"},
		{"password null", configport.Values{"RATESTORE_PASSWORD": "a\x00b"}, "RATESTORE_PASSWORD"},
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

func TestDisabledFallback(t *testing.T) {
	st := store.New(store.Settings{}, nil)
	if st.Enabled() {
		t.Fatal("expected Enabled() == false when addr is empty")
	}
	if err := st.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	allowed, retryAfter, err := st.Allow(t.Context(), "login:u1", 10, time.Minute)
	if !allowed || retryAfter != 0 || !errors.Is(err, store.ErrDisabled) {
		t.Fatalf("Allow disabled = (%v, %v, %v), want (true, 0, ErrDisabled)", allowed, retryAfter, err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestLuaScriptSyntaxAndArguments(t *testing.T) {
	src := store.ScriptSource()
	if strings.TrimSpace(src) == "" {
		t.Fatal("Lua script source must not be empty")
	}

	// Verify script SHA-1 matches go-redis NewScript computation.
	st := store.New(store.Settings{KeyPrefix: "rl"}, nil)
	hash := st.ScriptHash()
	if len(hash) != 40 {
		t.Fatalf("expected 40-char SHA-1 hash, got %q", hash)
	}
	if _, err := hex.DecodeString(hash); err != nil {
		t.Fatalf("invalid hex hash %q: %v", hash, err)
	}
	if want := redis.NewScript(src).Hash(); hash != want {
		t.Fatalf("hash mismatch: got %q want %q", hash, want)
	}

	// Verify essential Lua script tokens and balanced if/then/end blocks.
	for _, token := range []string{"KEYS[1]", "ARGV[1]", "ARGV[2]", `"GET"`, `"PTTL"`, `"INCR"`, `"PEXPIRE"`, "return {1, 0}", "return {0, pttl}"} {
		if !strings.Contains(src, token) {
			t.Errorf("Lua script missing expected token %q", token)
		}
	}
	var ifCount, thenCount, endCount int
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "--") || trimmed == "" {
			continue
		}
		for _, word := range strings.Fields(trimmed) {
			switch word {
			case "if":
				ifCount++
			case "then":
				thenCount++
			case "end":
				endCount++
			}
		}
	}
	if ifCount == 0 || ifCount != thenCount || ifCount != endCount {
		t.Fatalf("unbalanced Lua blocks: if=%d then=%d end=%d", ifCount, thenCount, endCount)
	}

	// Argument validation and prefixing.
	key, args, err := st.BuildAllowArgs("login:1.2.3.4", 5, 2*time.Second)
	if err != nil {
		t.Fatalf("BuildAllowArgs valid: %v", err)
	}
	if key != "rl:login:1.2.3.4" || len(args) != 2 || args[0] != 5 || args[1] != int64(2000) {
		t.Fatalf("unexpected BuildAllowArgs output: key=%q args=%v", key, args)
	}
	// Sub-millisecond positive window clamps to 1ms.
	_, subArgs, err := st.BuildAllowArgs("fast", 1, 500*time.Microsecond)
	if err != nil || subArgs[1] != int64(1) {
		t.Fatalf("sub-ms clamp failed: args=%v err=%v", subArgs, err)
	}
	for _, bad := range []struct {
		name   string
		key    string
		limit  int
		window time.Duration
	}{
		{"empty key", "", 5, time.Second},
		{"blank key", "   ", 5, time.Second},
		{"zero limit", "k", 0, time.Second},
		{"negative limit", "k", -3, time.Second},
		{"zero window", "k", 5, 0},
		{"negative window", "k", 5, -time.Second},
	} {
		if _, _, err := st.BuildAllowArgs(bad.key, bad.limit, bad.window); !errors.Is(err, store.ErrInvalidArgument) {
			t.Errorf("%s: got err=%v, want ErrInvalidArgument", bad.name, err)
		}
	}

	// Reply decoding validation.
	allowed, retry, err := store.ParseScriptReply([]any{int64(1), int64(0)})
	if err != nil || !allowed || retry != 0 {
		t.Fatalf("ParseScriptReply allow = (%v, %v, %v)", allowed, retry, err)
	}
	allowed, retry, err = store.ParseScriptReply([]any{int64(0), int64(1500)})
	if err != nil || allowed || retry != 1500*time.Millisecond {
		t.Fatalf("ParseScriptReply deny = (%v, %v, %v)", allowed, retry, err)
	}
	for _, malformed := range [][]any{
		{int64(1)},
		{int64(2), int64(0)},
		{"1", int64(0)},
		{int64(0), "100"},
	} {
		if _, _, err := store.ParseScriptReply(malformed); !errors.Is(err, store.ErrMalformedReply) {
			t.Errorf("ParseScriptReply(%v) = %v, want ErrMalformedReply", malformed, err)
		}
	}
}

func TestRedisRateStoreAllowOverLoopbackStub(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	loadedSHA := ""

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	runBucket := func(key string, limit, windowMs int) string {
		mu.Lock()
		defer mu.Unlock()
		if counts[key] >= limit {
			return fmt.Sprintf("*2\r\n:0\r\n:%d\r\n", windowMs)
		}
		counts[key]++
		return "*2\r\n:1\r\n:0\r\n"
	}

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
				case "EVALSHA":
					// EVALSHA sha numkeys key limit windowMs
					if len(cmd) < 6 {
						return "-ERR wrong args\r\n"
					}
					mu.Lock()
					known := loadedSHA != "" && loadedSHA == cmd[1]
					mu.Unlock()
					if !known {
						return "-NOSCRIPT No matching script. Please use EVAL.\r\n"
					}
					limit, _ := strconv.Atoi(cmd[4])
					windowMs, _ := strconv.Atoi(cmd[5])
					return runBucket(cmd[3], limit, windowMs)
				case "EVAL":
					// EVAL script numkeys key limit windowMs
					if len(cmd) < 6 {
						return "-ERR wrong args\r\n"
					}
					mu.Lock()
					loadedSHA = redis.NewScript(cmd[1]).Hash()
					mu.Unlock()
					limit, _ := strconv.Atoi(cmd[4])
					windowMs, _ := strconv.Atoi(cmd[5])
					return runBucket(cmd[3], limit, windowMs)
				default:
					return "+OK\r\n"
				}
			})
		}
	}()

	gate := &spyGate{}
	st := store.New(store.Settings{
		Addr:      ln.Addr().String(),
		KeyPrefix: "adm",
	}, gate)

	if _, _, err := st.Allow(t.Context(), "login:ip", 2, 5*time.Second); !errors.Is(err, store.ErrNotInitialized) {
		t.Fatalf("Allow before Open = %v, want ErrNotInitialized", err)
	}
	if err := st.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}

	for i := range 2 {
		allowed, retry, err := st.Allow(t.Context(), "login:ip", 2, 5*time.Second)
		if err != nil || !allowed || retry != 0 {
			t.Fatalf("Allow #%d = (%v, %v, %v), want (true, 0, nil)", i+1, allowed, retry, err)
		}
	}

	allowed, retry, err := st.Allow(t.Context(), "login:ip", 2, 5*time.Second)
	if err != nil || allowed || retry != 5*time.Second {
		t.Fatalf("Allow #3 = (%v, %v, %v), want (false, 5s, nil)", allowed, retry, err)
	}

	mu.Lock()
	gotCount := counts["adm:login:ip"]
	mu.Unlock()
	if gotCount != 2 {
		t.Fatalf("expected bucket 'adm:login:ip' count=2, got %d", gotCount)
	}
	if gate.failures.Load() != 0 || gate.begins.Load() != gate.finishes.Load() {
		t.Fatalf("unexpected gate counts: begins=%d finishes=%d failures=%d",
			gate.begins.Load(), gate.finishes.Load(), gate.failures.Load())
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, _, err := st.Allow(t.Context(), "login:ip", 2, 5*time.Second); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("Allow after Close = %v, want ErrClosed", err)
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
