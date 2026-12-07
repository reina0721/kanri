package broker

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// DriverFactory implements storage.DriverFactory for kind=pubsub across memory, redis, and nats.
type DriverFactory struct {
	driver string
	gates  dependency.Factory
}

func NewDriverFactory(driver string, gates dependency.Factory) *DriverFactory {
	return &DriverFactory{driver: driver, gates: gates}
}

func (f *DriverFactory) Meta() storage.DriverMeta {
	switch f.driver {
	case DriverRedis:
		return storage.DriverMeta{
			Driver:       DriverRedis,
			SlotID:       "pubsub:remote",
			Kind:         storage.KindPubSub,
			DisplayName:  "Redis Pub/Sub",
			Description:  "Cross-node realtime and cache-invalidation message backplane over Redis Pub/Sub.",
			SecretFields: []string{"password"},
			Fields: []storage.DriverFieldSpec{
				{Key: "addr", Type: "string", Required: true, Placeholder: "127.0.0.1:6379"},
				{Key: "password", Type: "secret", Sensitive: true, Placeholder: "Optional password"},
				{Key: "db", Type: "int", Default: 0, Placeholder: "0"},
				{Key: "channelPrefix", Type: "string", Placeholder: "kanri:"},
			},
		}
	case DriverNATS:
		return storage.DriverMeta{
			Driver:      DriverNATS,
			SlotID:      "pubsub:stream",
			Kind:        storage.KindPubSub,
			DisplayName: "NATS Core",
			Description: "Cross-node realtime event backplane over NATS Core.",
			Fields: []storage.DriverFieldSpec{
				{Key: "addr", Type: "string", Required: true, Placeholder: "nats://127.0.0.1:4222"},
				{Key: "channelPrefix", Type: "string", Placeholder: "kanri."},
			},
		}
	default:
		return storage.DriverMeta{
			Driver:      DriverMemory,
			SlotID:      "pubsub:memory",
			Kind:        storage.KindPubSub,
			DisplayName: "In-Process Pub/Sub",
			Description: "Single-node in-process event bus for cache invalidation and realtime delivery.",
		}
	}
}

func (f *DriverFactory) parseSettings(spec storage.StoreSpec) (Settings, error) {
	cfg := Settings{Driver: f.driver}
	if f.driver == DriverMemory {
		return cfg, nil
	}
	addr, _ := spec.Config["addr"].(string)
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return Settings{}, errors.New("pubsub store requires non-empty 'addr'")
	}
	cfg.Addr = addr
	cfg.Password, _ = spec.Config["password"].(string)
	if prefix, ok := spec.Config["channelPrefix"].(string); ok {
		cfg.ChannelPrefix = strings.TrimSpace(prefix)
	}
	switch v := spec.Config["db"].(type) {
	case int:
		cfg.DB = v
	case int64:
		cfg.DB = int(v)
	case float64:
		cfg.DB = int(v)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			cfg.DB = n
		}
	}
	return cfg, nil
}

func (f *DriverFactory) Probe(ctx context.Context, spec storage.StoreSpec, _ storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	cfg, err := f.parseSettings(spec)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "pubsub.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	b := New(cfg, nil)
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := b.Open(pCtx); err != nil {
		return storage.ProbeResult{OK: false, Code: "pubsub.open_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	// Best-effort probe broker shutdown after Open succeeded.
	_ = b.Close(context.Background())
	return storage.ProbeResult{
		OK:            true,
		Code:          "pubsub.ok",
		Message:       "Pub/Sub broker reachable",
		LatencyMs:     time.Since(start).Milliseconds(),
		EngineVersion: f.driver,
	}
}

func (f *DriverFactory) Open(ctx context.Context, id string, spec storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	cfg, err := f.parseSettings(spec)
	if err != nil {
		return storage.OpenedStore{}, err
	}
	gate, err := dependency.Open(f.gates, dependency.Descriptor{Purpose: "realtime.broker." + id}, dependency.Policy{})
	if err != nil {
		return storage.OpenedStore{}, err
	}
	b := New(cfg, gate)
	if err := b.Open(ctx); err != nil {
		return storage.OpenedStore{}, err
	}
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindPubSub,
		Driver:        f.driver,
		EngineVersion: f.driver,
		PubSub:        b,
		Ping: func(pCtx context.Context) error {
			b.mu.RLock()
			closed := b.closed || b.quiescing
			rc := b.redisClient
			nc := b.natsConn
			b.mu.RUnlock()
			if closed {
				return ErrClosed
			}
			if rc != nil {
				return rc.Ping(pCtx).Err()
			}
			if nc != nil && !nc.IsConnected() {
				return errors.New("nats disconnected")
			}
			return nil
		},
		Close: b.Close,
	}, nil
}
