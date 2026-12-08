// Package api declares the public, transport-neutral engine contract for domains.gateway.
package api

import (
	"context"
	"time"
)

// TicketGrant represents a short-lived single-use realtime authentication ticket.
type TicketGrant struct {
	Ticket    string
	ExpiresAt int64
	Channels  []string
}

// TicketIdentity holds the authenticated identity bound to a redeemed ticket.
type TicketIdentity struct {
	AccountID  string
	UID        int64
	SuperAdmin bool
	Channels   []string
	ExpiresAt  time.Time
}

// Frame is one realtime event delivered over WebSocket or SSE.
type Frame struct {
	Channel   string
	Event     string
	Payload   []byte
	Timestamp int64
}

// Session represents one live WebSocket or SSE connection tracked by the gateway engine.
type Session interface {
	ID() string
	AccountID() string
	UID() int64
	Channels() []string
	Send() <-chan Frame
	DrainSignal() <-chan struct{}
	Subscribe(ctx context.Context, channel string) error
	Unsubscribe(channel string)
	Close()
}

// Engine is the shared gateway runtime provided as "gateway.engine@1".
type Engine interface {
	IssueTicket(ctx context.Context, accountID string, uid int64, requestedChannels []string) (TicketGrant, error)
	IssueTicketWithRole(ctx context.Context, accountID string, uid int64, superAdmin bool, requestedChannels []string) (TicketGrant, error)
	RedeemTicket(ctx context.Context, token string) (TicketIdentity, bool)
	ValidateChannel(channel, accountID string) error
	AuthorizeChannel(ctx context.Context, channel, accountID string, superAdmin bool) error
	AllowedOrigins(ctx context.Context) []string
	HeartbeatInterval(ctx context.Context) time.Duration
	IsDraining() bool
	OpenSession(ctx context.Context, accountID string, uid int64, channels []string) (Session, error)
	OpenSessionWithRole(ctx context.Context, accountID string, uid int64, superAdmin bool, channels []string) (Session, error)
	PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error
	PublishUser(ctx context.Context, accountID, event string, payload []byte) error
	RoomOnlineCount(roomKey string) int
	Drain(ctx context.Context, grace time.Duration) error
}
