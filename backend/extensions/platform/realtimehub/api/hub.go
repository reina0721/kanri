// Package api exposes the neutral runtime room and connection hub contract
// provided by platform/realtimehub.
package api

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

const (
	// DefaultSendBufferSize bounds queued outbound frames per connection.
	DefaultSendBufferSize = 64
	// MaxFrameBytes bounds a single outbound frame payload (16 KiB).
	MaxFrameBytes = 16 * 1024
	// MaxConsecutiveDrops is the slow-consumer drop threshold before forced disconnect.
	MaxConsecutiveDrops = 32
	// DefaultMaxConnsPerAccount caps concurrent connections per authenticated account.
	DefaultMaxConnsPerAccount = 10
)

// Close reason codes reported by SessionHandle.CloseReason after Done closes.
const (
	CloseReasonNormal         = "closed"
	CloseReasonGoingAway      = "going_away"
	CloseReasonSlowConsumer   = "slow_consumer"
	CloseReasonSessionRevoked = "session_revoked"
)

var (
	ErrDraining           = errors.New("realtimehub: hub is draining")
	ErrTooManyConnections = errors.New("realtimehub: max connections per account exceeded")
	ErrFrameTooLarge      = errors.New("realtimehub: frame payload exceeds limit")
	ErrSessionNotFound    = errors.New("realtimehub: session not found")
)

// SessionHandle represents a registered client connection. Declared as an
// unnamed struct alias so downstream domains can bind narrow interfaces
// without importing platform/realtimehub/api.
type SessionHandle = struct {
	ID          string
	AccountID   string
	Send        <-chan realtime.Envelope
	Done        <-chan struct{}
	CloseReason func() string
	Close       func()
}

// ConnectionMeta carries optional surface/network context for live online presence inspection.
type ConnectionMeta = struct {
	Surface  string
	MaskedIP string
}

// OnlineAccountPresence summarizes live realtime connections for an authenticated account.
type OnlineAccountPresence = struct {
	AccountID      string
	Connections    int
	Surfaces       []string
	ConnectedAt    int64
	LastActivityAt int64
}

// Hub manages dynamic sharded rooms, per-account connection quotas,
// slow-consumer isolation, graceful draining, and optional cross-node fanout.
type Hub interface {
	Register(accountID string) (SessionHandle, error)
	Unregister(connID string)
	JoinRoom(ctx context.Context, connID, roomKey string) error
	LeaveRoom(ctx context.Context, connID, roomKey string)
	SendToConn(connID, event string, payload []byte) bool
	PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error
	PublishUser(ctx context.Context, accountID, event string, payload []byte) error
	RoomOnlineCount(roomKey string) int
	ActiveConnections() int
	Drain(ctx context.Context, grace time.Duration) error
}
