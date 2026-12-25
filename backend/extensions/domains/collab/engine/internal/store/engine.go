package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reearth/ygo/crdt"
	"github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/materializer"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	yjsMsgSync      = 0
	yjsMsgAwareness = 1

	maxSeedBytes          = int64(4 << 20)
	maxAwarenessBytes     = 64 << 10
	maxPendingCRDTItems   = 100_000
	maxBufferedWALUpdates = 64
	ticketTTL             = 90 * time.Second
	ticketCachePrefix     = "collab:v2:ticket:"
	roomBrokerPrefix      = "collab:v2:room:"

	aclInvalidChannel   = "acl:space-invalidated"
	teamsInvalidChannel = "teams:membership-invalidated"
	rbacInvalidChannel  = "rbac:role-invalidated"
	locksInvalidChannel = "locks:space-invalidated"
	sessionRevokedChan  = "auth:session:revoked"

	wsCloseAccessRevoked = 4403
)

type Deps struct {
	Handle        datastore.Handle
	ACL           ACLEvaluator
	PolicyEval    PolicyEvaluator
	Metadata      MetadataReader
	VersionWriter VersionWriter
	Blobs         BlobStore
	Locks         LockChecker
	Retention     RetentionGuard
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	CacheRouter   cache.Router
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Logger        *slog.Logger
}

type collabTicket struct {
	SpaceID           string `json:"spaceId"`
	NodeID            string `json:"nodeId"`
	Modality          string `json:"modality"`
	AccountID         string `json:"accountId"`
	SuperAdmin        bool   `json:"superAdmin"`
	ReadOnly          bool   `json:"readOnly"`
	OfflineCacheAllow bool   `json:"offlineCacheAllow"`
	ExpiresAt         int64  `json:"expiresAt"`
}

type brokerRoomFrame struct {
	OriginNode string `json:"originNode"`
	SenderID   string `json:"senderId"`
	Kind       string `json:"kind"` // "update" | "awareness" | "reconcile"
	DataB64    string `json:"dataB64"`
	VersionNo  int64  `json:"versionNo,omitempty"`
}

type roomPeer struct {
	engine      *Engine
	room        *collabRoom
	id          string
	accountID   string
	superAdmin  bool
	connectedAt int64
	lastSeenAt  atomic.Int64
	canWrite    atomic.Bool
	send        chan api.WireFrame
	closeOnce   sync.Once
}

func (p *roomPeer) SpaceID() string   { return p.room.spaceID }
func (p *roomPeer) NodeID() string    { return p.room.nodeID }
func (p *roomPeer) AccountID() string { return p.accountID }
func (p *roomPeer) Modality() string  { return p.room.modality }
func (p *roomPeer) CanWrite() bool    { return p.canWrite.Load() }
func (p *roomPeer) Frames() <-chan api.WireFrame {
	return p.send
}

func (p *roomPeer) closeSend() {
	p.closeOnce.Do(func() {
		close(p.send)
	})
}

func (p *roomPeer) trySend(frame api.WireFrame) {
	defer func() { _ = recover() }()
	select {
	case p.send <- frame:
	default:
	}
}

func (p *roomPeer) InitialSyncFrames() ([][]byte, error) {
	return p.room.encodeInitialSync(p.canWrite.Load()), nil
}

func (p *roomPeer) HandleBinary(ctx context.Context, frame []byte) {
	p.lastSeenAt.Store(p.engine.nowMillis())
	p.room.handlePeerBinary(ctx, p, frame)
}

func (p *roomPeer) HandleSpotlight(ctx context.Context, payload []byte) {
	if len(payload) == 0 || len(payload) > 8192 {
		return
	}
	p.lastSeenAt.Store(p.engine.nowMillis())
	p.room.broadcastControl(p.id, &api.ControlMessage{
		Type:   "spotlight",
		Reason: string(payload),
	})
}

func (p *roomPeer) Leave() {
	p.engine.leaveRoom(p.room, p)
}

type collabRoom struct {
	key        string
	spaceID    string
	nodeID     string
	modality   string
	engine     *Engine

	mu            sync.Mutex
	doc           *crdt.Doc
	baseVersionNo int64
	baseBlobHash  string
	dirty         bool
	lastAccessMs  int64
	lastActorID   string
	activeActors  map[string]struct{}
	peers         map[string]*roomPeer
	unsubscribe   func()

	walMu        sync.Mutex
	pendingV1    [][]byte
	pendingActor string
	walTimer     *time.Timer
	idleTimer    *time.Timer
	evicted      bool
}

type Engine struct {
	handle        datastore.Handle
	acl           ACLEvaluator
	policyEval    PolicyEvaluator
	metadata      MetadataReader
	versionWriter VersionWriter
	blobs         BlobStore
	locks         LockChecker
	retention     RetentionGuard
	broker        realtime.Broker
	realtime      realtime.Publisher
	cacheRouter   cache.Router
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
	logger        *slog.Logger
	nodeID        string

	ticketsMu sync.Mutex
	tickets   map[string]collabTicket

	roomsMu sync.Mutex
	rooms   map[string]*collabRoom

	subMu       sync.Mutex
	brokerUnsubs []func()
	draining    atomic.Bool
}

func New(d Deps) *Engine {
	return &Engine{
		handle:        d.Handle,
		acl:           d.ACL,
		policyEval:    d.PolicyEval,
		metadata:      d.Metadata,
		versionWriter: d.VersionWriter,
		blobs:         d.Blobs,
		locks:         d.Locks,
		retention:     d.Retention,
		broker:        d.Broker,
		realtime:      d.Realtime,
		cacheRouter:   d.CacheRouter,
		runtimeCfg:    d.RuntimeCfg,
		clock:         d.Clock,
		logger:        d.Logger,
		nodeID:        randomHex(8),
		tickets:       make(map[string]collabTicket),
		rooms:         make(map[string]*collabRoom),
	}
}

func (e *Engine) LifecycleUnit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Init: func(ctx context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			if err := resources.Defer("collab-engine", func(context.Context) error { return e.Close() }); err != nil {
				return err
			}
			e.subscribeInvalidations(ctx)
			return nil
		},
		Quiesce: func(ctx context.Context) error {
			return e.Drain(ctx, 10*time.Second)
		},
	}
}

func (e *Engine) OnStorageSwitch() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e.flushAndEvictIdleRooms(ctx, true)
}

