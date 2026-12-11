package broker

import (
	"bytes"
	"context"
	"sync"
)

type memSub struct {
	ctx    context.Context
	cancel context.CancelFunc
	ch     chan []byte
}

func (b *Broker) publishMemory(qualified string, payload []byte) error {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.quiescing || b.closed {
		return ErrClosed
	}
	b.publishedTotal.Add(1)
	subs := b.memSubs[qualified]
	if len(subs) == 0 {
		return nil
	}
	for _, sub := range subs {
		msg := bytes.Clone(payload)
		select {
		case sub.ch <- msg:
			b.deliveredTotal.Add(1)
		default:
			b.droppedTotal.Add(1)
			// Slow subscriber queue is full; drop frame rather than stalling fanout.
		}
	}
	return nil
}

func (b *Broker) subscribeMemory(qualified string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	b.mu.Lock()
	if b.quiescing || b.closed {
		b.mu.Unlock()
		return nil, ErrClosed
	}
	subCtx, cancel := context.WithCancel(context.Background())
	sub := &memSub{
		ctx:    subCtx,
		cancel: cancel,
		ch:     make(chan []byte, defaultSubQueueSize),
	}
	b.nextID++
	id := b.nextID
	if b.memSubs[qualified] == nil {
		b.memSubs[qualified] = make(map[uint64]*memSub)
	}
	b.memSubs[qualified][id] = sub
	b.wg.Add(1)
	b.mu.Unlock()

	go func() {
		defer b.wg.Done()
		for {
			select {
			case <-sub.ctx.Done():
				return
			case msg, ok := <-sub.ch:
				if !ok || sub.ctx.Err() != nil {
					return
				}
				handler(sub.ctx, msg)
			}
		}
	}()

	var unsubOnce sync.Once
	unsubscribe := func() {
		unsubOnce.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			subs := b.memSubs[qualified]
			if existing, ok := subs[id]; ok {
				delete(subs, id)
				if len(subs) == 0 {
					delete(b.memSubs, qualified)
				}
				existing.cancel()
				close(existing.ch)
			}
		})
	}
	return unsubscribe, nil
}
