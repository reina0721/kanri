package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

const rateLimitLuaScript = `
-- Atomic fixed-window rate limiter with self-healing TTL.
-- KEYS[1]: rate-limit bucket key
-- ARGV[1]: limit (integer >= 1)
-- ARGV[2]: window_ms (integer >= 1)
-- Returns: {allowed (1 or 0), retry_after_ms (integer >= 0)}
local key = KEYS[1]
local limit = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
if not limit or not window_ms or limit < 1 or window_ms < 1 then
	return redis.error_reply("ERR invalid rate limit arguments")
end
local current = tonumber(redis.call("GET", key) or "0")
local pttl = redis.call("PTTL", key)
if current > 0 and pttl == -1 then
	redis.call("PEXPIRE", key, window_ms)
	pttl = window_ms
end
if current >= limit then
	if pttl < 1 then
		pttl = window_ms
	end
	return {0, pttl}
end
local next_count = redis.call("INCR", key)
if next_count == 1 or pttl < 0 then
	redis.call("PEXPIRE", key, window_ms)
end
return {1, 0}
`

var (
	ErrDisabled        = errors.New("ratestore: disabled")
	ErrNotInitialized  = errors.New("ratestore: store not initialized")
	ErrClosed          = errors.New("ratestore: store closed")
	ErrInvalidArgument = errors.New("ratestore: invalid allow argument")
	ErrMalformedReply  = errors.New("ratestore: malformed script reply")
)

var _ admission.DistributedStore = (*Store)(nil)

// Store implements admission.DistributedStore over Redis using a single-round-trip Lua script,
// or returns ErrDisabled when RATESTORE_ADDR is empty.
type Store struct {
	cfg    Settings
	gate   dependency.Gate
	script *redis.Script

	mu     sync.RWMutex
	closed bool
	client *redis.Client
}

// New constructs a Store without performing network I/O.
func New(cfg Settings, gate dependency.Gate) *Store {
	return &Store{
		cfg:    cfg,
		gate:   gate,
		script: redis.NewScript(rateLimitLuaScript),
	}
}

// ScriptSource returns the Lua source executed for atomic quota checks.
func ScriptSource() string {
	return rateLimitLuaScript
}

// ScriptHash returns the SHA-1 digest computed for the Lua script.
func (s *Store) ScriptHash() string {
	return s.script.Hash()
}

// Enabled reports whether a remote rate-limit backend address is configured.
func (s *Store) Enabled() bool {
	return s.cfg.Addr != ""
}

// QualifyKey applies the configured key prefix to bucketKey.
func (s *Store) QualifyKey(bucketKey string) string {
	if bucketKey == "" || s.cfg.KeyPrefix == "" {
		return bucketKey
	}
	if strings.HasSuffix(s.cfg.KeyPrefix, ":") || strings.HasSuffix(s.cfg.KeyPrefix, ".") || strings.HasSuffix(s.cfg.KeyPrefix, "/") {
		return s.cfg.KeyPrefix + bucketKey
	}
	return s.cfg.KeyPrefix + ":" + bucketKey
}

// BuildAllowArgs validates inputs and computes the qualified key and Lua ARGV slice.
func (s *Store) BuildAllowArgs(bucketKey string, limit int, window time.Duration) (string, []any, error) {
	if strings.TrimSpace(bucketKey) == "" || limit <= 0 || window <= 0 {
		return "", nil, ErrInvalidArgument
	}
	windowMs := window.Milliseconds()
	if windowMs < 1 {
		windowMs = 1
	}
	return s.QualifyKey(bucketKey), []any{limit, windowMs}, nil
}

// ParseScriptReply decodes the {allowed, retryAfterMillis} pair returned by the Lua script.
func ParseScriptReply(raw []any) (bool, time.Duration, error) {
	if len(raw) != 2 {
		return false, 0, fmt.Errorf("%w: expected 2 elements, got %d", ErrMalformedReply, len(raw))
	}
	allowedNum, ok := toInt64(raw[0])
	if !ok || (allowedNum != 0 && allowedNum != 1) {
		return false, 0, fmt.Errorf("%w: invalid allowed flag %v", ErrMalformedReply, raw[0])
	}
	retryMs, ok := toInt64(raw[1])
	if !ok {
		return false, 0, fmt.Errorf("%w: invalid retryAfterMillis %v", ErrMalformedReply, raw[1])
	}
	if allowedNum == 1 {
		return true, 0, nil
	}
	if retryMs < 0 {
		retryMs = 0
	}
	return false, time.Duration(retryMs) * time.Millisecond, nil
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	default:
		return 0, false
	}
}

// Open connects and pings Redis during host Init. When RATESTORE_ADDR is empty,
// Open succeeds as a no-op and Allow returns ErrDisabled.
func (s *Store) Open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.Enabled() {
		return nil
	}

	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return ErrClosed
	}
	if s.client != nil {
		s.mu.RUnlock()
		return nil
	}
	s.mu.RUnlock()

	client := redis.NewClient(&redis.Options{
		Addr:     s.cfg.Addr,
		Password: s.cfg.Password,
		DB:       s.cfg.DB,
	})

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return errors.Join(err, client.Close())
	}
	pingErr := client.Ping(callCtx).Err()
	finish(pingErr != nil && !errors.Is(pingErr, context.Canceled))
	if pingErr != nil {
		return errors.Join(fmt.Errorf("ratestore ping: %w", pingErr), client.Close())
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.Join(ErrClosed, client.Close())
	}
	if s.client != nil {
		s.mu.Unlock()
		return client.Close()
	}
	s.client = client
	s.mu.Unlock()
	return nil
}

// Close releases the underlying Redis client pool during host shutdown.
func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	c := s.client
	s.client = nil
	s.mu.Unlock()
	if c == nil {
		return nil
	}
	return c.Close()
}

// Allow executes an atomic quota check for bucketKey. When disabled it returns (true, 0, ErrDisabled).
func (s *Store) Allow(ctx context.Context, bucketKey string, limit int, window time.Duration) (bool, time.Duration, error) {
	if !s.Enabled() {
		return true, 0, ErrDisabled
	}
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}
	qualified, args, err := s.BuildAllowArgs(bucketKey, limit, window)
	if err != nil {
		return false, 0, err
	}
	client, err := s.activeClient()
	if err != nil {
		return false, 0, err
	}

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return false, 0, err
	}
	raw, runErr := s.script.Run(callCtx, client, []string{qualified}, args...).Slice()
	finish(runErr != nil && !errors.Is(runErr, context.Canceled))
	if runErr != nil {
		return false, 0, runErr
	}
	return ParseScriptReply(raw)
}

func (s *Store) activeClient() (*redis.Client, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, ErrClosed
	}
	if s.client == nil {
		return nil, ErrNotInitialized
	}
	return s.client, nil
}
