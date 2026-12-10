package bus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
)

// Listeners collects domain event listener contributions before serving starts.
type Listeners struct {
	mu    sync.RWMutex
	items []domainevents.Listener
	seen  map[string]struct{}
}

// NewListeners allocates an empty listener registry.
func NewListeners() *Listeners {
	return &Listeners{
		seen: make(map[string]struct{}),
	}
}

func (*Listeners) ListenerID(item domainevents.Listener) string {
	return item.ID
}

// AddListener validates and registers one passive domain event listener.
func (l *Listeners) AddListener(item domainevents.Listener) error {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		return errors.New("domainevents listener id is required")
	}
	if item.Handle == nil {
		return fmt.Errorf("domainevents listener %q handle function is required", id)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.seen[id]; exists {
		return fmt.Errorf("duplicate domainevents listener %q", id)
	}
	l.seen[id] = struct{}{}
	cleaned := make([]string, 0, len(item.EventTypes))
	for _, et := range item.EventTypes {
		et = strings.TrimSpace(et)
		if et != "" && !slices.Contains(cleaned, et) {
			cleaned = append(cleaned, et)
		}
	}
	l.items = append(l.items, domainevents.Listener{
		ID:         id,
		EventTypes: cleaned,
		Handle:     item.Handle,
	})
	return nil
}

func (l *Listeners) snapshot() []domainevents.Listener {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.items)
}

// Options configures a Bus instance.
type Options struct {
	Listeners *Listeners
	Clock     clock.Source
	Logger    *slog.Logger
}

// Bus fans out domain events to matching registered listeners with fault isolation.
type Bus struct {
	listeners *Listeners
	clock     clock.Source
	logger    *slog.Logger
}

// New constructs a Bus without spawning goroutines or performing I/O.
func New(opts Options) *Bus {
	return &Bus{
		listeners: opts.Listeners,
		clock:     opts.Clock,
		logger:    opts.Logger,
	}
}

// Publish dispatches evt to every registered listener matching evt.Type.
// Listener errors and panics are logged and isolated so one downstream failure
// never blocks sibling listeners or aborts the primary domain write.
func (b *Bus) Publish(ctx context.Context, evt domainevents.Event) error {
	if evt.Type == "" {
		return nil
	}
	if evt.ID == "" {
		if id, err := entropy.UUIDv7At(nil, clock.Now(b.clock)); err == nil {
			evt.ID = "evt_" + id
		}
	}
	if evt.OccurredAt == 0 {
		evt.OccurredAt = clock.Now(b.clock).UTC().UnixMilli()
	}

	listeners := b.listeners.snapshot()
	var matched []domainevents.Listener
	for _, listener := range listeners {
		if len(listener.EventTypes) > 0 && !slices.Contains(listener.EventTypes, evt.Type) {
			continue
		}
		matched = append(matched, listener)
	}
	if len(matched) == 1 {
		b.invokeSafe(ctx, matched[0], evt.Clone())
		return nil
	}
	if len(matched) > 1 {
		var wg sync.WaitGroup
		for _, listener := range matched {
			wg.Add(1)
			go func(l domainevents.Listener) {
				defer wg.Done()
				b.invokeSafe(ctx, l, evt.Clone())
			}(listener)
		}
		wg.Wait()
	}
	return nil
}

func (b *Bus) invokeSafe(ctx context.Context, listener domainevents.Listener, evt domainevents.Event) {
	defer func() {
		if r := recover(); r != nil && b.logger != nil {
			b.logger.ErrorContext(ctx, "domainevents listener panicked",
				slog.String("listener_id", listener.ID),
				slog.String("event_type", evt.Type),
				slog.Any("panic", r),
			)
		}
	}()
	if err := listener.Handle(ctx, evt); err != nil && b.logger != nil {
		b.logger.WarnContext(ctx, "domainevents listener failed",
			slog.String("listener_id", listener.ID),
			slog.String("event_type", evt.Type),
			slog.String("error", err.Error()),
		)
	}
}