func (e *Engine) Close() error {
	e.subMu.Lock()
	unsubs := e.brokerUnsubs
	e.brokerUnsubs = nil
	e.subMu.Unlock()
	for _, fn := range unsubs {
		if fn != nil {
			fn()
		}
	}
	e.roomsMu.Lock()
	rooms := make([]*collabRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		rooms = append(rooms, r)
	}
	e.rooms = make(map[string]*collabRoom)
	e.roomsMu.Unlock()
	for _, r := range rooms {
		r.stopTimers()
		if r.unsubscribe != nil {
			r.unsubscribe()
		}
	}
	return nil
}

func (e *Engine) Drain(ctx context.Context, grace time.Duration) error {
	e.draining.Store(true)
	if grace <= 0 {
		grace = 5 * time.Second
	}
	drainCtx, cancel := context.WithTimeout(ctx, grace)
	defer cancel()

	e.roomsMu.Lock()
	rooms := make([]*collabRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		rooms = append(rooms, r)
	}
	e.roomsMu.Unlock()

	for _, r := range rooms {
		r.flushWAL(drainCtx)
		_, _ = e.checkpointRoom(drainCtx, r, "collab_auto", "Server shutdown checkpoint", false)
		r.mu.Lock()
		for _, p := range r.peers {
			p.trySend(api.WireFrame{Close: 1001, Reason: "server shutting down"})
			p.closeSend()
		}
		r.peers = make(map[string]*roomPeer)
		r.mu.Unlock()
	}
	return nil
}

func (e *Engine) ds() (datastore.Store, error) {
	if e == nil || e.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := e.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (e *Engine) nowMillis() int64 {
	return clock.Now(e.clock).UTC().UnixMilli()
}

func (e *Engine) AllowedOrigins(ctx context.Context) []string {
	return cfgpkg.Load(ctx, e.runtimeCfg).AllowedOrigins
}

func (e *Engine) HeartbeatSeconds(ctx context.Context) int {
	return cfgpkg.Load(ctx, e.runtimeCfg).HeartbeatSeconds
}

func (e *Engine) MaxFrameBytes(ctx context.Context) int64 {
	return cfgpkg.Load(ctx, e.runtimeCfg).MaxFrameBytes
}

func (e *Engine) evaluateAccess(ctx context.Context, spaceID, nodeID string, actor api.Actor) (NodeDetail, ACLDecision, bool, bool, error) {
	if e.metadata == nil || e.acl == nil {
		return NodeDetail{}, ACLDecision{}, false, false, api.ErrUnavailable
	}
	node, err := e.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		return NodeDetail{}, ACLDecision{}, false, false, api.ErrUnavailable
	}
	if !node.Exists {
		return NodeDetail{}, ACLDecision{}, false, false, api.ErrNotFound
	}
	if len(actor.AllowedSpace) > 0 {
		if _, ok := actor.AllowedSpace[spaceID]; !ok {
			return NodeDetail{}, ACLDecision{}, false, false, api.ErrForbidden
		}
	}
	dec, err := e.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: node.AncestorIDs,
		AccountID:   actor.AccountID,
		SuperAdmin:  actor.SuperAdmin,
	})
	if err != nil {
		return NodeDetail{}, ACLDecision{}, false, false, api.ErrUnavailable
	}
	canPreview := actor.SuperAdmin || slices.Contains(dec.Capabilities, "preview") || slices.Contains(dec.Capabilities, "edit")
	if !canPreview {
		return NodeDetail{}, ACLDecision{}, false, false, api.ErrForbidden
	}
	canEdit := actor.SuperAdmin || slices.Contains(dec.Capabilities, "edit")
	canDownload := actor.SuperAdmin || slices.Contains(dec.Capabilities, "download")
	return node, dec, canEdit, canDownload, nil
}

func (e *Engine) checkWritableGuards(ctx context.Context, spaceID, nodeID string, node NodeDetail, dec ACLDecision, actor api.Actor) error {
	if e.policyEval != nil && !actor.SuperAdmin && !slices.Contains(dec.Capabilities, "manage_acl") {
		pol, err := e.policyEval.EffectiveNodePolicy(ctx, spaceID, nodeID, node.AncestorIDs)
		if err == nil && pol.ApprovalRequired {
			return api.ErrApprovalRequired
		}
	}
	if e.locks != nil {
		chk, err := e.locks.CheckWriteAllowed(ctx, spaceID, nodeID, actor.AccountID)
		if err != nil {
			return api.ErrUnavailable
		}
		if !chk.Allowed {
			return api.ErrLockConflict
		}
	}
	if e.retention != nil {
		res, err := e.retention.CheckAllowed(ctx, RetentionCheckInput{
			SpaceID:       spaceID,
			NodeID:        nodeID,
			AncestorIDs:   node.AncestorIDs,
			NodeCreatedAt: node.UpdatedAt,
			Operation:     "overwrite",
		})
		if err != nil {
			return api.ErrUnavailable
		}
		if !res.Allowed {
			return api.ErrRetentionBlocked
		}
	}
	return nil
}

func (e *Engine) CreateSession(ctx context.Context, spaceID, nodeID, requestedModality string, actor api.Actor) (api.Session, error) {
	if e.draining.Load() {
		return api.Session{}, api.ErrUnavailable
	}
	if !actor.ScopeAllowed("files:preview") && !actor.ScopeAllowed("files:write") {
		return api.Session{}, api.ErrForbidden
	}
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	if !cfg.Enabled {
		return api.Session{}, api.ErrDisabled
	}
	node, dec, canEdit, canDownload, err := e.evaluateAccess(ctx, spaceID, nodeID, actor)
	if err != nil {
		return api.Session{}, err
	}
	readOnly := !canEdit || !actor.ScopeAllowed("files:write")
	if !readOnly {
		if guardErr := e.checkWritableGuards(ctx, spaceID, nodeID, node, dec, actor); guardErr != nil {
			// Downgrade cleanly on retention/lock/approval so read-only viewers can still observe live cursors,
			// unless caller explicitly lacks preview (already handled above).
			if errors.Is(guardErr, api.ErrLockConflict) || errors.Is(guardErr, api.ErrRetentionBlocked) || errors.Is(guardErr, api.ErrApprovalRequired) {
				readOnly = true
			} else {
				return api.Session{}, guardErr
			}
		}
	}
	key := docRecordID(spaceID, nodeID)
	participants := e.roomParticipantCount(key)
	if participants >= cfg.MaxRoomParticipants {
		return api.Session{}, api.ErrRoomFull
	}

	modality := materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, requestedModality)
	offlineAllow := cfg.AllowOfflineIndexedDB && canDownload

	now := e.nowMillis()
	exp := now + ticketTTL.Milliseconds()
	token := randomHex(24)
	tkt := collabTicket{
		SpaceID:           spaceID,
		NodeID:            nodeID,
		Modality:          modality,
		AccountID:         actor.AccountID,
		SuperAdmin:        actor.SuperAdmin,
		ReadOnly:          readOnly,
		OfflineCacheAllow: offlineAllow,
		ExpiresAt:         exp,
	}
	e.storeTicket(ctx, token, tkt)

	return api.Session{
		SpaceID:           spaceID,
		NodeID:            nodeID,
		Modality:          modality,
		Ticket:            token,
		ExpiresAt:         exp,
		Participants:      participants,
		ReadOnly:          readOnly,
		OfflineCacheAllow: offlineAllow,
		BaseVersionNo:     node.CurrentVersionNo,
		DocField:          materializer.PrimaryFieldForModality(modality),
	}, nil
}

