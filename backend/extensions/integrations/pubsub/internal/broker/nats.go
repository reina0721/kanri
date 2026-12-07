package broker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

func (b *Broker) openNATS(ctx context.Context) error {
	if b.cfg.Addr == "" {
		return ErrMissingAddr
	}
	callCtx, finish, err := dependency.Begin(ctx, b.gate)
	if err != nil {
		return err
	}

	opts := make([]nats.Option, 0, 2)
	if b.cfg.Password != "" {
		opts = append(opts, nats.Token(b.cfg.Password))
	}
	if deadline, ok := callCtx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			finish(false)
			return context.DeadlineExceeded
		}
		opts = append(opts, nats.Timeout(remaining))
	}

	nc, dialErr := nats.Connect(b.cfg.Addr, opts...)
	finish(dialErr != nil && !errors.Is(dialErr, context.Canceled))
	if dialErr != nil {
		return fmt.Errorf("pubsub nats connect: %w", dialErr)
	}
	if ctxErr := callCtx.Err(); ctxErr != nil {
		nc.Close()
		return ctxErr
	}

	b.mu.Lock()
	if b.closed || b.quiescing {
		b.mu.Unlock()
		nc.Close()
		return ErrClosed
	}
	if b.opened {
		b.mu.Unlock()
		nc.Close()
		return nil
	}
	b.natsConn = nc
	b.opened = true
	b.mu.Unlock()
	return nil
}

func (b *Broker) publishNATS(ctx context.Context, qualified string, payload []byte) error {
	b.mu.RLock()
	if b.quiescing || b.closed {
		b.mu.RUnlock()
		return ErrClosed
	}
	nc := b.natsConn
	if nc == nil {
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
	if err := callCtx.Err(); err != nil {
		finish(false)
		return err
	}
	pubErr := nc.Publish(qualified, payload)
	finish(pubErr != nil && !errors.Is(pubErr, context.Canceled))
	return pubErr
}

func (b *Broker) subscribeNATS(ctx context.Context, qualified string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	b.mu.RLock()
	if b.quiescing || b.closed {
		b.mu.RUnlock()
		return nil, ErrClosed
	}
	nc := b.natsConn
	if nc == nil {
		b.mu.RUnlock()
		return nil, ErrNotInitialized
	}
	b.mu.RUnlock()

	callCtx, finish, err := dependency.Begin(ctx, b.gate)
	if err != nil {
		return nil, err
	}

	ch := make(chan *nats.Msg, defaultSubQueueSize)
	sub, subErr := nc.ChanSubscribe(qualified, ch)
	if subErr == nil {
		subErr = nc.FlushWithContext(callCtx)
		if subErr != nil {
			// Roll back server-side subscription after failed flush; best-effort cleanup on error path.
			_ = sub.Unsubscribe()
		}
	}
	finish(subErr != nil && !errors.Is(subErr, context.Canceled))
	if subErr != nil {
		return nil, fmt.Errorf("pubsub nats subscribe: %w", subErr)
	}

	subCtx, cancel := context.WithCancel(context.Background())
	entry := &extSub{
		stopFn: func() {
			cancel()
			// Detach NATS subscription during unsubscribe or quiesce; subsequent calls are idempotent.
			_ = sub.Unsubscribe()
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
		for {
			select {
			case <-subCtx.Done():
				return
			case msg, ok := <-ch:
				if !ok || subCtx.Err() != nil {
					return
				}
				handler(subCtx, bytes.Clone(msg.Data))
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
