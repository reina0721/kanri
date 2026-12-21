package bus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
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
	Listeners     *Listeners
	Handle        datastore.Handle
	Broker        realtime.Broker
	Observer      telemetry.Observer
	Clock         clock.Source
	Logger        *slog.Logger
	ProfileScope  string
	LeaseDuration time.Duration
}

// Bus fans out domain events to matching registered listeners with fault isolation
// and optional transactional outbox durability when backed by a datastore handle.
type Bus struct {
	listeners     *Listeners
	handle        datastore.Handle
	broker        realtime.Broker
	observer      telemetry.Observer
	clock         clock.Source
	logger        *slog.Logger
	profileScope  string
	leaseDuration time.Duration

	providers atomic.Pointer[SettingsProviders]
	wakeCh    chan struct{}

	relayMu       sync.Mutex
	relayStarted  bool
	relayStopping bool
	relayCancel   context.CancelFunc
	unsubWake     func()
	relayDone     chan struct{}
	relayRunning  atomic.Bool
}

// New constructs a Bus without spawning goroutines or performing I/O.
func New(opts Options) *Bus {
	lease := opts.LeaseDuration
	if lease <= 0 {
		lease = defaultOutboxLease
	}
	return &Bus{
		listeners:     opts.Listeners,
		handle:        opts.Handle,
		broker:        opts.Broker,
		observer:      opts.Observer,
		clock:         opts.Clock,
		logger:        opts.Logger,
		profileScope:  strings.TrimSpace(opts.ProfileScope),
		leaseDuration: lease,
		wakeCh:        make(chan struct{}, 1),
	}
}

// Publish dispatches evt to every registered listener matching evt.Type.
// When backed by a datastore handle with outbox enabled, events persist durably
// (atomically inside active co-located transactions) and relay asynchronously.
// When no datastore handle is configured or outbox is disabled, events dispatch synchronously.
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

	if b.handle != nil {
		cfg := b.effectiveSettings(ctx)
		if cfg.Enabled {
			if err := b.persistOutbox(ctx, evt, cfg); err == nil {
				return nil
			} else if b.logger != nil {
				b.logger.WarnContext(ctx, "domainevents outbox persist failed; falling back to inline dispatch",
					slog.String("event_type", evt.Type),
					slog.String("error", err.Error()),
				)
			}
		}
	}

	b.dispatchInline(ctx, evt)
	return nil
}

func (b *Bus) dispatchInline(ctx context.Context, evt domainevents.Event) {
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
		return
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
}

func (b *Bus) invokeSafe(ctx context.Context, listener domainevents.Listener, evt domainevents.Event) {
	_ = b.invokeWithError(ctx, listener, evt) // inline dispatch isolates listener failure by logging inside invokeWithError
}

func (b *Bus) invokeWithError(ctx context.Context, listener domainevents.Listener, evt domainevents.Event) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("panic: %v", r)
			if b.logger != nil {
				b.logger.ErrorContext(ctx, "domainevents listener panicked",
					slog.String("listener_id", listener.ID),
					slog.String("event_type", evt.Type),
					slog.Any("panic", r),
				)
			}
		}
	}()
	if err := listener.Handle(ctx, evt); err != nil {
		if b.logger != nil {
			b.logger.WarnContext(ctx, "domainevents listener failed",
				slog.String("listener_id", listener.ID),
				slog.String("event_type", evt.Type),
				slog.String("error", err.Error()),
			)
		}
		return err
	}
	return nil
}