func (e *Engine) JoinRoom(ctx context.Context, spaceID, nodeID, ticket string) (api.Peer, error) {
	if e.draining.Load() {
		return nil, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	if !cfg.Enabled {
		return nil, api.ErrDisabled
	}
	tkt, ok := e.consumeTicket(ctx, ticket)
	if !ok || tkt.SpaceID != spaceID || tkt.NodeID != nodeID || tkt.ExpiresAt <= e.nowMillis() {
		return nil, api.ErrInvalidTicket
	}
	room, err := e.getOrLoadRoom(ctx, spaceID, nodeID, tkt.Modality)
	if err != nil {
		return nil, err
	}

	peer := &roomPeer{
		engine:      e,
		room:        room,
		id:          randomHex(12),
		accountID:   tkt.AccountID,
		superAdmin:  tkt.SuperAdmin,
		connectedAt: e.nowMillis(),
		send:        make(chan api.WireFrame, 128),
	}
	peer.lastSeenAt.Store(peer.connectedAt)
	peer.canWrite.Store(!tkt.ReadOnly)

	room.mu.Lock()
	if len(room.peers) >= cfg.MaxRoomParticipants {
		room.mu.Unlock()
		return nil, api.ErrRoomFull
	}
	room.peers[peer.id] = peer
	room.lastAccessMs = peer.connectedAt
	room.mu.Unlock()

	e.publishRoomPresence(ctx, room)
	return peer, nil
}

func (e *Engine) ListRoomPresence(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.PeerPresence, error) {
	if _, _, _, _, err := e.evaluateAccess(ctx, spaceID, nodeID, actor); err != nil {
		return nil, err
	}
	key := docRecordID(spaceID, nodeID)
	e.roomsMu.Lock()
	room := e.rooms[key]
	e.roomsMu.Unlock()
	if room == nil {
		return []api.PeerPresence{}, nil
	}
	return room.snapshotPresence(), nil
}

func (e *Engine) ArchiveMilestone(ctx context.Context, spaceID, nodeID, changeNote string, actor api.Actor) (api.ArchiveResult, error) {
	if !actor.ScopeAllowed("files:write") {
		return api.ArchiveResult{}, api.ErrForbidden
	}
	node, dec, canEdit, _, err := e.evaluateAccess(ctx, spaceID, nodeID, actor)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	if !canEdit {
		return api.ArchiveResult{}, api.ErrForbidden
	}
	if err := e.checkWritableGuards(ctx, spaceID, nodeID, node, dec, actor); err != nil {
		return api.ArchiveResult{}, err
	}
	modality := materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, "")
	room, err := e.getOrLoadRoom(ctx, spaceID, nodeID, modality)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	room.flushWAL(ctx)
	room.mu.Lock()
	room.lastActorID = actor.AccountID
	room.mu.Unlock()
	if strings.TrimSpace(changeNote) == "" {
		changeNote = "Collaborative milestone"
	}
	res, err := e.checkpointRoom(ctx, room, "collab_milestone", changeNote, true)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	return res, nil
}

// CheckpointDirtyDocs sweeps persisted dirty collab_docs using the indexed (dirty, updatedAt)
// filter so auto-archival never starves behind older clean documents.
func (e *Engine) CheckpointDirtyDocs(ctx context.Context) (int, error) {
	st, err := e.ds()
	if err != nil {
		return 0, err
	}
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	cutoff := e.nowMillis() - int64(cfg.IdleCheckpointSeconds)*1000
	docs, err := datastore.FindAll[CollabDocRecord](
		ctx,
		st.Collection(colCollabDocs),
		datastore.And(
			datastore.Eq("dirty", true),
			datastore.Lte("updatedAt", cutoff),
		),
		datastore.WithSort(datastore.Asc("updatedAt")),
		datastore.WithLimit(50),
	)
	if err != nil {
		return 0, err
	}
	archived := 0
	for _, rec := range docs {
		if ctx.Err() != nil {
			break
		}
		room, loadErr := e.getOrLoadRoom(ctx, rec.SpaceID, rec.NodeID, rec.Modality)
		if loadErr != nil {
			continue
		}
		if _, cpErr := e.checkpointRoom(ctx, room, "collab_auto", "Automatic collaborative checkpoint", false); cpErr == nil {
			archived++
		}
	}
	e.flushAndEvictIdleRooms(ctx, false)
	return archived, nil
}

// NotifyExternalVersion reconciles a non-collab version update (REST API, restore, desktop_sync)
// into any loaded or persisted collab room so there is zero split-brain.
func (e *Engine) NotifyExternalVersion(ctx context.Context, spaceID, nodeID string, versionNo int64, blobHash string) error {
	if spaceID == "" || nodeID == "" || blobHash == "" {
		return nil
	}
	key := docRecordID(spaceID, nodeID)
	e.roomsMu.Lock()
	room := e.rooms[key]
	e.roomsMu.Unlock()
	if room == nil {
		return nil
	}
	room.mu.Lock()
	if room.baseVersionNo >= versionNo && room.baseBlobHash == blobHash {
		room.mu.Unlock()
		return nil
	}
	room.mu.Unlock()

	if e.blobs == nil {
		return nil
	}
	raw, _, err := e.blobs.ReadBounded(ctx, blobHash, maxSeedBytes)
	if err != nil {
		return err
	}
	var diffFrame []byte
	room.mu.Lock()
	if room.baseVersionNo < versionNo || room.baseBlobHash != blobHash {
		svBefore := crdt.EncodeStateVectorV1(room.doc)
		materializer.ReconcileExternalBytes(room.doc, room.modality, raw)
		sv, _ := crdt.DecodeStateVectorV1(svBefore)
		delta := crdt.EncodeStateAsUpdateV1(room.doc, sv)
		if len(delta) > 0 {
			diffFrame = wrapSyncUpdate(delta)
		}
		room.baseVersionNo = versionNo
		room.baseBlobHash = blobHash
		room.dirty = false
	}
	room.mu.Unlock()

	if len(diffFrame) > 0 {
		room.broadcastBinary("", diffFrame)
		room.publishBroker(ctx, "", "reconcile", diffFrame, versionNo)
	}
	return nil
}

