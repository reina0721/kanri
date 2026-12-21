package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const rateLimitLua = `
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
	if pttl < 1 then pttl = window_ms end
	return {0, pttl}
end
local next_count = redis.call("INCR", key)
if next_count == 1 or pttl < 0 then
	redis.call("PEXPIRE", key, window_ms)
end
return {1, 0}
`

const rateLimitMultiLua = `
local n = #KEYS
local planned = {}
local denied = false
local max_pttl = 0
for i = 1, n do
	local key = KEYS[i]
	local limit = tonumber(ARGV[(i - 1) * 2 + 1])
	local window_ms = tonumber(ARGV[(i - 1) * 2 + 2])
	if not limit or not window_ms or limit < 1 or window_ms < 1 then
		return redis.error_reply("ERR invalid rate limit arguments")
	end
	local current = tonumber(redis.call("GET", key) or "0")
	local pttl = redis.call("PTTL", key)
	if current > 0 and pttl == -1 then
		redis.call("PEXPIRE", key, window_ms)
		pttl = window_ms
	end
	local pending = planned[key] or 0
	if current + pending >= limit then
		if pttl < 1 then pttl = window_ms end
		denied = true
		if pttl > max_pttl then max_pttl = pttl end
	end
	planned[key] = pending + 1
end
if denied then
	return {0, max_pttl}
end
for i = 1, n do
	local key = KEYS[i]
	local window_ms = tonumber(ARGV[(i - 1) * 2 + 2])
	local pttl = redis.call("PTTL", key)
	local next_count = redis.call("INCR", key)
	if next_count == 1 or pttl < 0 then
		redis.call("PEXPIRE", key, window_ms)
	end
end
return {1, 0}
`

type noopRemoteCache struct{}

func (noopRemoteCache) Get(context.Context, string) ([]byte, bool, error) { return nil, false, nil }
func (noopRemoteCache) Set(context.Context, string, []byte, time.Duration) error {
	return nil
}
func (noopRemoteCache) Delete(context.Context, ...string) error { return nil }
func (noopRemoteCache) Enabled() bool                           { return false }

// MemoryDriverFactory implements storage.DriverFactory for kind=cache, driver=memory.
type MemoryDriverFactory struct{}

func NewMemoryDriverFactory() *MemoryDriverFactory { return &MemoryDriverFactory{} }

func (*MemoryDriverFactory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:      "memory",
		SlotID:      "cache:memory",
		Kind:        storage.KindCache,
		DisplayName: "In-Process Memory",
		Description: "Zero-dependency local in-process cache mode (relies on local L1 hotcache and in-process rate limiting).",
	}
}

func (*MemoryDriverFactory) Probe(context.Context, storage.StoreSpec, storage.OpenOptions) storage.ProbeResult {
	return storage.ProbeResult{
		OK:            true,
		Code:          "cache.memory.ok",
		Message:       "In-process memory cache ready",
		EngineVersion: "memory",
	}
}

func (*MemoryDriverFactory) Open(_ context.Context, id string, _ storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindCache,
		Driver:        "memory",
		EngineVersion: "memory",
		Cache:         noopRemoteCache{},
		Ping:          func(context.Context) error { return nil },
		Close:         func(context.Context) error { return nil },
	}, nil
}

// RedisDriverFactory implements storage.DriverFactory for kind=cache, driver=redis.
type RedisDriverFactory struct {
	gates dependency.Factory
}

func NewRedisDriverFactory(gates dependency.Factory) *RedisDriverFactory {
	return &RedisDriverFactory{gates: gates}
}

func (*RedisDriverFactory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:       "redis",
		SlotID:       "cache:remote",
		Kind:         storage.KindCache,
		DisplayName:  "Redis / Valkey",
		Description:  "External Redis/Valkey instance serving L2 distributed cache and atomic Lua fixed-window rate limiting.",
		SecretFields: []string{"password"},
		Fields: []storage.DriverFieldSpec{
			{Key: "addr", Type: "string", Required: true, Placeholder: "127.0.0.1:6379"},
			{Key: "password", Type: "secret", Sensitive: true, Placeholder: "Optional password"},
			{Key: "db", Type: "int", Default: 0, Placeholder: "0"},
			{Key: "keyPrefix", Type: "string", Placeholder: "kanri:"},
		},
	}
}

func parseRedisSpec(spec storage.StoreSpec) (Settings, error) {
	addr, _ := spec.Config["addr"].(string)
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return Settings{}, errors.New("redis cache store requires non-empty 'addr'")
	}
	pwd, _ := spec.Config["password"].(string)
	prefix, _ := spec.Config["keyPrefix"].(string)
	db := 0
	switch v := spec.Config["db"].(type) {
	case int:
		db = v
	case int64:
		db = int(v)
	case float64:
		db = int(v)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			db = n
		}
	}
	return Settings{
		Addr:      addr,
		Password:  pwd,
		DB:        db,
		KeyPrefix: strings.TrimSpace(prefix),
	}, nil
}

func (f *RedisDriverFactory) Probe(ctx context.Context, spec storage.StoreSpec, _ storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	cfg, err := parseRedisSpec(spec)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "redis.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	client := redis.NewClient(&redis.Options{Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB})
	defer func() {
		// Best-effort probe client shutdown after ping result is captured.
		_ = client.Close()
	}()
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pCtx).Err(); err != nil {
		return storage.ProbeResult{OK: false, Code: "redis.ping_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	ver := "redis"
	if info, err := client.Info(pCtx, "server").Result(); err == nil {
		for _, line := range strings.Split(info, "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "redis_version:"); ok {
				ver = "redis-" + strings.TrimSpace(rest)
				break
			}
		}
	}
	return storage.ProbeResult{
		OK:            true,
		Code:          "redis.ok",
		Message:       "Redis cache reachable",
		LatencyMs:     time.Since(start).Milliseconds(),
		EngineVersion: ver,
		Details:       map[string]any{"addr": cfg.Addr, "db": cfg.DB},
	}
}

