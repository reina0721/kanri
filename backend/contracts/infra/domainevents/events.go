// Package domainevents defines vendor-neutral cross-domain event contracts and
// passive listener contribution slots so downstream extensions (full-text search,
// webhooks, preview pre-warming, notifications) react to domain mutations with
// zero cross-leaf Go imports.
package domainevents

import (
	"context"
	"maps"
)

// Event describes one immutable business fact emitted by a domain leaf after
// its primary state transition succeeds.
type Event struct {
	ID             string
	Type           string
	SpaceID        string
	NodeID         string
	ActorAccountID string
	OccurredAt     int64
	Payload        map[string]any
}

// Clone returns a shallow copy of e with a cloned Payload map so listeners
// cannot mutate shared payload state concurrently.
func (e Event) Clone() Event {
	out := e
	if e.Payload != nil {
		out.Payload = maps.Clone(e.Payload)
	}
	return out
}

// Listener is contributed passively by domain leaves to slot "domainevents.listeners@1".
// When EventTypes is empty, the listener receives all published domain events.
type Listener struct {
	ID         string
	EventTypes []string
	Handle     func(ctx context.Context, evt Event) error
}

// ListenerSink collects domain event listeners during assembly.
type ListenerSink interface {
	AddListener(Listener) error
}

// Dispatcher publishes domain events to registered listeners ("domainevents.dispatcher@1").
type Dispatcher interface {
	Publish(ctx context.Context, evt Event) error
}

// OutboxSettings holds dynamically configurable durable outbox relay parameters.
type OutboxSettings struct {
	Enabled           bool `json:"enabled"`
	PollIntervalMs    int  `json:"pollIntervalMs"`
	BatchSize         int  `json:"batchSize"`
	MaxAttempts       int  `json:"maxAttempts"`
	RetentionDays     int  `json:"retentionDays"`
	DeadLetterMaxKeep int  `json:"deadLetterMaxKeep"`
}

// DefaultOutboxSettings returns balanced defaults for the transactional outbox relay.
func DefaultOutboxSettings() OutboxSettings {
	return OutboxSettings{
		Enabled:           true,
		PollIntervalMs:    1000,
		BatchSize:         64,
		MaxAttempts:       8,
		RetentionDays:     7,
		DeadLetterMaxKeep: 5000,
	}
}

// SettingsProvider supplies console-managed outbox settings to platform.domainevents
// through passive slot "domainevents.settings-provider@1".
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (OutboxSettings, bool, error)
}

// SettingsProviderSink collects passive outbox settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}

// Publish is a nil-safe helper for optional domain event emission hooks.
func Publish(ctx context.Context, d Dispatcher, evt Event) error {
	if d == nil || evt.Type == "" {
		return nil
	}
	return d.Publish(ctx, evt)
}
