package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/config"
)

const (
	OwnerID          = "domains.locks"
	colLocks         = "kb_node_locks"
	colCollabDocs    = "kb_collab_docs"
	colCollabUpdates = "kb_collab_updates"

	yjsMsgSync      = 0
	yjsMsgAwareness = 1
	yjsSyncStep1    = 0
	yjsSyncStep2    = 1
	yjsSyncUpdate   = 2
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
}

type CommitFileInput = struct {
	SpaceID        string
	NodeID         string
	ParentID       string
	Name           string
	BaseVersionNo  int64
	BlobHash       string
	MIMEType       string
	ChangeNote     string
	Source         string
	ActorAccountID string
	Now            int64
}

type CommitFileResult = struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

type VersionWriter interface {
	CommitFileVersion(ctx context.Context, in CommitFileInput) (CommitFileResult, error)
}

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
}

type lockDoc struct {
	SpaceID    string `ds:"spaceId"`
	NodeID     string `ds:"nodeId"`
	HolderID   string `ds:"holderId"`
	Kind       string `ds:"kind"`
	Reason     string `ds:"reason,omitempty"`
	AcquiredAt int64  `ds:"acquiredAt"`
	RenewedAt  int64  `ds:"renewedAt"`
	ExpiresAt  int64  `ds:"expiresAt"`
}

type collabDocRecord struct {
	SpaceID        string `ds:"spaceId"`
	NodeID         string `ds:"nodeId"`
	LastSeq        int64  `ds:"lastSeq"`
	SnapshotText   string `ds:"snapshotText,omitempty"`
	LastArchivedAt int64  `ds:"lastArchivedAt,omitempty"`
	UpdatedAt      int64  `ds:"updatedAt"`
}

type collabUpdateRecord struct {
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	Seq       int64  `ds:"seq"`
	ActorID   string `ds:"actorId"`
	PayloadB64 string `ds:"payloadB64"`
	CreatedAt int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colLocks, colCollabDocs, colCollabUpdates},
		Order:       50,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colLocks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_lock_space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "idx_lock_expires", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
		{
			Collection: colCollabDocs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_doc_space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
			},
		},
		{
			Collection: colCollabUpdates,
			Indexes: []datastore.IndexSpec{
				{Name: "idx_collab_updates_space_node_seq", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "seq"}}},
			},
		},
	}
}

// CheckerStore implements the zero-cycle locks.checker@1 capability using only datastore.
type CheckerStore struct {
	handle datastore.Handle
	clock  clock.Source
}

func NewChecker(handle datastore.Handle, clk clock.Source) *CheckerStore {
	return &CheckerStore{handle: handle, clock: clk}
}

func (c *CheckerStore) CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (api.LockCheckResult, error) {
	if c == nil || c.handle == nil {
		return api.LockCheckResult{Allowed: true}, nil
	}
	st, err := c.handle.Store()
	if err != nil {
		return api.LockCheckResult{Allowed: true}, nil
	}
	var doc lockDoc
	found, err := st.Collection(colLocks).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return api.LockCheckResult{Allowed: true}, nil
	}
	now := clock.Now(c.clock).UnixMilli()
	if doc.ExpiresAt <= now {
		// Expired lock no longer blocks writers.
		return api.LockCheckResult{Allowed: true}, nil
	}
	if doc.Kind == api.LockKindExclusive && doc.HolderID != accountID {
		return api.LockCheckResult{
			Allowed:       false,
			LockedBy:      doc.HolderID,
			LockKind:      doc.Kind,
			LockExpiresAt: doc.ExpiresAt,
		}, nil
	}
	return api.LockCheckResult{
		Allowed:       true,
		LockedBy:      doc.HolderID,
		LockKind:      doc.Kind,
		LockExpiresAt: doc.ExpiresAt,
	}, nil
}

type collabTicket struct {
	SpaceID   string
	NodeID    string
	AccountID string
	ReadOnly  bool
	ExpiresAt int64
}

type collabPeer struct {
	id        string
	accountID string
	readOnly  bool
	send      chan []byte
}

type collabRoom struct {
	key         string
	spaceID     string
	nodeID      string
	mu          sync.Mutex
	peers       map[string]*collabPeer
	unsubscribe func()
}

type brokerEnvelope struct {
	SenderID string `json:"senderId"`
	DataB64  string `json:"dataB64"`
}

