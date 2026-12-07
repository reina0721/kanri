package broker

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/redis/go-redis/v9"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

func (b *Broker) openRedis(ctx context.Context) error {
	if b.cfg.Addr == "" {
		return ErrMissingAddr
	}
	client := redis.NewClient(&redis.Options{
		Addr:     b.cfg.Addr,
		Password: b.cfg.Password,
		DB:       b.cfg.DB,
	})

	callCtx, finish, err := dependency.Begin(ctx, b.gate)
	if err != nil {
		return errors.Join(err, client.Close())
	}
	pingErr := client.Ping(callCtx).Err()
	finish(pingErr != nil && !errors.Is(pingErr, context.Canceled))
	if pingErr != nil {
		return errors.Join(fmt.Errorf("pubsub redis ping: %w", pingErr), client.Close())
	}

	b.mu.Lock()
	if b.closed || b.quiescing {
		b.mu.Unlock()
		return errors.Join(ErrClosed, client.Close())
	}
	if b.opened {
		b.mu.Unlock()
		return client.Close()
	}
	b.redisClient = client
	b.opened = true
	b.mu.Unlock()
	return nil
}

func (b *Broker) publishRedis(ctx context.Context, qualified string, payload []byte) error {
	b.mu.RLock()
	if b.quiescing || b.closed {
		b.mu.RUnlock()
		return ErrClosed
	}
	client := b.redisClient
	if client == nil {
		b.mu.RUnlock()
		return ErrNotInitialized
	}
	b.wg.Add(1)
	b.mu.RUnlock()
	defer b.wg.Done()

	callCtx, finish, err := dependency.Begin(ctx, b.gate)
	if err != nil {
		return err
	}
	pubErr := client.Publish(callCtx, qualified, payload).Err()
	finish(pubErr != nil && !errors.Is(pubErr, context.Canceled))
	return pubErr
}

func (b *Broker) subscribeRedis(ctx context.Context, qualified string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	b.mu.RLock()
	if b.quiescing || b.closed {
		b.mu.RUnlock()
		return nil, ErrClosed
	}
	client := b.redisClient
	if client == nil {
		b.mu.RUnlock()
		return nil, ErrNotInitialized
	}
	b.mu.RUnlock()

	callCtx, finish, err := dependency.Begin(ctx, b.gate)
	if err != nil {
		return nil, err
	}
	ps := client.Subscribe(callCtx, qualified)
	_, recvErr := ps.Receive(callCtx)
	finish(recvErr != nil && !errors.Is(recvErr, context.Canceled))
	if recvErr != nil {
		return nil, errors.Join(fmt.Errorf("pubsub redis subscribe: %w", recvErr), ps.Close())
	}

	subCtx, cancel := context.WithCancel(context.Background())
	entry := &extSub{
		stopFn: func() {
			cancel()
			// Unblock subscriber channel reader on unsubscribe/quiesce; error is non-actionable during teardown.
			_ = ps.Close()
		},
	}

	b.mu.Lock()
	if b.quiescing || b.closed {
		b.mu.Unlock()
		entry.stop()
		return nil, ErrClosed
	}
	b.nextID++
	id := b.nextID
	b.extSubs[id] = entry
	b.wg.Add(1)
	b.mu.Unlock()

	go func() {
		defer b.wg.Done()
		defer entry.stop()
		ch := ps.Channel()
		for {
			select {
			case <-subCtx.Done():
				return
			case msg, ok := <-ch:
				if !ok || subCtx.Err() != nil {
					return
				}
				handler(subCtx, []byte(msg.Payload))
			}
		}
	}()

	var unsubOnce sync.Once
	unsubscribe := func() {
		unsubOnce.Do(func() {
			b.mu.Lock()
			delete(b.extSubs, id)
			b.mu.Unlock()
			entry.stop()
		})
	}
	return unsubscribe, nil
}