func (f *RedisDriverFactory) Open(ctx context.Context, id string, spec storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	cfg, err := parseRedisSpec(spec)
	if err != nil {
		return storage.OpenedStore{}, err
	}
	gate, err := dependency.OpenReusable(f.gates, dependency.Descriptor{Purpose: dependency.NormalizeScopedName("cache.remote.", id)}, dependency.Policy{})
	if err != nil {
		return storage.OpenedStore{}, err
	}
	st := New(cfg, gate)
	if err := st.Open(ctx); err != nil {
		return storage.OpenedStore{}, err
	}
	rateLimiter := &redisRateAdapter{
		store:       st,
		script:      redis.NewScript(rateLimitLua),
		multiScript: redis.NewScript(rateLimitMultiLua),
	}
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindCache,
		Driver:        "redis",
		EngineVersion: "redis",
		Cache:         st,
		RateStore:     rateLimiter,
		Ping: func(pCtx context.Context) error {
			c, err := st.activeClient()
			if err != nil {
				return err
			}
			return c.Ping(pCtx).Err()
		},
		Close: func(context.Context) error {
			return st.Close()
		},
	}, nil
}

type redisRateAdapter struct {
	store       *Store
	script      *redis.Script
	multiScript *redis.Script
	crossSlot   atomic.Bool
}

var _ admission.DistributedStore = (*redisRateAdapter)(nil)
var _ admission.MultiDistributedStore = (*redisRateAdapter)(nil)
var _ cache.RemoteStore = (*Store)(nil)

func (r *redisRateAdapter) allowSequential(ctx context.Context, quotas []admission.RateQuota) (bool, time.Duration, error) {
	for _, q := range quotas {
		ok, retry, err := r.Allow(ctx, q.BucketKey, q.Limit, q.Window)
		if err != nil {
			return false, 0, err
		}
		if !ok {
			return false, retry, nil
		}
	}
	return true, 0, nil
}

func (r *redisRateAdapter) AllowMulti(ctx context.Context, quotas []admission.RateQuota) (bool, time.Duration, error) {
	if len(quotas) == 0 {
		return true, 0, nil
	}
	if len(quotas) == 1 {
		return r.Allow(ctx, quotas[0].BucketKey, quotas[0].Limit, quotas[0].Window)
	}
	if r.crossSlot.Load() {
		return r.allowSequential(ctx, quotas)
	}
	client, err := r.store.activeClient()
	if err != nil {
		return false, 0, err
	}
	keys := make([]string, len(quotas))
	argv := make([]any, 0, len(quotas)*2)
	for i, q := range quotas {
		if strings.TrimSpace(q.BucketKey) == "" || q.Limit <= 0 || q.Window <= 0 {
			return false, 0, errors.New("ratestore: invalid allow argument")
		}
		windowMs := q.Window.Milliseconds()
		if windowMs < 1 {
			windowMs = 1
		}
		keys[i] = r.store.QualifyKey("rl:" + q.BucketKey)
		argv = append(argv, q.Limit, windowMs)
	}
	callCtx, end, gateErr := dependency.Begin(ctx, r.store.gate)
	if gateErr != nil {
		return false, 0, gateErr
	}
	raw, err := r.multiScript.Run(callCtx, client, keys, argv...).Slice()
	if err != nil {
		if strings.Contains(err.Error(), "CROSSSLOT") {
			end(true)
			r.crossSlot.Store(true)
			return r.allowSequential(ctx, quotas)
		}
		end(false)
		return false, 0, err
	}
	end(true)
	if len(raw) != 2 {
		return false, 0, fmt.Errorf("ratestore: malformed reply len=%d", len(raw))
	}
	allowed, _ := raw[0].(int64)
	retryMs, _ := raw[1].(int64)
	if allowed == 1 {
		return true, 0, nil
	}
	if retryMs < 0 {
		retryMs = 0
	}
	return false, time.Duration(retryMs) * time.Millisecond, nil
}

func (r *redisRateAdapter) Allow(ctx context.Context, bucketKey string, limit int, window time.Duration) (bool, time.Duration, error) {
	if strings.TrimSpace(bucketKey) == "" || limit <= 0 || window <= 0 {
		return false, 0, errors.New("ratestore: invalid allow argument")
	}
	client, err := r.store.activeClient()
	if err != nil {
		return false, 0, err
	}
	windowMs := window.Milliseconds()
	if windowMs < 1 {
		windowMs = 1
	}
	qualified := r.store.QualifyKey("rl:" + bucketKey)
	callCtx, end, gateErr := dependency.Begin(ctx, r.store.gate)
	if gateErr != nil {
		return false, 0, gateErr
	}
	raw, err := r.script.Run(callCtx, client, []string{qualified}, limit, windowMs).Slice()
	if err != nil {
		end(false)
		return false, 0, err
	}
	end(true)
	if len(raw) != 2 {
		return false, 0, fmt.Errorf("ratestore: malformed reply len=%d", len(raw))
	}
	allowed, _ := raw[0].(int64)
	retryMs, _ := raw[1].(int64)
	if allowed == 1 {
		return true, 0, nil
	}
	if retryMs < 0 {
		retryMs = 0
	}
	return false, time.Duration(retryMs) * time.Millisecond, nil
}
