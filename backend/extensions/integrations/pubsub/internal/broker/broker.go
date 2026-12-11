package broker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nats-io/nats.go"
	"github.com/redis/go-redis/v9"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

const defaultSubQueueSize = 64

var (
	ErrClosed         = errors.New("pubsub: broker closed or quiescing")
	ErrNotInitialized = errors.New("pubsub: broker not initialized")
	ErrInvalidChannel = errors.New("pubsub: channel must not be empty")
	ErrInvalidHandler = errors.New("pubsub: handler must not be nil")
	ErrMissingAddr    = errors.New("pubsub: PUBSUB_ADDR is required for external driver")
	ErrUnknownDriver  = errors.New("pubsub: unknown driver")
)

var _ realtime.Broker = (*Broker)(nil)

type extSub struct {
	stopOnce sync.Once
	stopFn   func()
}

func (s *extSub) stop() {
	s.stopOnce.Do(func() {
		if s.stopFn != nil {
			s.stopFn()
		}
	})
}

// Broker implements realtime.Broker across in-memory, Redis Pub/Sub, and NATS Core transports.
type Broker struct {
	cfg  Settings
	gate dependency.Gate

	mu          sync.RWMutex
	opened      bool
	quiescing   bool
	closed      bool
	nextID      uint64
	memSubs     map[string]map[uint64]*memSub
	extSubs     map[uint64]*extSub
	redisClient *redis.Client
	natsConn    *nats.Conn

	publishedTotal atomic.Int64
	deliveredTotal atomic.Int64
	droppedTotal   atomic.Int64

	wg sync.WaitGroup
}

// Stats returns live active channel/subscriber counts and publish/drop metrics.
func (b *Broker) Stats(context.Context) (realtime.BrokerStats, error) {
	b.mu.RLock()
	chans := int64(len(b.memSubs))
	var subs int64
	for _, m := range b.memSubs {
		subs += int64(len(m))
	}
	subs += int64(len(b.extSubs))
	drv := string(b.cfg.Driver)
	b.mu.RUnlock()
	return realtime.BrokerStats{
		Driver:            drv,
		ActiveChannels:    chans,
		ActiveSubscribers: subs,
		PublishedTotal:    b.publishedTotal.Load(),
		DeliveredTotal:    b.deliveredTotal.Load(),
		DroppedTotal:      b.droppedTotal.Load(),
		Supported:         true,
	}, nil
}

// New constructs a Broker without performing network I/O or spawning goroutines.
func New(cfg Settings, gate dependency.Gate) *Broker {
	if cfg.Driver == "" {
		cfg.Driver = DriverMemory
	}
	return &Broker{
		cfg:     cfg,
		gate:    gate,
		memSubs: make(map[string]map[uint64]*memSub),
		extSubs: make(map[uint64]*extSub),
	}
}

// QualifyChannel applies the configured channel prefix to a logical channel name.
func (b *Broker) QualifyChannel(channel string) string {
	if channel == "" || b.cfg.ChannelPrefix == "" {
		return channel
	}
	if strings.HasSuffix(b.cfg.ChannelPrefix, ":") || strings.HasSuffix(b.cfg.ChannelPrefix, ".") || strings.HasSuffix(b.cfg.ChannelPrefix, "/") {
		return b.cfg.ChannelPrefix + channel
	}
	return b.cfg.ChannelPrefix + ":" + channel
}

// Open validates driver preconditions and establishes external broker connections during host Init.
func (b *Broker) Open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.RLock()
	if b.closed || b.quiescing {
		b.mu.RUnlock()
		return ErrClosed
	}
	if b.opened {
		b.mu.RUnlock()
		return nil
	}
	b.mu.RUnlock()

	switch b.cfg.Driver {
	case DriverMemory:
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.closed || b.quiescing {
			return ErrClosed
		}
		b.opened = true
		return nil
	case DriverRedis:
		return b.openRedis(ctx)
	case DriverNATS:
		return b.openNATS(ctx)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownDriver, b.cfg.Driver)
	}
}

// Publish sends payload to all subscribers of channel.
func (b *Broker) Publish(ctx context.Context, channel string, payload []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if channel == "" {
		return ErrInvalidChannel
	}
	qualified := b.QualifyChannel(channel)
	switch b.cfg.Driver {
	case DriverMemory:
		return b.publishMemory(qualified, payload)
	case DriverRedis:
		return b.publishRedis(ctx, qualified, payload)
	case DriverNATS:
		return b.publishNATS(ctx, qualified, payload)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownDriver, b.cfg.Driver)
	}
}

// Subscribe attaches handler to channel until the returned unsubscribe callback or Quiesce runs.
func (b *Broker) Subscribe(ctx context.Context, channel string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if channel == "" {
		return nil, ErrInvalidChannel
	}
	if handler == nil {
		return nil, ErrInvalidHandler
	}
	qualified := b.QualifyChannel(channel)
	switch b.cfg.Driver {
	case DriverMemory:
		return b.subscribeMemory(qualified, handler)
	case DriverRedis:
		return b.subscribeRedis(ctx, qualified, handler)
	case DriverNATS:
		return b.subscribeNATS(ctx, qualified, handler)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownDriver, b.cfg.Driver)
	}
}

// Quiesce stops accepting new publishes/subscriptions, cancels active subscribers,
// and waits for all in-flight operations and subscriber goroutines to exit.
func (b *Broker) Quiesce(ctx context.Context) error {
	b.mu.Lock()
	b.quiescing = true

	for chName, subs := range b.memSubs {
		for _, sub := range subs {
			sub.cancel()
			close(sub.ch)
		}
		delete(b.memSubs, chName)
	}

	extStops := make([]*extSub, 0, len(b.extSubs))
	for id, sub := range b.extSubs {
		extStops = append(extStops, sub)
		delete(b.extSubs, id)
	}
	b.mu.Unlock()

	for _, sub := range extStops {
		sub.stop()
	}

	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close ensures Quiesce completes and releases underlying external client connections.
func (b *Broker) Close(ctx context.Context) error {
	quiesceErr := b.Quiesce(ctx)

	b.mu.Lock()
	b.closed = true
	rc := b.redisClient
	b.redisClient = nil
	nc := b.natsConn
	b.natsConn = nil
	b.mu.Unlock()

	var closeErr error
	if rc != nil {
		closeErr = errors.Join(closeErr, rc.Close())
	}
	if nc != nil {
		if err := nc.Drain(); err != nil && !errors.Is(err, nats.ErrConnectionClosed) {
			nc.Close()
			closeErr = errors.Join(closeErr, err)
		}
	}
	return errors.Join(quiesceErr, closeErr)
}
