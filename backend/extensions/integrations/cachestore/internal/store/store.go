package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

var (
	ErrNotInitialized = errors.New("cachestore: store not initialized")
	ErrClosed         = errors.New("cachestore: store closed")
	ErrInvalidTTL     = errors.New("cachestore: ttl must not be negative")
)

var _ cache.RemoteStore = (*Store)(nil)

// Store implements cache.RemoteStore over Redis, or operates as a zero-dependency
// no-op when CACHESTORE_ADDR is empty.
type Store struct {
	cfg  Settings
	gate dependency.Gate

	mu     sync.RWMutex
	closed bool
	client *redis.Client
}

// New constructs a Store without performing network I/O.
func New(cfg Settings, gate dependency.Gate) *Store {
	return &Store{
		cfg:  cfg,
		gate: gate,
	}
}

// Enabled reports whether a remote cache address is configured.
func (s *Store) Enabled() bool {
	return s.cfg.Addr != ""
}

// QualifyKey applies the configured key prefix to key.
func (s *Store) QualifyKey(key string) string {
	if key == "" || s.cfg.KeyPrefix == "" {
		return key
	}
	if strings.HasSuffix(s.cfg.KeyPrefix, ":") || strings.HasSuffix(s.cfg.KeyPrefix, ".") || strings.HasSuffix(s.cfg.KeyPrefix, "/") {
		return s.cfg.KeyPrefix + key
	}
	return s.cfg.KeyPrefix + ":" + key
}

// Open connects and pings the configured remote cache during host Init.
// When CACHESTORE_ADDR is empty, Open is a graceful no-op.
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
		Addr:            s.cfg.Addr,
		Password:        s.cfg.Password,
		DB:              s.cfg.DB,
		PoolSize:        32,
		MinIdleConns:    4,
		ConnMaxIdleTime: 10 * time.Minute,
	})

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return errors.Join(err, client.Close())
	}
	pingErr := client.Ping(callCtx).Err()
	finish(pingErr != nil && !errors.Is(pingErr, context.Canceled))
	if pingErr != nil {
		return errors.Join(fmt.Errorf("cachestore ping: %w", pingErr), client.Close())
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

// Get retrieves key from the remote store. In disabled mode it returns a clean miss.
func (s *Store) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if !s.Enabled() || key == "" {
		return nil, false, nil
	}
	client, err := s.activeClient()
	if err != nil {
		return nil, false, err
	}

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return nil, false, err
	}
	val, getErr := client.Get(callCtx, s.QualifyKey(key)).Bytes()
	if errors.Is(getErr, redis.Nil) {
		finish(false)
		return nil, false, nil
	}
	finish(getErr != nil && !errors.Is(getErr, context.Canceled))
	if getErr != nil {
		return nil, false, getErr
	}
	return val, true, nil
}

// Set writes key/value with ttl to the remote store. In disabled mode it is a no-op.
func (s *Store) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.Enabled() || key == "" {
		return nil
	}
	if ttl < 0 {
		return ErrInvalidTTL
	}
	client, err := s.activeClient()
	if err != nil {
		return err
	}

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return err
	}
	setErr := client.Set(callCtx, s.QualifyKey(key), value, ttl).Err()
	finish(setErr != nil && !errors.Is(setErr, context.Canceled))
	return setErr
}

// Delete removes one or more keys from the remote store. In disabled mode it is a no-op.
func (s *Store) Delete(ctx context.Context, keys ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.Enabled() || len(keys) == 0 {
		return nil
	}
	qualified := make([]string, 0, len(keys))
	for _, k := range keys {
		if k != "" {
			qualified = append(qualified, s.QualifyKey(k))
		}
	}
	if len(qualified) == 0 {
		return nil
	}
	client, err := s.activeClient()
	if err != nil {
		return err
	}

	callCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return err
	}
	delErr := client.Del(callCtx, qualified...).Err()
	finish(delErr != nil && !errors.Is(delErr, context.Canceled))
	return delErr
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