// UpdateTaskCheckbox updates a taskItem block inside Y.XmlFragment("blocks") in real time
// when toggled from the global /tasks view.
func (e *Engine) UpdateTaskCheckbox(ctx context.Context, spaceID, nodeID, blockRef string, checked bool, actorAccountID string) (bool, error) {
	if spaceID == "" || nodeID == "" || strings.TrimSpace(blockRef) == "" {
		return false, nil
	}
	node, err := e.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil || !node.Exists {
		return false, err
	}
	modality := materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, "")
	if modality != api.ModalityPage {
		return false, nil
	}
	room, err := e.getOrLoadRoom(ctx, spaceID, nodeID, modality)
	if err != nil {
		return false, err
	}

	var deltaV1 []byte
	updated := false
	room.mu.Lock()
	svBefore := crdt.EncodeStateVectorV1(room.doc)
	updated = materializer.UpdateTaskCheckboxInDoc(room.doc, blockRef, checked)
	if updated {
		sv, _ := crdt.DecodeStateVectorV1(svBefore)
		deltaV1 = crdt.EncodeStateAsUpdateV1(room.doc, sv)
		room.dirty = true
		room.lastActorID = actorAccountID
		room.lastAccessMs = e.nowMillis()
		if actorAccountID != "" {
			room.activeActors[actorAccountID] = struct{}{}
		}
	}
	room.mu.Unlock()

	if updated && len(deltaV1) > 0 {
		wire := wrapSyncUpdate(deltaV1)
		room.broadcastBinary("", wire)
		room.publishBroker(ctx, "", "update", deltaV1, 0)
		room.enqueueWAL(actorAccountID, deltaV1)
		room.scheduleIdleCheckpoint()
	}
	return updated, nil
}

// ── Room Lifecycle, Sync Protocol & Persistence ───────────────────────────────

func (e *Engine) getOrLoadRoom(ctx context.Context, spaceID, nodeID, modality string) (*collabRoom, error) {
	key := docRecordID(spaceID, nodeID)
	e.roomsMu.Lock()
	if existing, ok := e.rooms[key]; ok {
		existing.mu.Lock()
		existing.lastAccessMs = e.nowMillis()
		existing.mu.Unlock()
		e.roomsMu.Unlock()
		return existing, nil
	}
	e.roomsMu.Unlock()

	doc := crdt.New(crdt.WithMaxPendingItems(maxPendingCRDTItems))
	var baseVer int64
	var baseHash string
	var dirty bool
	var lastActor string
	loadedFromPersisted := false

	st, err := e.ds()
	if err != nil {
		return nil, err
	}
	var rec CollabDocRecord
	foundDoc, err := st.Collection(colCollabDocs).FindOne(
		ctx,
		datastore.Eq("_id", key),
		&rec,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if foundDoc {
		if rec.Modality != "" {
			modality = rec.Modality
		}
		baseVer = rec.BaseVersionNo
		baseHash = rec.BaseBlobHash
		dirty = rec.Dirty
		lastActor = rec.LastActorID
		if rec.CompactedStateB64 != "" {
			if rawState, decErr := base64.StdEncoding.DecodeString(rec.CompactedStateB64); decErr == nil && len(rawState) > 0 {
				if applyErr := crdt.ApplyUpdateV1(doc, rawState, "db-load"); applyErr == nil {
					loadedFromPersisted = true
				}
			}
		}
		updates, uErr := datastore.FindAll[CollabUpdateRecord](
			ctx,
			st.Collection(colCollabUpdates),
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("nodeId", nodeID),
				datastore.Gt("seq", rec.CompactedUpToSeq),
			),
			datastore.WithSort(datastore.Asc("seq")),
			datastore.WithLimit(5000),
		)
		if uErr == nil {
			for _, u := range updates {
				rawU, decErr := base64.StdEncoding.DecodeString(u.PayloadB64)
				if decErr != nil || len(rawU) == 0 {
					continue
				}
				if applyErr := crdt.ApplyUpdateV1(doc, rawU, "db-load"); applyErr == nil {
					loadedFromPersisted = true
				}
			}
		}
	}

	// Reconcile against authoritative spaces node version when doc is unseeded or outdated
	// relative to an external non-collab update (desktop sync, REST edit, version restore).
	if e.metadata != nil && e.blobs != nil {
		node, nErr := e.metadata.GetNodeDetail(ctx, spaceID, nodeID)
		if nErr == nil && node.Exists {
			if modality == "" {
				modality = materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, "")
			}
			needsSeed := !loadedFromPersisted
			needsReconcile := loadedFromPersisted && !dirty && node.BlobHash != "" && (node.CurrentVersionNo > baseVer || (baseHash != "" && node.BlobHash != baseHash))
			if (needsSeed || needsReconcile) && node.BlobHash != "" {
				if rawBytes, _, bErr := e.blobs.ReadBounded(ctx, node.BlobHash, maxSeedBytes); bErr == nil {
					if needsSeed {
						materializer.SeedDocFromBytes(doc, modality, rawBytes)
					} else {
						materializer.ReconcileExternalBytes(doc, modality, rawBytes)
					}
					baseVer = node.CurrentVersionNo
					baseHash = node.BlobHash
				}
			} else if needsSeed {
				materializer.SeedDocFromBytes(doc, modality, nil)
				baseVer = node.CurrentVersionNo
				baseHash = node.BlobHash
			}
		}
	}

	room := &collabRoom{
		key:           key,
		spaceID:       spaceID,
		nodeID:        nodeID,
		modality:      modality,
		engine:        e,
		doc:           doc,
		baseVersionNo: baseVer,
		baseBlobHash:  baseHash,
		dirty:         dirty,
		lastAccessMs:  e.nowMillis(),
		lastActorID:   lastActor,
		activeActors:  make(map[string]struct{}),
		peers:         make(map[string]*roomPeer),
	}
	if e.broker != nil {
		unsub, subErr := e.broker.Subscribe(context.Background(), roomBrokerPrefix+key, func(_ context.Context, payload []byte) {
			room.handleBrokerMessage(payload)
		})
		if subErr == nil {
			room.unsubscribe = unsub
		}
	}

	e.roomsMu.Lock()
	if existing, ok := e.rooms[key]; ok {
		e.roomsMu.Unlock()
		if room.unsubscribe != nil {
			room.unsubscribe()
		}
		return existing, nil
	}
	e.rooms[key] = room
	e.roomsMu.Unlock()

	e.enforceMemoryRoomCap(ctx)
	return room, nil
}

