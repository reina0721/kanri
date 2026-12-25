// Package api exposes multimodal real-time CRDT collaboration room,
// authoritative archival, and active presence contracts ("collab.engine@1").
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound         = errors.New("target document not found")
	ErrForbidden        = errors.New("permission denied")
	ErrInvalidInput     = errors.New("invalid collaboration input")
	ErrLockConflict     = errors.New("file is exclusively locked by another user")
	ErrRetentionBlocked = errors.New("document is protected by retention or legal hold")
	ErrDisabled         = errors.New("collaborative editing is disabled")
	ErrRoomFull         = errors.New("collaborative room reached participant capacity")
	ErrInvalidTicket    = errors.New("invalid or expired collaborative session ticket")
	ErrApprovalRequired = errors.New("directory requires publish approval before modifying files")
	ErrVersionConflict  = errors.New("collaborative checkpoint version conflict")
	ErrStaleEpoch       = errors.New("stale space ACL epoch")
	ErrUnavailable      = errors.New("collaboration engine unavailable")
)

const (
	ModalityPage   = "page"
	ModalityCanvas = "canvas"
	ModalitySheet  = "sheet"
	ModalityCode   = "code"
)

// Actor identifies the authenticated caller for collaboration requests.
type Actor struct {
	AccountID    string
	SuperAdmin   bool
	Scopes       []string
	AllowedSpace map[string]struct{}
}

// ScopeAllowed reports whether the caller's token permits the requested scope.
// Interactive cookie sessions have an empty Scopes slice and are unrestricted.
func (a Actor) ScopeAllowed(scope string) bool {
	if len(a.Scopes) == 0 {
		return true
	}
	for _, s := range a.Scopes {
		if s == scope || s == "*" {
			return true
		}
	}
	return false
}

// Session describes a short-lived single-use ticket for joining a multimodal Yjs room.
type Session struct {
	SpaceID           string
	NodeID            string
	Modality          string
	Ticket            string
	ExpiresAt         int64
	Participants      int
	ReadOnly          bool
	OfflineCacheAllow bool
	BaseVersionNo     int64
	ACLEpoch          int64
	DocField          string
}

// PeerPresence summarizes an active participant inside a collaborative room.
type PeerPresence struct {
	AccountID   string `json:"accountId"`
	ReadOnly    bool   `json:"readOnly"`
	ConnectedAt int64  `json:"connectedAt"`
	LastSeenAt  int64  `json:"lastSeenAt"`
}

// ControlMessage represents a server-pushed JSON text control frame on the collab WS.
type ControlMessage struct {
	Type              string `json:"type"`
	ReadOnly          *bool  `json:"readOnly,omitempty"`
	Reason            string `json:"reason,omitempty"`
	ACLEpoch          int64  `json:"aclEpoch,omitempty"`
	VersionNo         int64  `json:"versionNo,omitempty"`
	RevisionNo        int64  `json:"revisionNo,omitempty"`
	Modality          string `json:"modality,omitempty"`
	OfflineCacheAllow *bool  `json:"offlineCacheAllow,omitempty"`
}

// WireFrame is one outbound WebSocket frame (binary Yjs frame or JSON control message).
type WireFrame struct {
	Binary  []byte
	Control *ControlMessage
	Close   int // non-zero WebSocket close code (e.g. 4403 on ACL revocation)
	Reason  string
}

// Peer represents one admitted WebSocket participant inside an authoritative CRDT room.
type Peer interface {
	SpaceID() string
	NodeID() string
	AccountID() string
	Modality() string
	CanWrite() bool
	ACLEpoch() int64
	InitialSyncFrames() ([][]byte, error)
	Frames() <-chan WireFrame
	HandleBinary(ctx context.Context, frame []byte)
	HandleSpotlight(ctx context.Context, payload []byte)
	Leave()
}

// ArchiveResult summarizes one authoritative CRDT version committed into spaces.
type ArchiveResult struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
	Modality   string
}

// Engine is the primary contract ("collab.engine@1") provided by domains/collab/engine.
type Engine interface {
	CreateSession(ctx context.Context, spaceID, nodeID, requestedModality string, actor Actor) (Session, error)
	JoinRoom(ctx context.Context, spaceID, nodeID, ticket string) (Peer, error)
	ArchiveMilestone(ctx context.Context, spaceID, nodeID, changeNote string, actor Actor) (ArchiveResult, error)
	ListRoomPresence(ctx context.Context, spaceID, nodeID string, actor Actor) ([]PeerPresence, error)
	CheckpointDirtyDocs(ctx context.Context) (int, error)
	AllowedOrigins(ctx context.Context) []string
	HeartbeatSeconds(ctx context.Context) int
	MaxFrameBytes(ctx context.Context) int64
}

// Coordinator exposes narrow cross-leaf coordination ("collab.coordinator@1")
// for external writers (e.g. desktop sync, tasks checkbox sync) without cross-leaf imports.
type Coordinator interface {
	NotifyExternalVersion(ctx context.Context, spaceID, nodeID string, versionNo int64, blobHash string) error
	UpdateTaskCheckbox(ctx context.Context, spaceID, nodeID, blockRef string, checked bool, actorAccountID string) (bool, error)
}
