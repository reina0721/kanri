package store

import (
	"context"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
)

var (
	_ cache.StatsProvider = (*Store)(nil)
	_ cache.StatsProvider = noopRemoteCache{}
)

func (noopRemoteCache) Stats(context.Context) (cache.EngineStats, error) {
	return cache.EngineStats{Driver: "memory", Supported: true}, nil
}

// Stats queries Redis/Valkey INFO and DBSIZE for live cache telemetry.
func (s *Store) Stats(ctx context.Context) (cache.EngineStats, error) {
	client, err := s.activeClient()
	if err != nil {
		return cache.EngineStats{Driver: "redis", Supported: false}, err
	}
	out := cache.EngineStats{Driver: "redis", Supported: true}
	if n, err := client.DBSize(ctx).Result(); err == nil {
		out.KeyCount = n
	}
	if info, err := client.Info(ctx, "memory", "stats", "clients").Result(); err == nil {
		for _, line := range strings.Split(info, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			switch k {
			case "used_memory":
				out.UsedMemoryBytes = n
			case "maxmemory":
				out.MaxMemoryBytes = n
			case "keyspace_hits":
				out.Hits = n
			case "keyspace_misses":
				out.Misses = n
			case "evicted_keys":
				out.Evictions = n
			case "connected_clients":
				out.ConnectedClients = int(n)
			}
		}
	}
	return out, nil
}