func (r *collabRoom) encodeInitialSync(canWrite bool) [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Server sends SyncStep1 (its state vector) + full SyncStep2 update so the client hydrates in 1 RTT.
	step1 := ysync.EncodeSyncStep1(r.doc)
	fullUpdate := crdt.EncodeStateAsUpdateV1(r.doc, nil)
	frames := make([][]byte, 0, 2)
	if len(fullUpdate) > 0 {
		frames = append(frames, wrapSyncStep2(fullUpdate))
	}
	if canWrite && len(step1) > 0 {
		frames = append(frames, wrapRawSync(step1))
	}
	return frames
}

func (r *collabRoom) handlePeerBinary(ctx context.Context, peer *roomPeer, frame []byte) {
	if len(frame) < 2 {
		return
	}
	dec := encoding.NewDecoder(frame)
	outerType, err := dec.ReadVarUint()
	if err != nil {
		return
	}
	rest := dec.RemainingBytes()
	switch outerType {
	case yjsMsgSync:
		syncType, payload, err := ysync.ReadSyncMessage(rest)
		if err != nil {
			return
		}
		switch syncType {
		case ysync.MsgSyncStep1:
			// Server answers SyncStep1 directly with the exact diff (zero O(N^2) peer storm!).
			r.mu.Lock()
			replySync, err := ysync.EncodeSyncStep2(r.doc, rest)
			r.mu.Unlock()
			if err == nil && len(replySync) > 0 {
				peer.trySend(api.WireFrame{Binary: wrapRawSync(replySync)})
			}
		case ysync.MsgSyncStep2, ysync.MsgUpdate:
			if !peer.canWrite.Load() || len(payload) == 0 {
				return
			}
			r.mu.Lock()
			applyErr := crdt.ApplyUpdateV1(r.doc, payload, peer.id)
			if applyErr == nil {
				r.dirty = true
				r.lastActorID = peer.accountID
				r.lastAccessMs = r.engine.nowMillis()
				if peer.accountID != "" {
					r.activeActors[peer.accountID] = struct{}{}
				}
			}
			r.mu.Unlock()
			if applyErr != nil {
				return
			}
			outFrame := wrapSyncUpdate(payload)
			r.broadcastBinary(peer.id, outFrame)
			r.publishBroker(ctx, peer.id, "update", payload, 0)
			r.enqueueWAL(peer.accountID, payload)
			r.scheduleIdleCheckpoint()
		}
	case yjsMsgAwareness:
		if len(rest) == 0 || len(frame) > maxAwarenessBytes {
			return
		}
		r.broadcastBinary(peer.id, slices.Clone(frame))
		r.publishBroker(ctx, peer.id, "awareness", frame, 0)
	}
}

func (r *collabRoom) handleBrokerMessage(raw []byte) {
	var env brokerRoomFrame
	if json.Unmarshal(raw, &env) != nil || env.OriginNode == r.engine.nodeID {
		return
	}
	data, err := base64.StdEncoding.DecodeString(env.DataB64)
	if err != nil || len(data) == 0 {
		return
	}
	switch env.Kind {
	case "update":
		r.mu.Lock()
		applyErr := crdt.ApplyUpdateV1(r.doc, data, "broker")
		if applyErr == nil {
			r.dirty = true
			r.lastAccessMs = r.engine.nowMillis()
		}
		r.mu.Unlock()
		if applyErr == nil {
			r.broadcastBinary("", wrapSyncUpdate(data))
		}
	case "awareness":
		r.broadcastBinary("", data)
	case "reconcile":
		r.broadcastBinary("", data)
	}
}

func (r *collabRoom) publishBroker(ctx context.Context, senderID, kind string, data []byte, ver int64) {
	if r.engine.broker == nil || len(data) == 0 {
		return
	}
	raw, err := json.Marshal(brokerRoomFrame{
		OriginNode: r.engine.nodeID,
		SenderID:   senderID,
		Kind:       kind,
		DataB64:    base64.StdEncoding.EncodeToString(data),
		VersionNo:  ver,
	})
	if err != nil {
		return
	}
	_ = r.engine.broker.Publish(ctx, roomBrokerPrefix+r.key, raw)
}

func (r *collabRoom) broadcastBinary(exceptPeerID string, frame []byte) {
	r.mu.Lock()
	targets := make([]*roomPeer, 0, len(r.peers))
	for id, p := range r.peers {
		if id != exceptPeerID {
			targets = append(targets, p)
		}
	}
	r.mu.Unlock()
	for _, p := range targets {
		p.trySend(api.WireFrame{Binary: frame})
	}
}

func (r *collabRoom) broadcastControl(exceptPeerID string, ctrl *api.ControlMessage) {
	r.mu.Lock()
	targets := make([]*roomPeer, 0, len(r.peers))
	for id, p := range r.peers {
		if id != exceptPeerID {
			targets = append(targets, p)
		}
	}
	r.mu.Unlock()
	for _, p := range targets {
		p.trySend(api.WireFrame{Control: ctrl})
	}
}

func (r *collabRoom) snapshotPresence() []api.PeerPresence {
	r.mu.Lock()
	defer r.mu.Unlock()
	byAcct := make(map[string]api.PeerPresence, len(r.peers))
	for _, p := range r.peers {
		cur, exists := byAcct[p.accountID]
		seen := p.lastSeenAt.Load()
		if !exists {
			byAcct[p.accountID] = api.PeerPresence{
				AccountID:   p.accountID,
				ReadOnly:    !p.canWrite.Load(),
				ConnectedAt: p.connectedAt,
				LastSeenAt:  seen,
			}
			continue
		}
		if p.canWrite.Load() {
			cur.ReadOnly = false
		}
		if p.connectedAt < cur.ConnectedAt {
			cur.ConnectedAt = p.connectedAt
		}
		if seen > cur.LastSeenAt {
			cur.LastSeenAt = seen
		}
		byAcct[p.accountID] = cur
	}
	out := make([]api.PeerPresence, 0, len(byAcct))
	for _, v := range byAcct {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b api.PeerPresence) int {
		return strings.Compare(a.AccountID, b.AccountID)
	})
	return out
}

func (r *collabRoom) enqueueWAL(actorID string, updateV1 []byte) {
	cfg := cfgpkg.Load(context.Background(), r.engine.runtimeCfg)
	flushDelay := time.Duration(cfg.FlushIntervalMs) * time.Millisecond
	copied := slices.Clone(updateV1)
	flushNow := false

	r.walMu.Lock()
	if r.evicted {
		r.walMu.Unlock()
		return
	}
	r.pendingV1 = append(r.pendingV1, copied)
	r.pendingActor = actorID
	if len(r.pendingV1) >= maxBufferedWALUpdates {
		if r.walTimer != nil {
			r.walTimer.Stop()
			r.walTimer = nil
		}
		flushNow = true
	} else if r.walTimer == nil {
		r.walTimer = time.AfterFunc(flushDelay, func() {
			fCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			r.flushWAL(fCtx)
		})
	}
	r.walMu.Unlock()

	if flushNow {
		fCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.flushWAL(fCtx)
	}
}