type Deps struct {
	Handle        datastore.Handle
	ACL           ACLEvaluator
	Metadata      MetadataReader
	VersionWriter VersionWriter
	Blobs         BlobStore
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

type Store struct {
	handle        datastore.Handle
	acl           ACLEvaluator
	metadata      MetadataReader
	versionWriter VersionWriter
	blobs         BlobStore
	broker        realtime.Broker
	realtime      realtime.Publisher
	events        domainevents.Dispatcher
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
	instanceID    string

	ticketMu sync.Mutex
	tickets  map[string]collabTicket

	roomMu sync.Mutex
	rooms  map[string]*collabRoom
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		acl:           d.ACL,
		metadata:      d.Metadata,
		versionWriter: d.VersionWriter,
		blobs:         d.Blobs,
		broker:        d.Broker,
		realtime:      d.Realtime,
		events:        d.Events,
		runtimeCfg:    d.RuntimeCfg,
		clock:         d.Clock,
		instanceID:    randomHex(8),
		tickets:       make(map[string]collabTicket),
		rooms:         make(map[string]*collabRoom),
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) requireCap(ctx context.Context, spaceID, nodeID string, actor api.Actor, capName string) (NodeDetail, error) {
	if actor.SuperAdmin {
		if nodeID != "" && s.metadata != nil {
			node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
			if err == nil && node.Exists {
				return node, nil
			}
			return NodeDetail{}, api.ErrNotFound
		}
		return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID}, nil
	}
	if s.acl == nil {
		return NodeDetail{}, api.ErrForbidden
	}
	var node NodeDetail
	if nodeID != "" && s.metadata != nil {
		var err error
		node, err = s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
		if err != nil || !node.Exists {
			return NodeDetail{}, api.ErrNotFound
		}
	}
	dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: node.AncestorIDs,
		AccountID:   actor.AccountID,
		SuperAdmin:  false,
	})
	if err != nil || !slices.Contains(dec.Capabilities, capName) {
		return NodeDetail{}, api.ErrForbidden
	}
	return node, nil
}

func (s *Store) ListSpaceLocks(ctx context.Context, spaceID string, actor api.Actor) ([]api.NodeLock, error) {
	if _, err := s.requireCap(ctx, spaceID, "", actor, "browse"); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	cur, err := st.Collection(colLocks).Find(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Gt("expiresAt", now)),
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release datastore cursor after enumerating active space locks.
		_ = cur.Close(ctx)
	}()
	out := make([]api.NodeLock, 0)
	for cur.Next(ctx) {
		var doc lockDoc
		if err := cur.Decode(&doc); err != nil {
			continue
		}
		out = append(out, toNodeLock(doc))
	}
	return out, cur.Err()
}

func (s *Store) GetNodeLock(ctx context.Context, spaceID, nodeID string, actor api.Actor) (*api.NodeLock, error) {
	if _, err := s.requireCap(ctx, spaceID, nodeID, actor, "browse"); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	var doc lockDoc
	found, err := st.Collection(colLocks).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if !found || doc.ExpiresAt <= clock.Now(s.clock).UnixMilli() {
		return nil, nil
	}
	l := toNodeLock(doc)
	return &l, nil
}

func (s *Store) AcquireLock(ctx context.Context, in api.AcquireLockInput) (api.NodeLock, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.LocksEnabled {
		return api.NodeLock{}, api.ErrDisabled
	}
	if _, err := s.requireCap(ctx, in.SpaceID, in.NodeID, in.Actor, "edit"); err != nil {
		return api.NodeLock{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = api.LockKindExclusive
	}
	if kind != api.LockKindExclusive && kind != api.LockKindAdvisory {
		return api.NodeLock{}, api.ErrInvalidInput
	}
	ttl := in.TTLMinutes
	if ttl <= 0 {
		ttl = cfg.DefaultLockTTLMinutes
	}
	if ttl > cfg.MaxLockTTLMinutes {
		ttl = cfg.MaxLockTTLMinutes
	}
	st, err := s.ds()
	if err != nil {
		return api.NodeLock{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	expiresAt := now + int64(ttl)*int64(time.Minute/time.Millisecond)

	var existing lockDoc
	found, err := st.Collection(colLocks).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID)),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.NodeLock{}, err
	}
	if found && existing.ExpiresAt > now && existing.HolderID != in.Actor.AccountID {
		return api.NodeLock{}, api.ErrLockConflict
	}

	acquiredAt := now
	if found && existing.HolderID == in.Actor.AccountID && existing.ExpiresAt > now {
		acquiredAt = existing.AcquiredAt
	}
	doc := lockDoc{
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		HolderID:   in.Actor.AccountID,
		Kind:       kind,
		Reason:     strings.TrimSpace(in.Reason),
		AcquiredAt: acquiredAt,
		RenewedAt:  now,
		ExpiresAt:  expiresAt,
	}
	_, err = st.Collection(colLocks).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID)),
		datastore.NewUpdate().
			Set("spaceId", doc.SpaceID).
			Set("nodeId", doc.NodeID).
			Set("holderId", doc.HolderID).
			Set("kind", doc.Kind).
			Set("reason", doc.Reason).
			Set("acquiredAt", doc.AcquiredAt).
			Set("renewedAt", doc.RenewedAt).
			Set("expiresAt", doc.ExpiresAt),
		datastore.WithUpsert(true),
	)
	if err != nil {
		return api.NodeLock{}, err
	}
	s.notifyLockEvent(ctx, "node.locked", doc, in.Actor.AccountID)
	return toNodeLock(doc), nil
}

