// Package bus delivers bounded, typed, instance-local notifications.
package bus

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

var ErrFull = errors.New("subscription queue is full")
var ErrStopped = errors.New("topic is not accepting deliveries")

type Outcome struct{ Subscriber, Result string }
type Receipt struct{ Deliveries []Outcome }
type Offer[T any] interface {
	Publish(context.Context, T) (Receipt, error)
}
type Consumer[T any] func(context.Context, T) error
type Options struct {
	Owner, ID              string
	Capacity, Workers      int
	WaitForSpace, Critical bool
	Ordered                bool
}
type Subscriptions[T any] interface {
	Subscribe(Options, Consumer[T]) error
}
type Status struct {
	Owner, ID, Health                                              string
	Accepted, Processed, Failed, Full, Abandoned, Active, Rejected uint64
}
type envelope[T any] struct {
	value     T
	operation operation.Info
}
type subscription[T any] struct {
	options Options
	consume Consumer[T]
	queue   chan envelope[T]
	space   chan struct{}
	status  Status
}
type Topic[T any] struct {
	mu                      sync.Mutex
	name                    string
	version                 uint16
	clone                   func(T) T
	state                   string
	subs                    []*subscription[T]
	run                     context.Context
	cancel                  context.CancelFunc
	stopOffers, done, fault chan struct{}
	senders, workers        sync.WaitGroup
	publishing              int
	failure, drainError     error
}

// NewTopic requires a copier for payloads that can contain shared mutable data. The copier
// runs once per delivery so neither the publisher nor another subscriber owns that copy.
func NewTopic[T any](name string, version uint16, clone func(T) T) (*Topic[T], error) {
	if strings.TrimSpace(name) == "" || version == 0 {
		return nil, errors.New("bus: invalid topic name or version")
	}
	if clone == nil && !valueType(reflect.TypeFor[T]()) {
		return nil, fmt.Errorf("bus: %s@%d requires a payload copier", name, version)
	}
	return &Topic[T]{name: name, version: version, clone: clone, state: "binding", done: make(chan struct{}), stopOffers: make(chan struct{}), fault: make(chan struct{})}, nil
}

func valueType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Array:
		return valueType(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if !valueType(t.Field(i).Type) {
				return false
			}
		}
		return true
	case reflect.Map, reflect.Slice, reflect.Interface, reflect.Pointer, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return false
	default:
		return true
	}
}

func (t *Topic[T]) Subscribe(o Options, fn Consumer[T]) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != "binding" {
		return fmt.Errorf("bus: %s subscriptions sealed", t.name)
	}
	if strings.TrimSpace(o.Owner) == "" || strings.TrimSpace(o.ID) == "" || o.Capacity < 1 || o.Workers < 1 || fn == nil || o.Ordered && o.Workers != 1 {
		return fmt.Errorf("bus: %s invalid subscription %s/%s", t.name, o.Owner, o.ID)
	}
	for _, s := range t.subs {
		if s.options.Owner == o.Owner && s.options.ID == o.ID {
			return fmt.Errorf("bus: %s duplicate subscription %s/%s", t.name, o.Owner, o.ID)
		}
	}
	t.subs = append(t.subs, &subscription[T]{
		options: o,
		consume: fn,
		queue:   make(chan envelope[T], o.Capacity),
		status:  Status{Owner: o.Owner, ID: o.ID, Health: "ready"},
	})
	return nil
}

// Start takes an instance-level context, never a publishing request or transaction.
func (t *Topic[T]) Start(root context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != "binding" {
		return fmt.Errorf("bus: %s cannot start in %s", t.name, t.state)
	}
	if err := context.Cause(root); err != nil {
		return err
	}
	t.run, t.cancel = context.WithCancel(root)
	slices.SortFunc(t.subs, func(a, b *subscription[T]) int {
		return cmp.Or(cmp.Compare(a.options.Owner, b.options.Owner), cmp.Compare(a.options.ID, b.options.ID))
	})
	t.state = "running"
	for _, s := range t.subs {
		for range s.options.Workers {
			t.workers.Add(1)
			go t.work(s)
		}
	}
	return nil
}

func (t *Topic[T]) Stats() []Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Status, 0, len(t.subs))
	for _, s := range t.subs {
		out = append(out, s.status)
	}
	return out
}

// Wait reports a critical delivery/consumer failure; optional failures are available in Stats.
func (t *Topic[T]) Wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
	case <-t.done:
	case <-t.fault:
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failure
}

func (t *Topic[T]) failedLocked(s *subscription[T], problem error) {
	s.status.Health = "degraded"
	if s.options.Critical && t.failure == nil {
		t.failure = fmt.Errorf("bus: %s@%d %s/%s: %w", t.name, t.version, s.options.Owner, s.options.ID, problem)
		close(t.fault)
	}
}