func (r *collabRoom) scheduleIdleCheckpoint() {
	cfg := cfgpkg.Load(context.Background(), r.engine.runtimeCfg)
	idleDelay := time.Duration(cfg.IdleCheckpointSeconds) * time.Second
	r.walMu.Lock()
	if r.evicted {
		r.walMu.Unlock()
		return
	}
	if r.idleTimer != nil {
		r.idleTimer.Stop()
	}
	r.idleTimer = time.AfterFunc(idleDelay, func() {
		cpCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r.flushWAL(cpCtx)
		_, _ = r.engine.checkpointRoom(cpCtx, r, "collab_auto", "Automatic collaborative checkpoint", false)
	})
	r.walMu.Unlock()
}

func (r *collabRoom) stopTimers() {
	r.walMu.Lock()
	r.evicted = true
	if r.walTimer != nil {
		r.walTimer.Stop()
		r.walTimer = nil
	}
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	r.walMu.Unlock()
}

func (r *collabRoom) flushWAL(ctx context.Context) {
	r.walMu.Lock()
	if r.walTimer != nil {
		r.walTimer.Stop()
		r.walTimer = nil
	}
	if len(r.pendingV1) == 0 {
		r.walMu.Unlock()
		return
	}
	batch := r.pendingV1
	actorID := r.pendingActor
	r.pendingV1 = nil
	r.walMu.Unlock()

	merged := batch[0]
	if len(batch) > 1 {
		if m, err := crdt.MergeUpdatesV1(batch...); err == nil && len(m) > 0 {
			merged = m
		}
	}
	r.engine.appendWALUpdate(ctx, r, actorID, merged)
}

func (e *Engine) appendWALUpdate(ctx context.Context, r *collabRoom, actorID string, updateV1 []byte) {
	st, err := e.ds()
	if err != nil || len(updateV1) == 0 {
		return
	}
	now := e.nowMillis()
	r.mu.Lock()
	baseVer := r.baseVersionNo
	baseHash := r.baseBlobHash
	actors := make([]string, 0, len(r.activeActors))
	for a := range r.activeActors {
		actors = append(actors, a)
	}
	r.mu.Unlock()
	slices.Sort(actors)

	var updatedDoc CollabDocRecord
	_, err = st.Collection(colCollabDocs).FindOneAndUpdate(
		ctx,
		datastore.Eq("_id", r.key),
		datastore.NewUpdate().
			SetOnInsert("_id", r.key).
			SetOnInsert("spaceId", r.spaceID).
			SetOnInsert("nodeId", r.nodeID).
			SetOnInsert("modality", r.modality).
			SetOnInsert("baseVersionNo", baseVer).
			SetOnInsert("baseBlobHash", baseHash).
			Inc("lastSeq", int64(1)).
			Set("dirty", true).
			Set("lastActorId", actorID).
			Set("activeActors", actors).
			Set("updatedAt", now),
		&updatedDoc,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return
	}
	seq := updatedDoc.LastSeq
	if seq <= 0 {
		seq = 1
	}
	_ = st.Collection(colCollabUpdates).Insert(ctx, CollabUpdateRecord{
		ID:         updateRecordID(r.spaceID, r.nodeID, seq),
		SpaceID:    r.spaceID,
		NodeID:     r.nodeID,
		Seq:        seq,
		ActorID:    actorID,
		PayloadB64: base64.StdEncoding.EncodeToString(updateV1),
		CreatedAt:  now,
	})

	// Compact WAL when pending entries exceed configured cap.
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	if seq-updatedDoc.CompactedUpToSeq >= int64(cfg.MaxUpdateHistoryEntries) {
		e.compactRoomWAL(ctx, r, seq)
	}
}

func (e *Engine) compactRoomWAL(ctx context.Context, r *collabRoom, upToSeq int64) {
	st, err := e.ds()
	if err != nil {
		return
	}
	r.mu.Lock()
	compacted := crdt.EncodeStateAsUpdateV1(r.doc, nil)
	r.mu.Unlock()
	if len(compacted) == 0 {
		return
	}
	matched, err := st.Collection(colCollabDocs).UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("_id", r.key),
			datastore.Lte("compactedUpToSeq", upToSeq),
		),
		datastore.NewUpdate().
			Set("compactedStateB64", base64.StdEncoding.EncodeToString(compacted)).
			Set("compactedUpToSeq", upToSeq),
	)
	if err != nil || matched == 0 {
		return
	}
	_, _ = st.Collection(colCollabUpdates).DeleteMany(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", r.spaceID),
			datastore.Eq("nodeId", r.nodeID),
			datastore.Lte("seq", upToSeq),
		),
	)
}