func (s *Store) RenewLock(ctx context.Context, spaceID, nodeID string, ttlMinutes int, actor api.Actor) (api.NodeLock, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.LocksEnabled {
		return api.NodeLock{}, api.ErrDisabled
	}
	st, err := s.ds()
	if err != nil {
		return api.NodeLock{}, err
	}
	var existing lockDoc
	found, err := st.Collection(colLocks).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.NodeLock{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	if !found || existing.ExpiresAt <= now {
		return api.NodeLock{}, api.ErrNotFound
	}
	if existing.HolderID != actor.AccountID && !actor.SuperAdmin {
		return api.NodeLock{}, api.ErrLockConflict
	}
	ttl := ttlMinutes
	if ttl <= 0 {
		ttl = cfg.DefaultLockTTLMinutes
	}
	if ttl > cfg.MaxLockTTLMinutes {
		ttl = cfg.MaxLockTTLMinutes
	}
	existing.RenewedAt = now
	existing.ExpiresAt = now + int64(ttl)*int64(time.Minute/time.Millisecond)
	_, err = st.Collection(colLocks).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.NewUpdate().
			Set("renewedAt", existing.RenewedAt).
			Set("expiresAt", existing.ExpiresAt),
	)
	if err != nil {
		return api.NodeLock{}, err
	}
	return toNodeLock(existing), nil
}

func (s *Store) ReleaseLock(ctx context.Context, spaceID, nodeID string, force bool, actor api.Actor) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	var existing lockDoc
	found, err := st.Collection(colLocks).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if existing.HolderID != actor.AccountID && !actor.SuperAdmin {
		if !force {
			return api.ErrLockConflict
		}
		if _, err := s.requireCap(ctx, spaceID, nodeID, actor, "manage_acl"); err != nil {
			return api.ErrForbidden
		}
	}
	_, err = st.Collection(colLocks).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
	)
	if err != nil {
		return err
	}
	s.notifyLockEvent(ctx, "node.unlocked", existing, actor.AccountID)
	return nil
}

func (s *Store) CreateCollabSession(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.CollabSession, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.CollabEnabled {
		return api.CollabSession{}, api.ErrDisabled
	}
	// Caller must have edit (writable) or preview (read-only) access.
	readOnly := false
	if _, err := s.requireCap(ctx, spaceID, nodeID, actor, "edit"); err != nil {
		if _, pErr := s.requireCap(ctx, spaceID, nodeID, actor, "preview"); pErr != nil {
			return api.CollabSession{}, api.ErrForbidden
		}
		readOnly = true
	}
	// If writable, respect exclusive locks held by another user.
	if !readOnly {
		chk, _ := NewChecker(s.handle, s.clock).CheckWriteAllowed(ctx, spaceID, nodeID, actor.AccountID)
		if !chk.Allowed {
			return api.CollabSession{}, api.ErrLockConflict
		}
	}
	key := roomKey(spaceID, nodeID)
	participants := s.roomParticipantCount(key)
	if participants >= cfg.MaxRoomParticipants {
		return api.CollabSession{}, api.ErrRoomFull
	}

	now := clock.Now(s.clock).UnixMilli()
	exp := now + int64(2*time.Minute/time.Millisecond)
	tok := randomHex(24)

	s.ticketMu.Lock()
	for k, v := range s.tickets {
		if v.ExpiresAt <= now {
			delete(s.tickets, k)
		}
	}
	s.tickets[tok] = collabTicket{
		SpaceID:   spaceID,
		NodeID:    nodeID,
		AccountID: actor.AccountID,
		ReadOnly:  readOnly,
		ExpiresAt: exp,
	}
	s.ticketMu.Unlock()

	return api.CollabSession{
		SpaceID:      spaceID,
		NodeID:       nodeID,
		Ticket:       tok,
		ExpiresAt:    exp,
		Participants: participants,
		ReadOnly:     readOnly,
	}, nil
}

