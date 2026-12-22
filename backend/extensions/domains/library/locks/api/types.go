// Package api exposes file checkout locks and real-time collaborative editing
// session contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound         = errors.New("lock or target document not found")
	ErrForbidden        = errors.New("permission denied")
	ErrInvalidInput     = errors.New("invalid lock or collab input")
	ErrLockConflict     = errors.New("file is locked by another user")
	ErrDisabled         = errors.New("locking or collaborative editing is disabled")
	ErrRoomFull         = errors.New("collaborative room reached participant capacity")
	ErrInvalidTicket    = errors.New("invalid or expired collaborative session ticket")
	ErrApprovalRequired = errors.New("directory requires publish approval before modifying files")
	ErrUnavailable      = errors.New("locks or collaboration service unavailable")
)

const (
	LockKindExclusive = "exclusive"
	LockKindAdvisory  = "advisory"
)

// LockCheckResult is an unnamed struct alias matching spaces.LockCheckResult.
type LockCheckResult = struct {
	Allowed       bool
	LockedBy      string
	LockKind      string
	LockExpiresAt int64
}

// Checker is the zero-cycle write-enforcement contract ("locks.checker@1").
type Checker interface {
	CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (LockCheckResult, error)
}

// BatchChecker is an optional extension on Checker for single-lookup batch write validation.
type BatchChecker interface {
	CheckWriteAllowedBatch(ctx context.Context, spaceID string, nodeIDs []string, accountID string) (map[string]LockCheckResult, error)
}

// LockLease is an unnamed struct alias returned across leaves by locks.coordinator@1.
type LockLease = struct {
	SpaceID   string
	NodeID    string
	HolderID  string
	Kind      string
	ExpiresAt int64
}

// Coordinator exposes primitive-typed lock acquire/renew/release ("locks.coordinator@1")
// for sibling domain leaves without cross-leaf Go imports.
type Coordinator interface {
	AcquireNodeLock(ctx context.Context, spaceID, nodeID, kind, reason string, ttlMinutes int, accountID string, superAdmin bool) (LockLease, error)
	RenewNodeLock(ctx context.Context, spaceID, nodeID string, ttlMinutes int, accountID string, superAdmin bool) (LockLease, error)
	ReleaseNodeLock(ctx context.Context, spaceID, nodeID string, force bool, accountID string, superAdmin bool) error
}

// Actor identifies the authenticated caller for lock & collab mutations.
type Actor struct {
	AccountID  string
	SuperAdmin bool
}

// NodeLock represents an active file checkout lock.
type NodeLock struct {
	SpaceID    string
	SpaceName  string
	NodeID     string
	NodeName   string
	HolderID   string
	Kind       string
	Reason     string
	AcquiredAt int64
	RenewedAt  int64
	ExpiresAt  int64
}

// AdminListLocksFilter filters cross-space active lock governance listings.
type AdminListLocksFilter struct {
	SpaceID   string
	HolderID  string
	Kind      string
	Page      int
	PageSize  int
	SortBy    string
	SortOrder string
}

// AcquireLockInput requests a new or refreshed checkout lock.
type AcquireLockInput struct {
	SpaceID    string
	NodeID     string
	Kind       string
	Reason     string
	TTLMinutes int
	Actor      Actor
}

// CollabSession describes a short-lived single-use ticket for joining a Yjs room.
type CollabSession struct {
	SpaceID      string
	NodeID       string
	Ticket       string
	ExpiresAt    int64
	Participants int
	ReadOnly     bool
}

// CollabPeer is one admitted participant in a Yjs room. Replay precedes live
// updates. Leaving or draining the room closes Updates.
type CollabPeer interface {
	History(ctx context.Context) ([][]byte, error)
	Updates() <-chan []byte
	ApplyFrame(ctx context.Context, data []byte)
	SaveSnapshot(ctx context.Context, text string)
	Leave()
}

// ArchiveResult summarizes one archived version committed into kb_node_versions.
type ArchiveResult struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

// Store is the domain contract ("locks.store@2") for locks and Yjs collaboration.
type Store interface {
	ListSpaceLocks(ctx context.Context, spaceID string, actor Actor) ([]NodeLock, error)
	AdminListLocks(ctx context.Context, filter AdminListLocksFilter) ([]NodeLock, int64, error)
	AdminForceUnlock(ctx context.Context, spaceID, nodeID, reason string, actor Actor) error
	GetNodeLock(ctx context.Context, spaceID, nodeID string, actor Actor) (*NodeLock, error)
	AcquireLock(ctx context.Context, in AcquireLockInput) (NodeLock, error)
	RenewLock(ctx context.Context, spaceID, nodeID string, ttlMinutes int, actor Actor) (NodeLock, error)
	ReleaseLock(ctx context.Context, spaceID, nodeID string, force bool, actor Actor) error
	CreateCollabSession(ctx context.Context, spaceID, nodeID string, actor Actor) (CollabSession, error)
	ArchiveCollabSnapshot(ctx context.Context, spaceID, nodeID, contentText, changeNote string, actor Actor) (ArchiveResult, error)
	ArchiveDirtyCollabDocs(ctx context.Context) (int, error)
	AllowedOrigins(ctx context.Context) []string
	JoinCollabRoom(ctx context.Context, spaceID, nodeID, ticket string) (CollabPeer, error)
}