func (e *Engine) checkpointRoom(ctx context.Context, r *collabRoom, source, changeNote string, force bool) (api.ArchiveResult, error) {
	if e.blobs == nil || e.versionWriter == nil {
		return api.ArchiveResult{}, api.ErrUnavailable
	}
	r.mu.Lock()
	if !force && !r.dirty {
		r.mu.Unlock()
		return api.ArchiveResult{}, nil
	}
	rawBytes, mimeType := materializer.MaterializeBytes(r.doc, r.modality)
	compactedV1 := crdt.EncodeStateAsUpdateV1(r.doc, nil)
	actorID := r.lastActorID
	if actorID == "" {
		for a := range r.activeActors {
			actorID = a
			break
		}
	}
	r.mu.Unlock()

	now := e.nowMillis()
	blobInfo, err := e.blobs.PutBytes(ctx, rawBytes, mimeType, actorID, now)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	// Sync embedded CAS blob references into collab_blob_refs BEFORE committing version.
	e.syncBlobRefs(ctx, r.spaceID, r.nodeID, materializer.ExtractBlobHashes(rawBytes), now)

	commitRes, err := e.versionWriter.CommitFileVersion(ctx, CommitFileInput{
		SpaceID:        r.spaceID,
		NodeID:         r.nodeID,
		BlobHash:       blobInfo.SHA256,
		MIMEType:       mimeType,
		ChangeNote:     changeNote,
		Source:         source,
		ActorAccountID: actorID,
		Now:            now,
	})
	if err != nil {
		return api.ArchiveResult{}, err
	}

	r.mu.Lock()
	r.baseVersionNo = commitRes.VersionNo
	r.baseBlobHash = commitRes.BlobHash
	r.dirty = false
	r.activeActors = make(map[string]struct{})
	r.mu.Unlock()

	if st, dsErr := e.ds(); dsErr == nil {
		var cur CollabDocRecord
		found, _ := st.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("_id", r.key), &cur, datastore.WithOnePrimaryRead())
		upTo := int64(0)
		if found {
			upTo = cur.LastSeq
		}
		_, _ = st.Collection(colCollabDocs).FindOneAndUpdate(
			ctx,
			datastore.Eq("_id", r.key),
			datastore.NewUpdate().
				SetOnInsert("_id", r.key).
				SetOnInsert("spaceId", r.spaceID).
				SetOnInsert("nodeId", r.nodeID).
				SetOnInsert("modality", r.modality).
				Set("baseVersionNo", commitRes.VersionNo).
				Set("baseBlobHash", commitRes.BlobHash).
				Set("compactedStateB64", base64.StdEncoding.EncodeToString(compactedV1)).
				Set("compactedUpToSeq", upTo).
				Set("dirty", false).
				Set("lastArchivedAt", now).
				Set("updatedAt", now),
			&cur,
			datastore.WithFAUUpsert(true),
		)
		if upTo > 0 {
			_, _ = st.Collection(colCollabUpdates).DeleteMany(
				ctx,
				datastore.And(
					datastore.Eq("spaceId", r.spaceID),
					datastore.Eq("nodeId", r.nodeID),
					datastore.Lte("seq", upTo),
				),
			)
		}
	}

	r.broadcastControl("", &api.ControlMessage{
		Type:       "checkpointed",
		VersionNo:  commitRes.VersionNo,
		RevisionNo: commitRes.RevisionNo,
		Modality:   r.modality,
	})

	return api.ArchiveResult{
		SpaceID:    commitRes.SpaceID,
		NodeID:     commitRes.NodeID,
		VersionNo:  commitRes.VersionNo,
		RevisionNo: commitRes.RevisionNo,
		BlobHash:   commitRes.BlobHash,
		SizeBytes:  commitRes.SizeBytes,
		Modality:   r.modality,
	}, nil
}

func (e *Engine) syncBlobRefs(ctx context.Context, spaceID, nodeID string, hashes []string, now int64) {
	st, err := e.ds()
	if err != nil {
		return
	}
	col := st.Collection(colBlobRefs)
	_, _ = col.DeleteMany(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)))
	for _, h := range hashes {
		_ = col.Insert(ctx, CollabBlobRefRecord{
			ID:        blobRefRecordID(spaceID, nodeID, h),
			SpaceID:   spaceID,
			NodeID:    nodeID,
			SHA256:    h,
			UpdatedAt: now,
		})
	}
}

func (e *Engine) leaveRoom(r *collabRoom, p *roomPeer) {
	r.mu.Lock()
	delete(r.peers, p.id)
	remaining := len(r.peers)
	dirty := r.dirty
	r.lastAccessMs = e.nowMillis()
	r.mu.Unlock()
	p.closeSend()

	e.publishRoomPresence(context.Background(), r)

	if remaining == 0 {
		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		r.flushWAL(bgCtx)
		if dirty {
			_, _ = e.checkpointRoom(bgCtx, r, "collab_auto", "Last participant exited checkpoint", false)
		}
		e.evictRoomIfEmpty(r)
	}
}

func (e *Engine) evictRoomIfEmpty(r *collabRoom) {
	e.roomsMu.Lock()
	r.mu.Lock()
	if len(r.peers) == 0 && e.rooms[r.key] == r {
		delete(e.rooms, r.key)
		r.mu.Unlock()
		e.roomsMu.Unlock()
		r.stopTimers()
		if r.unsubscribe != nil {
			r.unsubscribe()
		}
		return
	}
	r.mu.Unlock()
	e.roomsMu.Unlock()
}

func (e *Engine) flushAndEvictIdleRooms(ctx context.Context, forceAllEmpty bool) {
	e.roomsMu.Lock()
	rooms := make([]*collabRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		rooms = append(rooms, r)
	}
	e.roomsMu.Unlock()
	cutoff := e.nowMillis() - 60_000
	for _, r := range rooms {
		r.mu.Lock()
		empty := len(r.peers) == 0
		stale := forceAllEmpty || r.lastAccessMs <= cutoff
		dirty := r.dirty
		r.mu.Unlock()
		if empty && stale {
			r.flushWAL(ctx)
			if dirty {
				_, _ = e.checkpointRoom(ctx, r, "collab_auto", "Idle room eviction checkpoint", false)
			}
			e.evictRoomIfEmpty(r)
		}
	}
}

func (e *Engine) enforceMemoryRoomCap(ctx context.Context) {
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	e.roomsMu.Lock()
	if len(e.rooms) <= cfg.MaxActiveMemoryRooms {
		e.roomsMu.Unlock()
		return
	}
	var candidates []*collabRoom
	for _, r := range e.rooms {
		r.mu.Lock()
		if len(r.peers) == 0 {
			candidates = append(candidates, r)
		}
		r.mu.Unlock()
	}
	e.roomsMu.Unlock()
	slices.SortFunc(candidates, func(a, b *collabRoom) int {
		if a.lastAccessMs < b.lastAccessMs {
			return -1
		}
		if a.lastAccessMs > b.lastAccessMs {
			return 1
		}
		return 0
	})
	for _, r := range candidates {
		r.flushWAL(ctx)
		_, _ = e.checkpointRoom(ctx, r, "collab_auto", "Memory cap eviction checkpoint", false)
		e.evictRoomIfEmpty(r)
	}
}

// ── Live SpaceACLEpoch / Team / Role / Session Revocation Subscriptions ───────