func (s *Store) ArchiveCollabSnapshot(ctx context.Context, spaceID, nodeID, contentText, changeNote string, actor api.Actor) (api.ArchiveResult, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.CollabEnabled {
		return api.ArchiveResult{}, api.ErrDisabled
	}
	node, err := s.requireCap(ctx, spaceID, nodeID, actor, "edit")
	if err != nil {
		return api.ArchiveResult{}, err
	}
	if s.blobs == nil || s.versionWriter == nil {
		return api.ArchiveResult{}, api.ErrUnavailable
	}
	now := clock.Now(s.clock).UnixMilli()
	if contentText == "" {
		if st, dsErr := s.ds(); dsErr == nil {
			var rec collabDocRecord
			if found, _ := st.Collection(colCollabDocs).FindOne(
				ctx,
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
				&rec,
			); found {
				contentText = rec.SnapshotText
			}
		}
	}
	mt := node.MIMEType
	if mt == "" {
		mt = "text/markdown"
	}
	blob, err := s.blobs.PutBytes(ctx, []byte(contentText), mt, actor.AccountID, now)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	note := strings.TrimSpace(changeNote)
	if note == "" {
		note = "Collaborative editing snapshot"
	}
	res, err := s.versionWriter.CommitFileVersion(ctx, CommitFileInput{
		SpaceID:        spaceID,
		NodeID:         nodeID,
		ParentID:       node.ParentID,
		Name:           node.Name,
		BaseVersionNo:  node.CurrentVersionNo,
		BlobHash:       blob.SHA256,
		MIMEType:       mt,
		ChangeNote:     note,
		Source:         "web_edit",
		ActorAccountID: actor.AccountID,
		Now:            now,
	})
	if err != nil {
		return api.ArchiveResult{}, err
	}
	if st, dsErr := s.ds(); dsErr == nil {
		_, _ = st.Collection(colCollabDocs).UpdateOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
			datastore.NewUpdate().
				Set("spaceId", spaceID).
				Set("nodeId", nodeID).
				Set("snapshotText", contentText).
				Set("lastArchivedAt", now).
				Set("updatedAt", now),
			datastore.WithUpsert(true),
		)
	}
	return api.ArchiveResult{
		SpaceID:    res.SpaceID,
		NodeID:     res.NodeID,
		VersionNo:  res.VersionNo,
		RevisionNo: res.RevisionNo,
		BlobHash:   res.BlobHash,
		SizeBytes:  res.SizeBytes,
	}, nil
}

