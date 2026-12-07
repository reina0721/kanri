package probe

import (
	"context"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
)

// Tester validates in-memory or Redis cache connectivity during Setup Mode.
type Tester struct{}

func New() Tester { return Tester{} }

func (Tester) TestCache(ctx context.Context, cfg setup.CacheConfig) setup.ProbeResult {
	start := time.Now()
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" || mode == setup.CacheModeMemory {
		return setup.ProbeResult{
			OK:        true,
			Code:      "setup.cache.memory_ok",
			Message:   "In-process memory cache requires no external service.",
			LatencyMs: time.Since(start).Milliseconds(),
			Details:   map[string]any{"mode": setup.CacheModeMemory},
		}
	}
	if mode != setup.CacheModeRemote && mode != "redis" {
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.cache.invalid_mode",
			Message:   "Unsupported cache mode.",
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.cache.invalid_addr",
			Message:   "Redis address (host:port) is required.",
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
	if cfg.DB < 0 || cfg.DB > 15 {
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.cache.invalid_db",
			Message:   "Redis database index must be between 0 and 15.",
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		MaxRetries:   0,
	})
	defer func() { _ = client.Close() }() // best-effort cleanup of ephemeral probe client

	if err := client.Ping(probeCtx).Err(); err != nil {
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.cache.unreachable",
			Message:   "Unable to connect or authenticate with Redis.",
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
	return setup.ProbeResult{
		OK:        true,
		Code:      "setup.cache.redis_ok",
		Message:   "Redis PING succeeded.",
		LatencyMs: time.Since(start).Milliseconds(),
		Details:   map[string]any{"mode": "redis"},
	}
}