func (e *Engine) subscribeInvalidations(ctx context.Context) {
	if e.broker == nil {
		return
	}
	addSub := func(channel string, handler func([]byte)) {
		unsub, err := e.broker.Subscribe(ctx, channel, func(_ context.Context, payload []byte) {
			handler(payload)
		})
		if err == nil && unsub != nil {
			e.subMu.Lock()
			e.brokerUnsubs = append(e.brokerUnsubs, unsub)
			e.subMu.Unlock()
		}
	}

	addSub(aclInvalidChannel, func(raw []byte) {
		var msg struct {
			SpaceID string `json:"spaceId"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.SpaceID != "" {
			e.reevaluateRooms(msg.SpaceID, "")
		} else {
			e.reevaluateRooms("", "")
		}
	})
	addSub(locksInvalidChannel, func(raw []byte) {
		var msg struct {
			SpaceID string `json:"spaceId"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.SpaceID != "" {
			e.reevaluateRooms(msg.SpaceID, "")
		}
	})
	addSub(teamsInvalidChannel, func(_ []byte) {
		e.reevaluateRooms("", "")
	})
	addSub(rbacInvalidChannel, func(_ []byte) {
		e.reevaluateRooms("", "")
	})
	addSub(sessionRevokedChan, func(raw []byte) {
		var msg struct {
			AccountID string `json:"accountId"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.AccountID != "" {
			e.revokeAccountConnections(msg.AccountID)
		}
	})
	addSub("collab:external-version:v1", func(raw []byte) {
		var msg struct {
			SpaceID   string `json:"spaceId"`
			NodeID    string `json:"nodeId"`
			Source    string `json:"source"`
			VersionNo int64  `json:"versionNo"`
			BlobHash  string `json:"blobHash"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.SpaceID != "" && msg.NodeID != "" &&
			msg.Source != "collab_auto" && msg.Source != "collab_milestone" {
			nCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = e.NotifyExternalVersion(nCtx, msg.SpaceID, msg.NodeID, msg.VersionNo, msg.BlobHash)
		}
	})
}

func (e *Engine) reevaluateRooms(spaceIDFilter, accountFilter string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	e.roomsMu.Lock()
	rooms := make([]*collabRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		if spaceIDFilter == "" || r.spaceID == spaceIDFilter {
			rooms = append(rooms, r)
		}
	}
	e.roomsMu.Unlock()

	for _, r := range rooms {
		r.mu.Lock()
		peers := make([]*roomPeer, 0, len(r.peers))
		for _, p := range r.peers {
			if accountFilter == "" || p.accountID == accountFilter {
				peers = append(peers, p)
			}
		}
		r.mu.Unlock()

		for _, p := range peers {
			actor := api.Actor{AccountID: p.accountID, SuperAdmin: p.superAdmin}
			node, dec, canEdit, _, err := e.evaluateAccess(ctx, r.spaceID, r.nodeID, actor)
			if err != nil {
				if errors.Is(err, api.ErrForbidden) || errors.Is(err, api.ErrNotFound) {
					p.canWrite.Store(false)
					p.trySend(api.WireFrame{
						Control: &api.ControlMessage{Type: "acl_revoked", Reason: "access_revoked"},
					})
					p.trySend(api.WireFrame{Close: wsCloseAccessRevoked, Reason: "access revoked"})
					p.closeSend()
				}
				continue
			}
			allowWrite := canEdit
			if allowWrite {
				if guardErr := e.checkWritableGuards(ctx, r.spaceID, r.nodeID, node, dec, actor); guardErr != nil {
					allowWrite = false
				}
			}
			prev := p.canWrite.Swap(allowWrite)
			if prev != allowWrite {
				ro := !allowWrite
				p.trySend(api.WireFrame{
					Control: &api.ControlMessage{
						Type:     "acl_updated",
						ReadOnly: &ro,
						Reason:   "permission_changed",
					},
				})
			}
		}
	}
}

func (e *Engine) revokeAccountConnections(accountID string) {
	e.roomsMu.Lock()
	rooms := make([]*collabRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		rooms = append(rooms, r)
	}
	e.roomsMu.Unlock()

	for _, r := range rooms {
		r.mu.Lock()
		for _, p := range r.peers {
			if p.accountID == accountID {
				p.canWrite.Store(false)
				p.trySend(api.WireFrame{Close: wsCloseAccessRevoked, Reason: "session revoked"})
				p.closeSend()
			}
		}
		r.mu.Unlock()
	}
}

func (e *Engine) publishRoomPresence(ctx context.Context, r *collabRoom) {
	if e.realtime == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"spaceId":      r.spaceID,
		"nodeId":       r.nodeID,
		"modality":     r.modality,
		"participants": r.snapshotPresence(),
	})
	if err != nil {
		return
	}
	_ = e.realtime.PublishRoom(ctx, "doc:"+r.spaceID+":"+r.nodeID, "collab.presence", payload)
}

func (e *Engine) roomParticipantCount(key string) int {
	e.roomsMu.Lock()
	r := e.rooms[key]
	e.roomsMu.Unlock()
	if r == nil {
		return 0
	}
	r.mu.Lock()
	n := len(r.peers)
	r.mu.Unlock()
	return n
}

// ── Ticket Storage (RemoteCache -> Local Map Fallback) ────────────────────────

func (e *Engine) storeTicket(ctx context.Context, token string, tkt collabTicket) {
	if e.cacheRouter != nil {
		if cs := e.cacheRouter.For(OwnerID); cs != nil {
			if b, mErr := json.Marshal(tkt); mErr == nil {
				if err := cs.Set(ctx, ticketCachePrefix+token, b, ticketTTL); err == nil {
					return
				}
			}
		}
	}
	e.ticketsMu.Lock()
	now := e.nowMillis()
	if len(e.tickets) > 2048 {
		for k, v := range e.tickets {
			if v.ExpiresAt <= now {
				delete(e.tickets, k)
			}
		}
	}
	e.tickets[token] = tkt
	e.ticketsMu.Unlock()
}

func (e *Engine) consumeTicket(ctx context.Context, token string) (collabTicket, bool) {
	if token == "" {
		return collabTicket{}, false
	}
	if e.cacheRouter != nil {
		if cs := e.cacheRouter.For(OwnerID); cs != nil {
			key := ticketCachePrefix + token
			if raw, ok, gErr := cs.Get(ctx, key); gErr == nil && ok {
				_ = cs.Delete(ctx, key)
				var tkt collabTicket
				if json.Unmarshal(raw, &tkt) == nil {
					return tkt, true
				}
			}
		}
	}
	e.ticketsMu.Lock()
	tkt, ok := e.tickets[token]
	if ok {
		delete(e.tickets, token)
	}
	e.ticketsMu.Unlock()
	return tkt, ok
}

// ── Wire Framing Helpers ──────────────────────────────────────────────────────

func wrapRawSync(syncPayload []byte) []byte {
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgSync)
	out := enc.Bytes()
	res := make([]byte, len(out)+len(syncPayload))
	copy(res, out)
	copy(res[len(out):], syncPayload)
	return res
}

func wrapSyncStep2(updateV1 []byte) []byte {
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgSync)
	enc.WriteVarUint(ysync.MsgSyncStep2)
	enc.WriteVarBytes(updateV1)
	return enc.Bytes()
}

func wrapSyncUpdate(updateV1 []byte) []byte {
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgSync)
	enc.WriteVarUint(ysync.MsgUpdate)
	enc.WriteVarBytes(updateV1)
	return enc.Bytes()
}

func formatSeq(seq int64) string {
	return strconv.FormatInt(seq, 10)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}