// ServeCollabWS upgrades an HTTP connection to a Yjs sync-protocol v1 binary
// WebSocket room with persistent update log replay and cross-replica pub/sub fan-out.
func (s *Store) ServeCollabWS(w http.ResponseWriter, r *http.Request, spaceID, nodeID, ticket string) {
	t, ok := s.consumeTicket(spaceID, nodeID, ticket)
	if !ok {
		http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
		return
	}
	cfg := cfgpkg.Load(r.Context(), s.runtimeCfg)
	if !cfg.CollabEnabled {
		http.Error(w, "collaboration disabled", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer func() {
		// Close WebSocket connection when collaborative editing session terminates.
		_ = conn.Close(websocket.StatusNormalClosure, "session closed")
	}()
	conn.SetReadLimit(4 << 20)

	peer := &collabPeer{
		id:        randomHex(8),
		accountID: t.AccountID,
		readOnly:  t.ReadOnly,
		send:      make(chan []byte, 64),
	}
	room, joined := s.joinRoom(r.Context(), spaceID, nodeID, peer, cfg.MaxRoomParticipants)
	if !joined {
		// Reject peer when room capacity limit is reached.
		_ = conn.Close(websocket.StatusTryAgainLater, "room full")
		return
	}
	defer s.leaveRoom(room, peer.id)

	// Replay persisted Yjs binary updates to newly joined client so state converges immediately.
	if updates, err := s.loadPersistedUpdates(r.Context(), spaceID, nodeID, cfg.MaxUpdateHistoryEntries); err == nil {
		for _, frame := range updates {
			if wErr := conn.Write(r.Context(), websocket.MessageBinary, frame); wErr != nil {
				return
			}
		}
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Dedicated writer goroutine serializing outbound binary frames.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, open := <-peer.send:
				if !open {
					return
				}
				wCtx, wCancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wCtx, websocket.MessageBinary, msg)
				wCancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if len(data) == 0 {
			continue
		}
		if msgType == websocket.MessageText {
			// Optional JSON text snapshot sync message from clients saving plain text snapshot.
			var snap struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if !peer.readOnly && json.Unmarshal(data, &snap) == nil && snap.Type == "snapshot" {
				s.saveSnapshotText(ctx, spaceID, nodeID, snap.Text)
			}
			continue
		}
		// Binary Yjs sync-protocol v1 frame: [msgType varuint][subType varuint][payload...]
		isSyncUpdate := len(data) >= 2 && data[0] == yjsMsgSync && (data[1] == yjsSyncUpdate || data[1] == yjsSyncStep2)
		if isSyncUpdate {
			if peer.readOnly {
				continue
			}
			s.appendUpdate(ctx, spaceID, nodeID, peer.accountID, data, cfg.MaxUpdateHistoryEntries)
		}
		// Broadcast to all other local peers in room.
		room.broadcastLocal(peer.id, data)
		// Fan-out across cluster instances via realtime.broker@1.
		if s.broker != nil {
			env, _ := json.Marshal(brokerEnvelope{
				SenderID: s.instanceID + ":" + peer.id,
				DataB64:  base64.StdEncoding.EncodeToString(data),
			})
			_ = s.broker.Publish(ctx, "collab:"+room.key, env)
		}
	}
}

// Drain gracefully disconnects all active collaborative editing rooms on server shutdown.
func (s *Store) Drain(_ context.Context, _ time.Duration) error {
	s.roomMu.Lock()
	rooms := make([]*collabRoom, 0, len(s.rooms))
	for _, r := range s.rooms {
		rooms = append(rooms, r)
	}
	s.rooms = make(map[string]*collabRoom)
	s.roomMu.Unlock()

	for _, r := range rooms {
		r.mu.Lock()
		for id, p := range r.peers {
			close(p.send)
			delete(r.peers, id)
		}
		unsub := r.unsubscribe
		r.unsubscribe = nil
		r.mu.Unlock()
		if unsub != nil {
			unsub()
		}
	}
	return nil
}

func (s *Store) consumeTicket(spaceID, nodeID, tok string) (collabTicket, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return collabTicket{}, false
	}
	now := clock.Now(s.clock).UnixMilli()
	s.ticketMu.Lock()
	defer s.ticketMu.Unlock()
	t, ok := s.tickets[tok]
	if !ok {
		return collabTicket{}, false
	}
	delete(s.tickets, tok)
	if t.ExpiresAt <= now || t.SpaceID != spaceID || t.NodeID != nodeID {
		return collabTicket{}, false
	}
	return t, true
}

func (s *Store) joinRoom(ctx context.Context, spaceID, nodeID string, peer *collabPeer, maxPeers int) (*collabRoom, bool) {
	key := roomKey(spaceID, nodeID)
	s.roomMu.Lock()
	room, exists := s.rooms[key]
	if !exists {
		room = &collabRoom{
			key:     key,
			spaceID: spaceID,
			nodeID:  nodeID,
			peers:   make(map[string]*collabPeer),
		}
		if s.broker != nil {
			unsub, err := s.broker.Subscribe(ctx, "collab:"+key, func(_ context.Context, payload []byte) {
				var env brokerEnvelope
				if json.Unmarshal(payload, &env) != nil {
					return
				}
				if strings.HasPrefix(env.SenderID, s.instanceID+":") {
					return
				}
				raw, dErr := base64.StdEncoding.DecodeString(env.DataB64)
				if dErr != nil || len(raw) == 0 {
					return
				}
				room.broadcastLocal("", raw)
			})
			if err == nil {
				room.unsubscribe = unsub
			}
		}
		s.rooms[key] = room
	}
	s.roomMu.Unlock()

	room.mu.Lock()
	defer room.mu.Unlock()
	if len(room.peers) >= maxPeers {
		return nil, false
	}
	room.peers[peer.id] = peer
	return room, true
}

