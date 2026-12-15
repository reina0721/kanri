// Package realtime defines vendor-neutral contracts for cross-replica message
// broadcasting, room/user live event publishing, and graceful stream draining.
package realtime

import (
	"context"
	"time"
)

// ChannelSessionRevoked is the cross-node pub/sub channel broadcasting session revocations
// so session caches, token hydrators, and realtime hubs stay coherent without cross-layer imports.
const ChannelSessionRevoked = "accounts:session-revoked"

// Envelope carries one realtime event frame routed to a room or user channel.
type Envelope struct {
	Channel   string `json:"channel"`
	Event     string `json:"event"`
	Payload   []byte `json:"payload"`
	Timestamp int64  `json:"timestamp"`
}

// Broker is the vendor-neutral cross-instance pub/sub contract ("realtime.broker@1").
// Single-node deployments use an in-process implementation; multi-replica clusters
// plug in an external message backplane without touching domain leaves.
type Broker interface {
	Publish(ctx context.Context, channel string, payload []byte) error
	Subscribe(ctx context.Context, channel string, handler func(ctx context.Context, payload []byte)) (unsubscribe func(), err error)
}

// Publisher is the narrow domain-facing push port ("realtime.publish@1").
type Publisher interface {
	PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error
	PublishUser(ctx context.Context, accountID, event string, payload []byte) error
}

// PublishRoom is a nil-safe helper for optional domain realtime hooks.
func PublishRoom(ctx context.Context, p Publisher, roomKey, event string, payload []byte) error {
	if p == nil || roomKey == "" || event == "" {
		return nil
	}
	return p.PublishRoom(ctx, roomKey, event, payload)
}

// PublishUser is a nil-safe helper for optional user-targeted realtime hooks.
func PublishUser(ctx context.Context, p Publisher, accountID, event string, payload []byte) error {
	if p == nil || accountID == "" || event == "" {
		return nil
	}
	return p.PublishUser(ctx, accountID, event, payload)
}

// DrainHook is contributed to "realtime.drain@1" so the streaming HTTP listener
// notifies all connected sessions to disconnect with jittered backoff before
// awaiting connection goroutine completion.
type DrainHook struct {
	ID    string
	Drain func(ctx context.Context, grace time.Duration) error
}

// DrainSink collects drain hooks for the streaming listener.
type DrainSink interface {
	AddDrainHook(DrainHook) error
}

// BrokerStats summarizes active channel/subscriber counts and publish/drop metrics.
type BrokerStats struct {
	Driver            string `json:"driver"`
	ActiveChannels    int64  `json:"activeChannels"`
	ActiveSubscribers int64  `json:"activeSubscribers"`
	PublishedTotal    int64  `json:"publishedTotal"`
	DeliveredTotal    int64  `json:"deliveredTotal"`
	DroppedTotal      int64  `json:"droppedTotal"`
	Supported         bool   `json:"supported"`
}

// StatsProvider is an optional interface implemented by pub/sub brokers to expose telemetry.
type StatsProvider interface {
	Stats(ctx context.Context) (BrokerStats, error)
}

// Router resolves the active pub/sub Broker bound to a given owner ("realtime.router@1").
type Router interface {
	For(ownerID string) Broker
}

// ChannelAuthorizer is contributed passively by domain leaves to slot
// "realtime.channel-authorizers@1" so the realtime gateway authorizes
// channel subscriptions (such as "space:<spaceId>" or "doc:<spaceId>:<nodeId>")
// without cross-leaf Go imports.
type ChannelAuthorizer struct {
	Prefix    string
	Authorize func(ctx context.Context, accountID, channel string, superAdmin bool) (bool, error)
}

// ChannelAuthorizerSink collects channel authorizers during assembly.
type ChannelAuthorizerSink interface {
	AddChannelAuthorizer(ChannelAuthorizer) error
}