func (s *Store) leaveRoom(room *collabRoom, peerID string) {
	room.mu.Lock()
	if p, ok := room.peers[peerID]; ok {
		close(p.send)
		delete(room.peers, peerID)
	}
	empty := len(room.peers) == 0
	var unsub func()
	if empty {
		unsub = room.unsubscribe
		room.unsubscribe = nil
	}
	room.mu.Unlock()

	if empty {
		if unsub != nil {
			unsub()
		}
		s.roomMu.Lock()
		if cur, ok := s.rooms[room.key]; ok && cur == room {
			delete(s.rooms, room.key)
		}
		s.roomMu.Unlock()
	}
}

func (s *Store) roomParticipantCount(key string) int {
	s.roomMu.Lock()
	room, ok := s.rooms[key]
	s.roomMu.Unlock()
	if !ok {
		return 0
	}
	room.mu.Lock()
	defer room.mu.Unlock()
	return len(room.peers)
}

func (r *collabRoom) broadcastLocal(excludePeerID string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.peers {
		if id == excludePeerID {
			continue
		}
		select {
		case p.send <- data:
		default:
		}
	}
}

func (s *Store) appendUpdate(ctx context.Context, spaceID, nodeID, actorID string, frame []byte, maxHistory int) {
	st, err := s.ds()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	var doc collabDocRecord
	_, _ = st.Collection(colCollabDocs).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.NewUpdate().
			Set("spaceId", spaceID).
			Set("nodeId", nodeID).
			Set("updatedAt", now).
			Inc("lastSeq", int64(1)),
		&doc,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	seq := doc.LastSeq
	if seq <= 0 {
		seq = now
	}
	_ = st.Collection(colCollabUpdates).Insert(ctx, collabUpdateRecord{
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Seq:        seq,
		ActorID:    actorID,
		PayloadB64: base64.StdEncoding.EncodeToString(frame),
		CreatedAt:  now,
	})
	if maxHistory > 0 && seq > int64(maxHistory) {
		_, _ = st.Collection(colCollabUpdates).DeleteMany(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("nodeId", nodeID),
				datastore.Lt("seq", seq-int64(maxHistory)),
			),
		)
	}
}

func (s *Store) saveSnapshotText(ctx context.Context, spaceID, nodeID, text string) {
	st, err := s.ds()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	_, _ = st.Collection(colCollabDocs).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.NewUpdate().
			Set("spaceId", spaceID).
			Set("nodeId", nodeID).
			Set("snapshotText", text).
			Set("updatedAt", now),
		datastore.WithUpsert(true),
	)
}

func (s *Store) loadPersistedUpdates(ctx context.Context, spaceID, nodeID string, limit int) ([][]byte, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	cur, err := st.Collection(colCollabUpdates).Find(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.WithSort(datastore.SortKey{Field: "seq"}),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release datastore cursor after loading Yjs update history.
		_ = cur.Close(ctx)
	}()
	out := make([][]byte, 0)
	for cur.Next(ctx) {
		var rec collabUpdateRecord
		if err := cur.Decode(&rec); err != nil {
			continue
		}
		if raw, dErr := base64.StdEncoding.DecodeString(rec.PayloadB64); dErr == nil && len(raw) > 0 {
			out = append(out, raw)
		}
	}
	return out, cur.Err()
}

func (s *Store) notifyLockEvent(ctx context.Context, evtType string, doc lockDoc, actorID string) {
	payload := map[string]any{
		"spaceId":   doc.SpaceID,
		"nodeId":    doc.NodeID,
		"holderId":  doc.HolderID,
		"kind":      doc.Kind,
		"expiresAt": doc.ExpiresAt,
	}
	if s.realtime != nil {
		raw, _ := json.Marshal(payload)
		_ = realtime.PublishRoom(ctx, s.realtime, "space:"+doc.SpaceID, evtType, raw)
	}
	if s.events != nil {
		_ = domainevents.Publish(ctx, s.events, domainevents.Event{
			Type:           evtType,
			SpaceID:        doc.SpaceID,
			NodeID:         doc.NodeID,
			ActorAccountID: actorID,
			OccurredAt:     clock.Now(s.clock).UnixMilli(),
			Payload:        payload,
		})
	}
}

func toNodeLock(d lockDoc) api.NodeLock {
	return api.NodeLock{
		SpaceID:    d.SpaceID,
		NodeID:     d.NodeID,
		HolderID:   d.HolderID,
		Kind:       d.Kind,
		Reason:     d.Reason,
		AcquiredAt: d.AcquiredAt,
		RenewedAt:  d.RenewedAt,
		ExpiresAt:  d.ExpiresAt,
	}
}

func roomKey(spaceID, nodeID string) string {
	return spaceID + ":" + nodeID
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
