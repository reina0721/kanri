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
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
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
	// yjsMsgEpochSync carries an explicit SpaceACLEpoch fence before the standard Yjs sync payload:
	// [varUint(2), varUint(aclEpoch), syncType, payload...].
	yjsMsgEpochSync = 2

	maxSeedBytes          = int64(4 << 20)
	maxAwarenessBytes     = 64 << 10
	maxPendingCRDTItems   = 100_000
	maxBufferedWALUpdates = 64
	maxEpochEvalRetries   = 6
	maxJoinAttempts       = 8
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

var errRoomEvicted = errors.New("collab room evicted")

type peerState uint8

const (
	peerStateWritable peerState = iota
	peerStateReadOnly
	peerStateFenced
	peerStateEvicted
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
	SpaceID           string   `json:"spaceId"`
	NodeID            string   `json:"nodeId"`
	Modality          string   `json:"modality"`
	AccountID         string   `json:"accountId"`
	SuperAdmin        bool     `json:"superAdmin"`
	ReadOnly          bool     `json:"readOnly"`
	OfflineCacheAllow bool     `json:"offlineCacheAllow"`
	ExpiresAt         int64    `json:"expiresAt"`
	ACLEpoch          int64    `json:"aclEpoch,omitempty"`
	Scopes            []string `json:"scopes,omitempty"`
	AllowedSpaces     []string `json:"allowedSpaces,omitempty"`
}

type brokerRoomFrame struct {
	OriginNode string `json:"originNode"`
	SenderID   string `json:"senderId"`
	Kind       string `json:"kind"` // "update" | "awareness" | "reconcile"
	DataB64    string `json:"dataB64"`
	VersionNo  int64  `json:"versionNo,omitempty"`
	ACLEpoch   int64  `json:"aclEpoch,omitempty"`
}

type roomPeer struct {
	engine      *Engine
	room        *collabRoom
	id          string
	accountID   string
	superAdmin  bool
	scopes      []string
	allowedSpc  map[string]struct{}
	connectedAt int64
	lastSeenAt  atomic.Int64
	canWrite    atomic.Bool
	aclEpoch    atomic.Int64

	// Protected by room.mu:
	state             peerState
	verifiedEpoch     int64
	verifiedEvalSeq   uint64
	notifiedEpoch     int64
	lastNotifiedWrite bool
	missedBroadcast   bool

	// Protected by sendMu (lock rank 6):
	sendMu           sync.Mutex
	sendClosed       bool
	lastSentACLEpoch int64
	lastSentEvalSeq  uint64
	send             chan api.WireFrame
}

func (p *roomPeer) SpaceID() string   { return p.room.spaceID }
func (p *roomPeer) NodeID() string    { return p.room.nodeID }
func (p *roomPeer) AccountID() string { return p.accountID }
func (p *roomPeer) Modality() string  { return p.room.modality }
func (p *roomPeer) CanWrite() bool    { return p.canWrite.Load() }
func (p *roomPeer) ACLEpoch() int64   { return p.aclEpoch.Load() }
func (p *roomPeer) Frames() <-chan api.WireFrame {
	return p.send
}

func (p *roomPeer) actor() api.Actor {
	return api.Actor{
		AccountID:    p.accountID,
		SuperAdmin:   p.superAdmin,
		Scopes:       p.scopes,
		AllowedSpace: p.allowedSpc,
	}
}

func (p *roomPeer) isEvicted() bool {
	p.room.mu.Lock()
	defer p.room.mu.Unlock()
	return p.state == peerStateEvicted || p.room.peers[p.id] != p
}

// trySend enqueues a best-effort non-critical frame without ever racing with close(p.send).
func (p *roomPeer) trySend(frame api.WireFrame) bool {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.sendClosed {
		return false
	}
	select {
	case p.send <- frame:
		return true
	default:
		return false
	}
}

// sendACLUpdate enqueues a mandatory acl_updated control frame while enforcing
// monotonic (epoch, evalSeq) ordering under sendMu so a delayed older transition
// can never overwrite a newer permission state on the wire.
func (p *roomPeer) sendACLUpdate(epoch int64, evalSeq uint64, frame api.WireFrame) bool {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.sendClosed {
		return false
	}
	if epoch < p.lastSentACLEpoch || (epoch == p.lastSentACLEpoch && evalSeq < p.lastSentEvalSeq) {
		return false
	}
	p.lastSentACLEpoch = epoch
	p.lastSentEvalSeq = evalSeq
	select {
	case p.send <- frame:
		return true
	default:
	}
	p.makeRoomLocked(1)
	select {
	case p.send <- frame:
		return true
	default:
		return false
	}
}

// markInitialSynced advances the monotonic ACL control watermark to the snapshot
// about to be emitted in the WS "synced" frame and drops superseded pre-sync
// binary updates and obsolete acl_updated frames (<= epoch) already covered by
// the initial full-state snapshot.
func (p *roomPeer) markInitialSynced(epoch int64, evalSeq uint64) {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.sendClosed {
		return
	}
	if epoch > p.lastSentACLEpoch || (epoch == p.lastSentACLEpoch && evalSeq > p.lastSentEvalSeq) {
		p.lastSentACLEpoch = epoch
		p.lastSentEvalSeq = evalSeq
	}
	if len(p.send) == 0 {
		return
	}
	kept := make([]api.WireFrame, 0, len(p.send))
	for len(p.send) > 0 {
		f := <-p.send
		// Preserve mandatory revocation/close frames and any newer-epoch control transitions.
		if f.Close > 0 {
			kept = append(kept, f)
			continue
		}
		if f.Control != nil {
			if f.Control.Type == "acl_updated" && f.Control.ACLEpoch <= epoch {
				continue
			}
			kept = append(kept, f)
			continue
		}
		// Pre-sync binary updates are already included in the full CRDT initial snapshot.
	}
	for _, f := range kept {
		p.send <- f
	}
}

// evictAndClose atomically delivers revocation/close frames and closes p.send once.
func (p *roomPeer) evictAndClose(frames ...api.WireFrame) {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.sendClosed {
		return
	}
	if len(frames) > 0 {
		p.makeRoomLocked(len(frames))
		for _, f := range frames {
			select {
			case p.send <- f:
			default:
			}
		}
	}
	p.sendClosed = true
	close(p.send)
}

func framePriority(f api.WireFrame) int {
	if f.Close > 0 {
		return 3
	}
	if f.Control != nil {
		switch f.Control.Type {
		case "acl_revoked":
			return 3
		case "acl_updated":
			return 2
		default:
			return 1
		}
	}
	return 0
}

func (p *roomPeer) makeRoomLocked(need int) {
	free := cap(p.send) - len(p.send)
	if free >= need {
		return
	}
	toDrop := need - free
	kept := make([]api.WireFrame, 0, len(p.send))
	for len(p.send) > 0 {
		kept = append(kept, <-p.send)
	}
	// Evict lowest-priority frames first (binary=0, advisory control=1, acl_updated=2)
	// so spammy advisory frames can never push out mandatory ACL state transitions.
	for prio := 0; prio <= 2 && toDrop > 0; prio++ {
		next := kept[:0]
		for _, f := range kept {
			if toDrop > 0 && framePriority(f) == prio {
				toDrop--
				continue
			}
			next = append(next, f)
		}
		kept = next
	}
	if toDrop > 0 && len(kept) > 0 {
		if toDrop >= len(kept) {
			kept = kept[:0]
		} else {
			kept = kept[toDrop:]
		}
	}
	for _, f := range kept {
		p.send <- f
	}
}

func (p *roomPeer) InitialSyncFrames() ([][]byte, error) {
	frames, _, _, err := p.room.encodeInitialSync(p)
	return frames, err
}

// InitialSyncSnapshot atomically returns initial CRDT sync frames together with the
// peer's consistent (canWrite, aclEpoch) state under room.mu so the WS "synced" control
// frame never observes a torn read across concurrent ACL/lock invalidations.
func (p *roomPeer) InitialSyncSnapshot() ([][]byte, bool, int64, error) {
	return p.room.encodeInitialSync(p)
}

func (p *roomPeer) HandleBinary(ctx context.Context, frame []byte) {
	p.lastSeenAt.Store(p.engine.nowMillis())
	p.room.handlePeerBinary(ctx, p, frame)
}

func (p *roomPeer) HandleSpotlight(ctx context.Context, payload []byte) {
	if len(payload) == 0 || len(payload) > 8192 {
		return
	}
	p.room.mu.Lock()
	allowed := !p.room.evicted &&
		p.state != peerStateEvicted &&
		p.state != peerStateFenced &&
		p.room.peers[p.id] == p &&
		p.verifiedEpoch >= p.room.aclEpoch &&
		p.verifiedEvalSeq >= p.room.evalSeq
	p.room.mu.Unlock()
	if !allowed {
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

// Strict lock hierarchy (DAG, never acquire a lower rank while holding a higher rank):
//  1. collabRoom.checkpointMu (serializes CAS checkpoints & external version reconcile)
//  2. collabRoom.walFlushMu   (serializes WAL datastore writes & checkpoint WAL pruning)
//  3. Engine.roomsMu          (protects Engine.rooms and Engine.spaceEpochFloor)
//  4. collabRoom.mu           (protects CRDT doc, aclEpoch, evalSeq, docGen, peers, evicted)
//  5. collabRoom.walMu        (protects pendingV1, walTimers, walFlushedSeq, walStopped)
//  6. roomPeer.sendMu         (protects outbound peer channel and sendClosed)
//
// External ports (ACL, Metadata, Blobs, VersionWriter, Broker, Datastore) are NEVER
// called while holding locks 3, 4, 5, or 6.
type collabRoom struct {
	key      string
	spaceID  string
	nodeID   string
	modality string
	engine   *Engine

	ctx    context.Context
	cancel context.CancelFunc
	bgWG   sync.WaitGroup

	checkpointMu sync.Mutex // rank 1
	walFlushMu   sync.Mutex // rank 2

	mu            sync.Mutex // rank 4
	doc           *crdt.Doc
	docGen        uint64
	baseVersionNo int64
	baseBlobHash  string
	dirty         bool
	aclEpoch      int64
	evalSeq       uint64
	lastAccessMs  int64
	lastActorID   string
	activeActors  map[string]struct{}
	peers         map[string]*roomPeer
	evicted       bool

	unsubOnce   sync.Once
	unsubscribe func()

	walMu         sync.Mutex // rank 5
	pendingV1     [][]byte
	pendingActor  string
	walFlushedSeq int64
	walTimer      *time.Timer
	idleTimer     *time.Timer
	walStopped    bool
}

func (r *collabRoom) unsubscribeOnce() {
	r.unsubOnce.Do(func() {
		if r.unsubscribe != nil {
			r.unsubscribe()
		}
	})
}

// fenceEpochLocked advances the room's monotonic ACL epoch fence and immediately
// fences all writable peers verified at an older epoch or evalSeq.
// Caller MUST hold r.mu (rank 4).
func (r *collabRoom) fenceEpochLocked(newEpoch int64, bumpEvalSeq bool) (int64, uint64) {
	if newEpoch > r.aclEpoch {
		r.aclEpoch = newEpoch
	}
	if bumpEvalSeq {
		r.evalSeq++
	}
	for _, p := range r.peers {
		if p.state == peerStateWritable && (p.verifiedEpoch < r.aclEpoch || p.verifiedEvalSeq < r.evalSeq) {
			p.state = peerStateFenced
			p.canWrite.Store(false)
		}
	}
	return r.aclEpoch, r.evalSeq
}

type roomLoadCall struct {
	done chan struct{}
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

	roomsMu         sync.Mutex // rank 3
	rooms           map[string]*collabRoom
	loadingRooms    map[string]*roomLoadCall
	spaceEpochFloor map[string]int64

	subMu        sync.Mutex
	brokerUnsubs []func()
	draining     atomic.Bool
}

func New(d Deps) *Engine {
	return &Engine{
		handle:          d.Handle,
		acl:             d.ACL,
		policyEval:      d.PolicyEval,
		metadata:        d.Metadata,
		versionWriter:   d.VersionWriter,
		blobs:           d.Blobs,
		locks:           d.Locks,
		retention:       d.Retention,
		broker:          d.Broker,
		realtime:        d.Realtime,
		cacheRouter:     d.CacheRouter,
		runtimeCfg:      d.RuntimeCfg,
		clock:           d.Clock,
		logger:          d.Logger,
		nodeID:          randomHex(8),
		tickets:         make(map[string]collabTicket),
		rooms:           make(map[string]*collabRoom),
		loadingRooms:    make(map[string]*roomLoadCall),
		spaceEpochFloor: make(map[string]int64),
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
	e.draining.Store(true)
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
		r.mu.Lock()
		r.evicted = true
		r.mu.Unlock()
		rooms = append(rooms, r)
	}
	e.rooms = make(map[string]*collabRoom)
	e.roomsMu.Unlock()
	for _, r := range rooms {
		r.stopTimersAndWait()
		r.unsubscribeOnce()
		r.mu.Lock()
		peers := make([]*roomPeer, 0, len(r.peers))
		for _, p := range r.peers {
			p.state = peerStateEvicted
			p.canWrite.Store(false)
			peers = append(peers, p)
		}
		r.peers = make(map[string]*roomPeer)
		r.mu.Unlock()
		for _, p := range peers {
			p.evictAndClose()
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
		// Best-effort shutdown checkpoint; dirty WAL remains persisted if CAS commit fails.
		_, _ = e.checkpointRoom(drainCtx, r, "collab_auto", "Server shutdown checkpoint", false)
		r.mu.Lock()
		peers := make([]*roomPeer, 0, len(r.peers))
		for _, p := range r.peers {
			p.state = peerStateEvicted
			p.canWrite.Store(false)
			peers = append(peers, p)
		}
		r.peers = make(map[string]*roomPeer)
		r.mu.Unlock()
		for _, p := range peers {
			p.evictAndClose(api.WireFrame{Close: 1001, Reason: "server shutting down"})
		}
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

func (e *Engine) readSpaceACLEpoch(ctx context.Context, spaceID string) (int64, error) {
	if e.acl == nil {
		return 0, api.ErrUnavailable
	}
	ep, err := e.acl.SpaceACLEpoch(ctx, spaceID)
	if err != nil {
		return 0, api.ErrUnavailable
	}
	e.roomsMu.Lock()
	floor := e.spaceEpochFloor[spaceID]
	if ep > floor {
		e.spaceEpochFloor[spaceID] = ep
		floor = ep
	}
	e.roomsMu.Unlock()
	if ep < floor {
		// ACL store returned an epoch behind our known monotonic floor (e.g. stale L1 hotcache).
		// Retry once forcing a fresh primary read before failing closed.
		freshEp, freshErr := e.acl.SpaceACLEpoch(hotcache.WithFreshReads(ctx), spaceID)
		if freshErr != nil {
			return 0, api.ErrUnavailable
		}
		e.roomsMu.Lock()
		floor = e.spaceEpochFloor[spaceID]
		if freshEp > floor {
			e.spaceEpochFloor[spaceID] = freshEp
			floor = freshEp
		}
		e.roomsMu.Unlock()
		if freshEp < floor {
			return 0, api.ErrStaleEpoch
		}
		return freshEp, nil
	}
	return ep, nil
}

func (e *Engine) spaceFloor(spaceID string) int64 {
	e.roomsMu.Lock()
	defer e.roomsMu.Unlock()
	return e.spaceEpochFloor[spaceID]
}

func (e *Engine) advanceSpaceFloor(spaceID string, epoch int64) int64 {
	e.roomsMu.Lock()
	defer e.roomsMu.Unlock()
	if epoch > e.spaceEpochFloor[spaceID] {
		e.spaceEpochFloor[spaceID] = epoch
	}
	return e.spaceEpochFloor[spaceID]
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

// evaluateAccessWithEpoch performs a seqlock-style double-read of SpaceACLEpoch around
// ACL evaluation so the returned capability decision is consistent with a single stable epoch.
func (e *Engine) evaluateAccessWithEpoch(ctx context.Context, spaceID, nodeID string, actor api.Actor) (NodeDetail, ACLDecision, bool, bool, int64, error) {
	evalCtx := ctx
	for attempt := 0; attempt < maxEpochEvalRetries; attempt++ {
		ep1, err := e.readSpaceACLEpoch(evalCtx, spaceID)
		if err != nil {
			return NodeDetail{}, ACLDecision{}, false, false, 0, err
		}
		node, dec, canEdit, canDownload, err := e.evaluateAccess(evalCtx, spaceID, nodeID, actor)
		if err != nil {
			return NodeDetail{}, ACLDecision{}, false, false, ep1, err
		}
		ep2, err := e.readSpaceACLEpoch(evalCtx, spaceID)
		if err != nil {
			return NodeDetail{}, ACLDecision{}, false, false, ep1, err
		}
		if ep2 == ep1 {
			return node, dec, canEdit, canDownload, ep2, nil
		}
		// Epoch advanced mid-evaluation; bypass L1 hotcache on retry so rules stay consistent.
		evalCtx = hotcache.WithFreshReads(ctx)
	}
	// Epoch kept advancing continuously across all retries: fail completely closed.
	return NodeDetail{}, ACLDecision{}, false, false, 0, api.ErrStaleEpoch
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
	freshCtx := hotcache.WithFreshReads(ctx)
	node, dec, canEdit, canDownload, aclEpoch, err := e.evaluateAccessWithEpoch(freshCtx, spaceID, nodeID, actor)
	if err != nil {
		return api.Session{}, err
	}
	readOnly := !canEdit || !actor.ScopeAllowed("files:write")
	if !readOnly {
		if guardErr := e.checkWritableGuards(freshCtx, spaceID, nodeID, node, dec, actor); guardErr != nil {
			if errors.Is(guardErr, api.ErrLockConflict) || errors.Is(guardErr, api.ErrRetentionBlocked) || errors.Is(guardErr, api.ErrApprovalRequired) {
				readOnly = true
			} else {
				return api.Session{}, guardErr
			}
		}
	}
	// Re-verify epoch didn't advance during writable guard evaluation; if it did, fail closed to fresh eval.
	if postEp, epErr := e.readSpaceACLEpoch(freshCtx, spaceID); epErr != nil {
		return api.Session{}, epErr
	} else if postEp > aclEpoch {
		node, dec, canEdit, canDownload, aclEpoch, err = e.evaluateAccessWithEpoch(freshCtx, spaceID, nodeID, actor)
		if err != nil {
			return api.Session{}, err
		}
		readOnly = !canEdit || !actor.ScopeAllowed("files:write")
		if !readOnly {
			if guardErr := e.checkWritableGuards(freshCtx, spaceID, nodeID, node, dec, actor); guardErr != nil {
				if errors.Is(guardErr, api.ErrLockConflict) || errors.Is(guardErr, api.ErrRetentionBlocked) || errors.Is(guardErr, api.ErrApprovalRequired) {
					readOnly = true
				} else {
					return api.Session{}, guardErr
				}
			}
		}
	}

	key := docRecordID(spaceID, nodeID)
	participants := e.roomParticipantCount(key)
	if participants >= cfg.MaxRoomParticipants {
		return api.Session{}, api.ErrRoomFull
	}

	modality := materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, requestedModality)
	if activeModality := e.activeRoomModality(key); activeModality != "" {
		modality = activeModality
	}
	offlineAllow := cfg.AllowOfflineIndexedDB && canDownload

	var allowedSpaces []string
	if len(actor.AllowedSpace) > 0 {
		allowedSpaces = make([]string, 0, len(actor.AllowedSpace))
		for sp := range actor.AllowedSpace {
			allowedSpaces = append(allowedSpaces, sp)
		}
		slices.Sort(allowedSpaces)
	}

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
		ACLEpoch:          aclEpoch,
		Scopes:            slices.Clone(actor.Scopes),
		AllowedSpaces:     allowedSpaces,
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
		ACLEpoch:          aclEpoch,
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

	var allowedMap map[string]struct{}
	if len(tkt.AllowedSpaces) > 0 {
		allowedMap = make(map[string]struct{}, len(tkt.AllowedSpaces))
		for _, sp := range tkt.AllowedSpaces {
			allowedMap[sp] = struct{}{}
		}
	}
	actor := api.Actor{
		AccountID:    tkt.AccountID,
		SuperAdmin:   tkt.SuperAdmin,
		Scopes:       slices.Clone(tkt.Scopes),
		AllowedSpace: allowedMap,
	}

	canWrite := !tkt.ReadOnly
	effectiveEpoch := tkt.ACLEpoch

	reevalForEpoch := func() (bool, int64, error) {
		freshCtx := hotcache.WithFreshReads(ctx)
		node, dec, canEdit, _, evalEp, evalErr := e.evaluateAccessWithEpoch(freshCtx, spaceID, nodeID, actor)
		if evalErr != nil {
			if errors.Is(evalErr, api.ErrNotFound) {
				return false, 0, api.ErrForbidden
			}
			return false, 0, evalErr
		}
		allowWrite := canEdit && actor.ScopeAllowed("files:write")
		if allowWrite {
			if guardErr := e.checkWritableGuards(freshCtx, spaceID, nodeID, node, dec, actor); guardErr != nil {
				if errors.Is(guardErr, api.ErrLockConflict) || errors.Is(guardErr, api.ErrRetentionBlocked) || errors.Is(guardErr, api.ErrApprovalRequired) {
					allowWrite = false
				} else {
					return false, 0, guardErr
				}
			}
		}
		return allowWrite, evalEp, nil
	}

	// Pre-room epoch check: if SpaceACLEpoch already advanced since CreateSession minted
	// the ticket, re-evaluate live permissions before admitting the peer.
	liveEpoch, epErr := e.readSpaceACLEpoch(hotcache.WithFreshReads(ctx), spaceID)
	if epErr != nil {
		return nil, epErr
	}
	if liveEpoch > effectiveEpoch {
		var err error
		canWrite, effectiveEpoch, err = reevalForEpoch()
		if err != nil {
			return nil, err
		}
	} else if canWrite && e.locks != nil {
		chk, lockErr := e.locks.CheckWriteAllowed(hotcache.WithFreshReads(ctx), spaceID, nodeID, actor.AccountID)
		if lockErr != nil {
			return nil, api.ErrUnavailable
		}
		if !chk.Allowed {
			canWrite = false
		}
	}

	for attempt := 0; attempt < maxJoinAttempts; attempt++ {
		if e.draining.Load() {
			return nil, api.ErrUnavailable
		}
		room, err := e.getOrLoadRoom(ctx, spaceID, nodeID, tkt.Modality)
		if err != nil {
			return nil, err
		}

		curLiveEpoch, epErr := e.readSpaceACLEpoch(hotcache.WithFreshReads(ctx), spaceID)
		if epErr != nil {
			return nil, epErr
		}

		e.roomsMu.Lock()
		room.mu.Lock()
		if e.draining.Load() {
			room.mu.Unlock()
			e.roomsMu.Unlock()
			return nil, api.ErrUnavailable
		}
		if room.evicted || e.rooms[room.key] != room {
			// Room was evicted concurrently while we loaded it; retry cleanly.
			room.mu.Unlock()
			e.roomsMu.Unlock()
			continue
		}
		targetEpoch := max(room.aclEpoch, curLiveEpoch, e.spaceEpochFloor[spaceID])
		roomEpochAdvanced := targetEpoch > room.aclEpoch
		if roomEpochAdvanced {
			room.fenceEpochLocked(targetEpoch, true)
		}
		roomEpoch := room.aclEpoch
		if effectiveEpoch < roomEpoch {
			// SpaceACLEpoch advanced during handshake/room-load window; never admit with stale ACL.
			room.mu.Unlock()
			e.roomsMu.Unlock()
			if roomEpochAdvanced {
				e.reevaluateRoomsWithCtx(ctx, spaceID, roomEpoch, "")
			}
			canWrite, effectiveEpoch, err = reevalForEpoch()
			if err != nil {
				return nil, err
			}
			continue
		}
		if len(room.peers) >= cfg.MaxRoomParticipants {
			room.mu.Unlock()
			e.roomsMu.Unlock()
			return nil, api.ErrRoomFull
		}

		now := e.nowMillis()
		st := peerStateReadOnly
		if canWrite {
			st = peerStateWritable
		}
		peer := &roomPeer{
			engine:            e,
			room:              room,
			id:                randomHex(12),
			accountID:         tkt.AccountID,
			superAdmin:        tkt.SuperAdmin,
			scopes:            slices.Clone(tkt.Scopes),
			allowedSpc:        allowedMap,
			connectedAt:       now,
			state:             st,
			verifiedEpoch:     effectiveEpoch,
			verifiedEvalSeq:   room.evalSeq,
			notifiedEpoch:     roomEpoch,
			lastNotifiedWrite: canWrite,
			send:              make(chan api.WireFrame, 128),
		}
		peer.lastSeenAt.Store(now)
		peer.canWrite.Store(canWrite)
		peer.aclEpoch.Store(roomEpoch)

		room.peers[peer.id] = peer
		room.lastAccessMs = now
		room.mu.Unlock()
		e.roomsMu.Unlock()

		// Linearizability barrier: re-read SpaceACLEpoch with fresh primary read AFTER peer
		// is visible in room.peers. Closes the window between ACL commit, broker broadcast,
		// L1 cache invalidation, and room.peers insertion. Also settles existing room peers
		// whenever this join advanced room.aclEpoch on delayed pubsub.
		postEpoch, postErr := e.readSpaceACLEpoch(hotcache.WithFreshReads(ctx), spaceID)
		if postErr != nil {
			e.leaveRoom(room, peer)
			return nil, api.ErrUnavailable
		}
		needsPostReeval := postEpoch > effectiveEpoch || roomEpochAdvanced
		if !needsPostReeval && peer.CanWrite() && e.locks != nil {
			chk, lErr := e.locks.CheckWriteAllowed(hotcache.WithFreshReads(ctx), spaceID, nodeID, actor.AccountID)
			if lErr != nil {
				e.leaveRoom(room, peer)
				return nil, api.ErrUnavailable
			}
			if !chk.Allowed {
				needsPostReeval = true
			}
		}
		if needsPostReeval {
			e.reevaluateRoomsWithCtx(ctx, spaceID, max(postEpoch, roomEpoch), "")
		}
		if peer.isEvicted() {
			return nil, api.ErrForbidden
		}

		e.publishRoomPresence(ctx, room)
		return peer, nil
	}
	return nil, api.ErrUnavailable
}

func (e *Engine) ListRoomPresence(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.PeerPresence, error) {
	if _, _, _, _, err := e.evaluateAccess(hotcache.WithFreshReads(ctx), spaceID, nodeID, actor); err != nil {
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
	freshCtx := hotcache.WithFreshReads(ctx)
	node, dec, canEdit, _, actorEpoch, err := e.evaluateAccessWithEpoch(freshCtx, spaceID, nodeID, actor)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	if !canEdit {
		return api.ArchiveResult{}, api.ErrForbidden
	}
	if err := e.checkWritableGuards(freshCtx, spaceID, nodeID, node, dec, actor); err != nil {
		return api.ArchiveResult{}, err
	}
	modality := materializer.InferModality(node.Name, node.PreviewKind, node.MIMEType, "")
	if strings.TrimSpace(changeNote) == "" {
		changeNote = "Collaborative milestone"
	}
	for attempt := 0; attempt < maxJoinAttempts; attempt++ {
		if e.draining.Load() {
			return api.ArchiveResult{}, api.ErrUnavailable
		}
		room, err := e.getOrLoadRoom(ctx, spaceID, nodeID, modality)
		if err != nil {
			return api.ArchiveResult{}, err
		}
		// Re-verify epoch before committing milestone in case caller lost edit rights concurrently.
		if liveEpoch, epErr := e.readSpaceACLEpoch(freshCtx, spaceID); epErr != nil {
			return api.ArchiveResult{}, epErr
		} else if liveEpoch > actorEpoch {
			e.reevaluateRoom(freshCtx, room, liveEpoch, "")
			n2, d2, canEdit2, _, newEp, err2 := e.evaluateAccessWithEpoch(freshCtx, spaceID, nodeID, actor)
			if err2 != nil {
				return api.ArchiveResult{}, err2
			}
			if !canEdit2 {
				return api.ArchiveResult{}, api.ErrForbidden
			}
			if gErr := e.checkWritableGuards(freshCtx, spaceID, nodeID, n2, d2, actor); gErr != nil {
				return api.ArchiveResult{}, gErr
			}
			actorEpoch = newEp
		}

		room.flushWAL(ctx)
		room.mu.Lock()
		evicted := room.evicted
		if !evicted {
			room.lastActorID = actor.AccountID
		}
		room.mu.Unlock()
		if evicted {
			continue
		}
		res, err := e.checkpointRoom(ctx, room, "collab_milestone", changeNote, true)
		if errors.Is(err, errRoomEvicted) {
			continue
		}
		if err != nil {
			return api.ArchiveResult{}, err
		}
		return res, nil
	}
	return api.ArchiveResult{}, api.ErrUnavailable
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
// into any loaded collab room so there is zero split-brain.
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
	room.checkpointMu.Lock()
	defer room.checkpointMu.Unlock()

	room.mu.Lock()
	if room.evicted || (room.baseVersionNo >= versionNo && room.baseBlobHash == blobHash) {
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
	var compactedV1 []byte
	var roomEpoch int64
	var reconciled bool

	room.walFlushMu.Lock()
	room.mu.Lock()
	if !room.evicted && (room.baseVersionNo < versionNo || room.baseBlobHash != blobHash) {
		svBefore := crdt.EncodeStateVectorV1(room.doc)
		materializer.ReconcileExternalBytes(room.doc, room.modality, raw)
		// State vector encoded from room.doc above is always valid V1.
		sv, _ := crdt.DecodeStateVectorV1(svBefore)
		delta := crdt.EncodeStateAsUpdateV1(room.doc, sv)
		if len(delta) > 0 {
			diffFrame = wrapSyncUpdate(delta)
		}
		compactedV1 = crdt.EncodeStateAsUpdateV1(room.doc, nil)
		room.docGen++
		room.baseVersionNo = versionNo
		room.baseBlobHash = blobHash
		room.dirty = false
		room.activeActors = make(map[string]struct{})
		roomEpoch = room.aclEpoch
		reconciled = true
		room.walMu.Lock()
		room.pendingV1 = nil
		if room.walTimer != nil {
			if room.walTimer.Stop() {
				room.bgWG.Done()
			}
			room.walTimer = nil
		}
		room.walMu.Unlock()
	}
	room.mu.Unlock()

	if reconciled {
		if st, dsErr := e.ds(); dsErr == nil {
			now := e.nowMillis()
			var cur CollabDocRecord
			found, _ := st.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("_id", room.key), &cur, datastore.WithOnePrimaryRead())
			upTo := cur.LastSeq
			if !found {
				upTo = 0
			}
			// Best-effort DB reconciliation; authoritative spaces version is already committed.
			_, _ = st.Collection(colCollabDocs).FindOneAndUpdate(
				ctx,
				datastore.Eq("_id", room.key),
				datastore.NewUpdate().
					SetOnInsert("_id", room.key).
					SetOnInsert("spaceId", room.spaceID).
					SetOnInsert("nodeId", room.nodeID).
					SetOnInsert("modality", room.modality).
					Set("baseVersionNo", versionNo).
					Set("baseBlobHash", blobHash).
					Set("compactedStateB64", base64.StdEncoding.EncodeToString(compactedV1)).
					Set("compactedUpToSeq", upTo).
					Set("dirty", false).
					Set("updatedAt", now),
				&cur,
				datastore.WithFAUUpsert(true),
			)
			if upTo > 0 {
				// Prune superseded pre-reconciliation WAL entries so reload never resurrects old edits.
				_, _ = st.Collection(colCollabUpdates).DeleteMany(
					ctx,
					datastore.And(
						datastore.Eq("spaceId", room.spaceID),
						datastore.Eq("nodeId", room.nodeID),
						datastore.Lte("seq", upTo),
					),
				)
			}
		}
	}
	room.walFlushMu.Unlock()

	if len(diffFrame) > 0 {
		room.broadcastBinary("", diffFrame, true)
		room.publishBroker(ctx, "", "reconcile", diffFrame, versionNo, roomEpoch)
	}
	return nil
}

// NotifySpaceACLEpoch immediately fences all active rooms in spaceID to newEpoch
// and re-evaluates peer permissions synchronously.
func (e *Engine) NotifySpaceACLEpoch(ctx context.Context, spaceID string, newEpoch int64) {
	if spaceID != "" && newEpoch > 0 {
		e.advanceSpaceFloor(spaceID, newEpoch)
	}
	e.reevaluateRoomsWithCtx(ctx, spaceID, newEpoch, "")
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
	var roomEpoch int64
	updated := false
	flushNow := false
	room.mu.Lock()
	if !room.evicted {
		svBefore := crdt.EncodeStateVectorV1(room.doc)
		updated = materializer.UpdateTaskCheckboxInDoc(room.doc, blockRef, checked)
		if updated {
			// State vector encoded from room.doc above is always valid V1.
			sv, _ := crdt.DecodeStateVectorV1(svBefore)
			deltaV1 = crdt.EncodeStateAsUpdateV1(room.doc, sv)
			room.docGen++
			room.dirty = true
			room.lastActorID = actorAccountID
			room.lastAccessMs = e.nowMillis()
			roomEpoch = room.aclEpoch
			if actorAccountID != "" {
				room.activeActors[actorAccountID] = struct{}{}
			}
			if len(deltaV1) > 0 {
				flushNow = room.enqueueWALLocked(actorAccountID, deltaV1)
				room.scheduleIdleCheckpointLocked()
			}
		}
	}
	room.mu.Unlock()

	if updated && len(deltaV1) > 0 {
		wire := wrapSyncUpdate(deltaV1)
		room.broadcastBinary("", wire, true)
		room.publishBroker(ctx, "", "update", deltaV1, 0, roomEpoch)
		if flushNow {
			fCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			room.flushWAL(fCtx)
		}
	}
	return updated, nil
}

// ── Room Lifecycle, Sync Protocol & Persistence ───────────────────────────────

func (e *Engine) getOrLoadRoom(ctx context.Context, spaceID, nodeID, modality string) (*collabRoom, error) {
	key := docRecordID(spaceID, nodeID)
	var loadCall *roomLoadCall
	var floorEpoch int64
	for {
		if e.draining.Load() {
			return nil, api.ErrUnavailable
		}
		e.roomsMu.Lock()
		if e.draining.Load() {
			e.roomsMu.Unlock()
			return nil, api.ErrUnavailable
		}
		if existing, ok := e.rooms[key]; ok {
			existing.mu.Lock()
			if !existing.evicted {
				existing.lastAccessMs = e.nowMillis()
				existing.mu.Unlock()
				e.roomsMu.Unlock()
				return existing, nil
			}
			existing.mu.Unlock()
		}
		if inflight, ok := e.loadingRooms[key]; ok {
			e.roomsMu.Unlock()
			select {
			case <-inflight.done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		loadCall = &roomLoadCall{done: make(chan struct{})}
		e.loadingRooms[key] = loadCall
		floorEpoch = e.spaceEpochFloor[spaceID]
		e.roomsMu.Unlock()
		break
	}
	loadCompleted := false
	defer func() {
		if !loadCompleted {
			e.roomsMu.Lock()
			if e.loadingRooms[key] == loadCall {
				delete(e.loadingRooms, key)
			}
			e.roomsMu.Unlock()
			close(loadCall.done)
		}
	}()

	liveEpoch := floorEpoch
	if e.acl != nil {
		if ep, epErr := e.readSpaceACLEpoch(hotcache.WithFreshReads(ctx), spaceID); epErr == nil && ep > liveEpoch {
			liveEpoch = ep
		}
	}

	doc := crdt.New(crdt.WithMaxPendingItems(maxPendingCRDTItems))
	var baseVer int64
	var baseHash string
	var dirty bool
	var lastActor string
	var lastWALSeq int64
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
	requestedModality := modality
	if foundDoc {
		switchedClean := false
		if !rec.Dirty && requestedModality != "" && rec.Modality != "" && rec.Modality != requestedModality && e.metadata != nil && e.blobs != nil {
			if node, nErr := e.metadata.GetNodeDetail(ctx, spaceID, nodeID); nErr == nil && node.Exists {
				var rawBytes []byte
				var readErr error
				if node.BlobHash != "" {
					rawBytes, _, readErr = e.blobs.ReadBounded(ctx, node.BlobHash, maxSeedBytes)
				}
				if readErr == nil {
					freshDoc := crdt.New(crdt.WithMaxPendingItems(maxPendingCRDTItems))
					materializer.SeedDocFromBytes(freshDoc, requestedModality, rawBytes)
					compacted := crdt.EncodeStateAsUpdateV1(freshDoc, nil)
					switchFilter := datastore.And(
						datastore.Eq("_id", key),
						datastore.Eq("dirty", false),
						datastore.Eq("baseVersionNo", rec.BaseVersionNo),
					)
					if rec.LastSeq > 0 {
						switchFilter = datastore.And(switchFilter, datastore.Eq("lastSeq", rec.LastSeq))
					}
					matched, uErr := st.Collection(colCollabDocs).UpdateOne(
						ctx,
						switchFilter,
						datastore.NewUpdate().
							Set("modality", requestedModality).
							Set("baseVersionNo", node.CurrentVersionNo).
							Set("baseBlobHash", node.BlobHash).
							Set("compactedStateB64", base64.StdEncoding.EncodeToString(compacted)).
							Set("compactedUpToSeq", rec.LastSeq).
							Set("updatedAt", e.nowMillis()),
					)
					if uErr == nil && matched > 0 {
						doc = freshDoc
						modality = requestedModality
						baseVer = node.CurrentVersionNo
						baseHash = node.BlobHash
						dirty = false
						lastActor = rec.LastActorID
						lastWALSeq = rec.LastSeq
						loadedFromPersisted = true
						switchedClean = true
					}
				}
			}
		}
		if !switchedClean {
			if rec.Modality != "" {
				modality = rec.Modality
			}
			baseVer = rec.BaseVersionNo
			baseHash = rec.BaseBlobHash
			dirty = rec.Dirty
			lastActor = rec.LastActorID
			lastWALSeq = rec.LastSeq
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
					if u.Seq > lastWALSeq {
						lastWALSeq = u.Seq
					}
					rawU, decErr := base64.StdEncoding.DecodeString(u.PayloadB64)
					if decErr != nil || len(rawU) == 0 {
						continue
					}
					if applyErr := crdt.ApplyUpdateV1(doc, rawU, "db-load"); applyErr == nil {
						loadedFromPersisted = true
					}
				}
			}
			if loadedFromPersisted {
				materializer.HydrateModalityFromLegacy(doc, modality)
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

	roomCtx, roomCancel := context.WithCancel(context.Background())
	room := &collabRoom{
		key:           key,
		spaceID:       spaceID,
		nodeID:        nodeID,
		modality:      modality,
		engine:        e,
		ctx:           roomCtx,
		cancel:        roomCancel,
		doc:           doc,
		baseVersionNo: baseVer,
		baseBlobHash:  baseHash,
		dirty:         dirty,
		aclEpoch:      liveEpoch,
		lastAccessMs:  e.nowMillis(),
		lastActorID:   lastActor,
		activeActors:  make(map[string]struct{}),
		peers:         make(map[string]*roomPeer),
		walFlushedSeq: lastWALSeq,
	}
	if e.broker != nil {
		unsub, subErr := e.broker.Subscribe(roomCtx, roomBrokerPrefix+key, func(_ context.Context, payload []byte) {
			room.handleBrokerMessage(payload)
		})
		if subErr == nil {
			room.unsubscribe = unsub
		}
	}

	e.roomsMu.Lock()
	if e.loadingRooms[key] == loadCall {
		delete(e.loadingRooms, key)
	}
	loadCompleted = true
	if e.draining.Load() {
		e.roomsMu.Unlock()
		close(loadCall.done)
		roomCancel()
		room.unsubscribeOnce()
		return nil, api.ErrUnavailable
	}
	if existing, ok := e.rooms[key]; ok {
		existing.mu.Lock()
		if !existing.evicted {
			existing.mu.Unlock()
			e.roomsMu.Unlock()
			close(loadCall.done)
			roomCancel()
			room.unsubscribeOnce()
			return existing, nil
		}
		existing.mu.Unlock()
	}
	if curFloor := e.spaceEpochFloor[spaceID]; curFloor > room.aclEpoch {
		room.aclEpoch = curFloor
	}
	e.rooms[key] = room
	e.roomsMu.Unlock()
	close(loadCall.done)

	e.enforceMemoryRoomCap(ctx)
	return room, nil
}

func (r *collabRoom) roomCtx() context.Context {
	if r != nil && r.ctx != nil {
		return r.ctx
	}
	return context.Background()
}

func (r *collabRoom) encodeInitialSync(peer *roomPeer) ([][]byte, bool, int64, error) {
	syncCtx, cancel := context.WithTimeout(r.roomCtx(), 5*time.Second)
	defer cancel()
	freshCtx := hotcache.WithFreshReads(syncCtx)

	for attempt := 0; attempt < maxEpochEvalRetries; attempt++ {
		liveEpoch, epErr := r.engine.readSpaceACLEpoch(freshCtx, r.spaceID)
		if epErr != nil {
			r.mu.Lock()
			evicted := r.evicted || peer.state == peerStateEvicted || r.peers[peer.id] != peer
			r.mu.Unlock()
			if evicted {
				return nil, false, 0, api.ErrForbidden
			}
			return nil, false, 0, epErr
		}

		r.mu.Lock()
		if r.evicted || peer.state == peerStateEvicted || r.peers[peer.id] != peer {
			r.mu.Unlock()
			return nil, false, 0, api.ErrForbidden
		}
		if r.engine.draining.Load() {
			r.mu.Unlock()
			return nil, false, 0, api.ErrUnavailable
		}
		epochAdvanced := false
		if liveEpoch > r.aclEpoch {
			r.fenceEpochLocked(liveEpoch, true)
			epochAdvanced = true
		}
		curRoomEpoch := r.aclEpoch
		curEvalSeq := r.evalSeq
		needsReeval := peer.state == peerStateFenced || peer.verifiedEpoch < curRoomEpoch || peer.verifiedEvalSeq < curEvalSeq
		if !epochAdvanced && !needsReeval {
			frames, canWrite, curEpoch := r.encodeInitialSyncLocked(peer)
			r.mu.Unlock()
			return frames, canWrite, curEpoch, nil
		}
		r.mu.Unlock()

		if epochAdvanced {
			r.engine.reevaluateRoom(freshCtx, r, curRoomEpoch, "")
		} else {
			r.engine.reevaluateSinglePeer(freshCtx, r, peer, curRoomEpoch)
		}

		r.mu.Lock()
		if r.evicted || peer.state == peerStateEvicted || r.peers[peer.id] != peer {
			r.mu.Unlock()
			return nil, false, 0, api.ErrForbidden
		}
		if r.engine.draining.Load() {
			r.mu.Unlock()
			return nil, false, 0, api.ErrUnavailable
		}
		if peer.state != peerStateFenced && peer.verifiedEpoch >= r.aclEpoch && peer.verifiedEvalSeq >= r.evalSeq {
			frames, canWrite, curEpoch := r.encodeInitialSyncLocked(peer)
			r.mu.Unlock()
			return frames, canWrite, curEpoch, nil
		}
		// Only retry if another epoch/invalidation superseded ours concurrently; otherwise
		// peer stayed fenced/unverified (e.g. transient ACL error), so fail closed immediately.
		advancedConcurrently := r.aclEpoch > curRoomEpoch || r.evalSeq > curEvalSeq
		r.mu.Unlock()
		if !advancedConcurrently {
			return nil, false, 0, api.ErrForbidden
		}
	}
	return nil, false, 0, api.ErrForbidden
}

// encodeInitialSyncLocked encodes initial CRDT sync frames for a peer verified at the
// room's current aclEpoch and evalSeq. Caller MUST hold r.mu (rank 4).
func (r *collabRoom) encodeInitialSyncLocked(peer *roomPeer) ([][]byte, bool, int64) {
	canWrite := peer.state == peerStateWritable && peer.verifiedEpoch >= r.aclEpoch && peer.verifiedEvalSeq >= r.evalSeq
	curEpoch := r.aclEpoch
	// Record what we are about to report in the WS "synced" control frame so settlePeerAtEpoch
	// always reconciles on any subsequent permission change, and prune obsolete pre-sync frames.
	peer.lastNotifiedWrite = canWrite
	peer.notifiedEpoch = curEpoch
	peer.missedBroadcast = false
	peer.markInitialSynced(curEpoch, r.evalSeq)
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
	return frames, canWrite, curEpoch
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

	hasExplicitEpoch := false
	var frameEpoch int64

	switch outerType {
	case yjsMsgSync, yjsMsgEpochSync:
		if outerType == yjsMsgEpochSync {
			rawEpoch, epErr := dec.ReadVarUint()
			if epErr != nil {
				return
			}
			hasExplicitEpoch = true
			frameEpoch = int64(rawEpoch)
		}
		rest := dec.RemainingBytes()
		syncType, payload, err := ysync.ReadSyncMessage(rest)
		if err != nil {
			return
		}
		switch syncType {
		case ysync.MsgSyncStep1:
			// Verify peer has not been revoked even if async broker invalidation is delayed
			// or L1 hotcache still holds a stale SpaceACLEpoch.
			freshCtx := hotcache.WithFreshReads(ctx)
			liveEpoch, epErr := r.engine.readSpaceACLEpoch(freshCtx, r.spaceID)
			if epErr != nil {
				return
			}
			r.mu.Lock()
			if r.evicted || r.engine.draining.Load() || peer.state == peerStateEvicted || r.peers[peer.id] != peer {
				r.mu.Unlock()
				return
			}
			epochAdvanced := false
			if liveEpoch > r.aclEpoch {
				r.fenceEpochLocked(liveEpoch, true)
				epochAdvanced = true
			}
			curRoomEpoch := r.aclEpoch
			needsReeval := peer.state == peerStateFenced || peer.verifiedEpoch < curRoomEpoch || peer.verifiedEvalSeq < r.evalSeq
			r.mu.Unlock()
			if epochAdvanced {
				r.engine.reevaluateRoom(freshCtx, r, curRoomEpoch, "")
			} else if needsReeval {
				r.engine.reevaluateSinglePeer(freshCtx, r, peer, curRoomEpoch)
			}

			r.mu.Lock()
			if r.evicted || peer.state == peerStateEvicted || peer.state == peerStateFenced || r.peers[peer.id] != peer || peer.verifiedEpoch < r.aclEpoch || peer.verifiedEvalSeq < r.evalSeq {
				r.mu.Unlock()
				return
			}
			replySync, err := ysync.EncodeSyncStep2(r.doc, rest)
			r.mu.Unlock()
			if err == nil && len(replySync) > 0 {
				peer.trySend(api.WireFrame{Binary: wrapRawSync(replySync)})
			}
		case ysync.MsgSyncStep2, ysync.MsgUpdate:
			if len(payload) == 0 {
				return
			}
			r.handlePeerWriteUpdate(ctx, peer, payload, hasExplicitEpoch, frameEpoch)
		}
	case yjsMsgAwareness:
		rest := dec.RemainingBytes()
		if len(rest) == 0 || len(frame) > maxAwarenessBytes {
			return
		}
		r.mu.Lock()
		allowed := !r.evicted &&
			peer.state != peerStateEvicted &&
			peer.state != peerStateFenced &&
			r.peers[peer.id] == peer &&
			peer.verifiedEpoch >= r.aclEpoch &&
			peer.verifiedEvalSeq >= r.evalSeq
		r.mu.Unlock()
		if !allowed {
			return
		}
		r.broadcastBinary(peer.id, slices.Clone(frame), false)
		r.publishBroker(ctx, peer.id, "awareness", frame, 0, 0)
	}
}

func (r *collabRoom) handlePeerWriteUpdate(ctx context.Context, peer *roomPeer, payload []byte, hasExplicitEpoch bool, frameEpoch int64) {
	// Capture the peer's epoch at frame arrival so an untagged legacy frame that entered
	// before a SpaceACLEpoch advance (e.g. revoke + re-grant) cannot cross into a newer epoch.
	entryEpoch := peer.ACLEpoch()

	// 1. Live SpaceACLEpoch probe outside r.mu with fresh primary read catches ACL changes
	// even before async broker pubsub arrives or when L1 hotcache still holds a stale epoch.
	freshCtx := hotcache.WithFreshReads(ctx)
	liveEpoch, epErr := r.engine.readSpaceACLEpoch(freshCtx, r.spaceID)
	if epErr != nil {
		peer.trySend(api.WireFrame{
			Control: &api.ControlMessage{
				Type:   "write_rejected",
				Reason: "acl_unavailable",
			},
		})
		return
	}

	// 2. Check epoch fence & peer state; if epoch advanced, fence room immediately and re-evaluate
	// the entire room so revoked passive viewers are evicted before any new edits are broadcast.
	r.mu.Lock()
	if r.evicted || r.engine.draining.Load() || peer.state == peerStateEvicted || r.peers[peer.id] != peer {
		r.mu.Unlock()
		return
	}
	epochAdvanced := false
	if liveEpoch > r.aclEpoch {
		r.fenceEpochLocked(liveEpoch, true)
		epochAdvanced = true
	}
	curRoomEpoch := r.aclEpoch
	needsReeval := peer.state == peerStateFenced || peer.verifiedEpoch < curRoomEpoch || peer.verifiedEvalSeq < r.evalSeq
	if needsReeval && peer.state == peerStateWritable {
		peer.state = peerStateFenced
		peer.canWrite.Store(false)
	}
	r.mu.Unlock()

	if epochAdvanced {
		r.engine.reevaluateRoom(freshCtx, r, curRoomEpoch, "")
	} else if needsReeval {
		r.engine.reevaluateSinglePeer(freshCtx, r, peer, curRoomEpoch)
	}

	// 3. Explicit stale or forged future epoch frames are unconditionally rejected (blocks in-flight & y-indexeddb replay).
	if hasExplicitEpoch && frameEpoch != curRoomEpoch {
		r.mu.Lock()
		latestEpoch := r.aclEpoch
		r.mu.Unlock()
		if frameEpoch != latestEpoch {
			peer.trySend(api.WireFrame{
				Control: &api.ControlMessage{
					Type:     "write_rejected",
					ACLEpoch: latestEpoch,
					Reason:   "stale_acl_epoch",
				},
			})
			return
		}
	}

	// 4. Atomic iron gate under r.mu: verify peer state, verified epoch/evalSeq, and frame epoch,
	// then apply CRDT update and enqueue WAL in the exact same critical section.
	var appliedEpoch int64
	flushNow := false

	r.mu.Lock()
	if r.evicted || r.engine.draining.Load() || peer.state == peerStateEvicted || r.peers[peer.id] != peer {
		r.mu.Unlock()
		return
	}
	if liveEpoch > r.aclEpoch {
		r.fenceEpochLocked(liveEpoch, true)
	}
	if peer.state != peerStateWritable || peer.verifiedEpoch < r.aclEpoch || peer.verifiedEvalSeq < r.evalSeq {
		curEp := r.aclEpoch
		r.mu.Unlock()
		peer.trySend(api.WireFrame{
			Control: &api.ControlMessage{
				Type:     "write_rejected",
				ACLEpoch: curEp,
				Reason:   "read_only_or_fenced",
			},
		})
		return
	}
	if hasExplicitEpoch && frameEpoch != r.aclEpoch {
		curEp := r.aclEpoch
		r.mu.Unlock()
		peer.trySend(api.WireFrame{
			Control: &api.ControlMessage{
				Type:     "write_rejected",
				ACLEpoch: curEp,
				Reason:   "stale_acl_epoch",
			},
		})
		return
	}
	if !hasExplicitEpoch && (entryEpoch < r.aclEpoch || liveEpoch < r.aclEpoch) {
		// Untagged legacy in-flight frame entered at an older SpaceACLEpoch before an epoch bump
		// (e.g. revoke + re-grant cycle): reject so pre-revocation edits cannot slip across epochs.
		curEp := r.aclEpoch
		r.mu.Unlock()
		peer.trySend(api.WireFrame{
			Control: &api.ControlMessage{
				Type:     "write_rejected",
				ACLEpoch: curEp,
				Reason:   "stale_acl_epoch",
			},
		})
		return
	}

	applyErr := crdt.ApplyUpdateV1(r.doc, payload, peer.id)
	if applyErr != nil {
		r.mu.Unlock()
		return
	}
	r.docGen++
	r.dirty = true
	r.lastActorID = peer.accountID
	r.lastAccessMs = r.engine.nowMillis()
	if peer.accountID != "" {
		r.activeActors[peer.accountID] = struct{}{}
	}
	appliedEpoch = r.aclEpoch
	flushNow = r.enqueueWALLocked(peer.accountID, payload)
	r.scheduleIdleCheckpointLocked()
	r.mu.Unlock()

	outFrame := wrapSyncUpdate(payload)
	r.broadcastBinary(peer.id, outFrame, true)
	r.publishBroker(ctx, peer.id, "update", payload, 0, appliedEpoch)
	if flushNow {
		fCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		r.flushWAL(fCtx)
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
		if env.ACLEpoch > 0 {
			r.engine.advanceSpaceFloor(r.spaceID, env.ACLEpoch)
		}
		var targetEpoch int64
		var applyErr error
		r.mu.Lock()
		if r.evicted {
			r.mu.Unlock()
			return
		}
		if env.ACLEpoch < r.aclEpoch {
			// Reject cross-node update produced under a superseded SpaceACLEpoch (including initial Epoch 0).
			r.mu.Unlock()
			return
		}
		if env.ACLEpoch > r.aclEpoch {
			r.fenceEpochLocked(env.ACLEpoch, true)
			targetEpoch = env.ACLEpoch
		}
		applyErr = crdt.ApplyUpdateV1(r.doc, data, "broker")
		if applyErr == nil {
			r.docGen++
			r.dirty = true
			r.lastAccessMs = r.engine.nowMillis()
		}
		r.mu.Unlock()
		if targetEpoch > 0 {
			reCtx, cancel := context.WithTimeout(r.roomCtx(), 5*time.Second)
			r.engine.reevaluateRoomsWithCtx(reCtx, r.spaceID, targetEpoch, "")
			cancel()
		}
		if applyErr == nil {
			r.broadcastBinary("", wrapSyncUpdate(data), true)
		}
	case "awareness":
		r.broadcastBinary("", data, false)
	case "reconcile":
		if env.ACLEpoch > 0 {
			r.engine.advanceSpaceFloor(r.spaceID, env.ACLEpoch)
		}
		var targetEpoch int64
		r.mu.Lock()
		if r.evicted {
			r.mu.Unlock()
			return
		}
		if env.ACLEpoch > r.aclEpoch {
			r.fenceEpochLocked(env.ACLEpoch, true)
			targetEpoch = env.ACLEpoch
		}
		r.mu.Unlock()
		if targetEpoch > 0 {
			reCtx, cancel := context.WithTimeout(r.roomCtx(), 5*time.Second)
			r.engine.reevaluateRoomsWithCtx(reCtx, r.spaceID, targetEpoch, "")
			cancel()
		}
		r.broadcastBinary("", data, true)
	}
}

func (r *collabRoom) publishBroker(ctx context.Context, senderID, kind string, data []byte, ver, aclEpoch int64) {
	if r.engine.broker == nil || len(data) == 0 {
		return
	}
	raw, err := json.Marshal(brokerRoomFrame{
		OriginNode: r.engine.nodeID,
		SenderID:   senderID,
		Kind:       kind,
		DataB64:    base64.StdEncoding.EncodeToString(data),
		VersionNo:  ver,
		ACLEpoch:   aclEpoch,
	})
	if err != nil {
		return
	}
	// Best-effort multi-node fanout; authoritative state is already persisted locally via WAL.
	_ = r.engine.broker.Publish(ctx, roomBrokerPrefix+r.key, raw)
}

func (r *collabRoom) broadcastBinary(exceptPeerID string, frame []byte, isDocUpdate bool) {
	r.mu.Lock()
	targets := make([]*roomPeer, 0, len(r.peers))
	for id, p := range r.peers {
		if id == exceptPeerID || p.state == peerStateEvicted {
			continue
		}
		if p.state == peerStateFenced || p.verifiedEpoch < r.aclEpoch || p.verifiedEvalSeq < r.evalSeq {
			if isDocUpdate {
				p.missedBroadcast = true
			}
			continue
		}
		targets = append(targets, p)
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
		if id == exceptPeerID || p.state == peerStateEvicted {
			continue
		}
		if p.state == peerStateFenced || p.verifiedEpoch < r.aclEpoch || p.verifiedEvalSeq < r.evalSeq {
			continue
		}
		targets = append(targets, p)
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
		if p.state == peerStateEvicted {
			continue
		}
		cur, exists := byAcct[p.accountID]
		seen := p.lastSeenAt.Load()
		writable := p.canWrite.Load()
		if !exists {
			byAcct[p.accountID] = api.PeerPresence{
				AccountID:   p.accountID,
				ReadOnly:    !writable,
				ConnectedAt: p.connectedAt,
				LastSeenAt:  seen,
			}
			continue
		}
		if writable {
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

// enqueueWALLocked appends an authorized CRDT delta into the pending WAL buffer.
// Caller MUST hold r.mu (rank 4); this acquires r.walMu (rank 5) briefly and returns
// whether the caller should flushWAL immediately outside r.mu.
func (r *collabRoom) enqueueWALLocked(actorID string, updateV1 []byte) bool {
	cfg := cfgpkg.Load(context.Background(), r.engine.runtimeCfg)
	flushDelay := time.Duration(cfg.FlushIntervalMs) * time.Millisecond
	copied := slices.Clone(updateV1)
	flushNow := false

	r.walMu.Lock()
	if r.walStopped {
		r.walMu.Unlock()
		return false
	}
	r.pendingV1 = append(r.pendingV1, copied)
	r.pendingActor = actorID
	if len(r.pendingV1) >= maxBufferedWALUpdates {
		if r.walTimer != nil {
			if r.walTimer.Stop() {
				r.bgWG.Done()
			}
			r.walTimer = nil
		}
		flushNow = true
	} else if r.walTimer == nil {
		r.bgWG.Add(1)
		var t *time.Timer
		t = time.AfterFunc(flushDelay, func() {
			defer r.bgWG.Done()
			r.walMu.Lock()
			if r.walTimer == t {
				r.walTimer = nil
			}
			stopped := r.walStopped
			r.walMu.Unlock()
			if stopped || r.ctx.Err() != nil {
				return
			}
			fCtx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
			defer cancel()
			r.flushWAL(fCtx)
		})
		r.walTimer = t
	}
	r.walMu.Unlock()
	return flushNow
}

// scheduleIdleCheckpointLocked resets the room's idle checkpoint timer.
// Caller MUST hold r.mu (rank 4); this acquires r.walMu (rank 5).
func (r *collabRoom) scheduleIdleCheckpointLocked() {
	cfg := cfgpkg.Load(context.Background(), r.engine.runtimeCfg)
	idleDelay := time.Duration(cfg.IdleCheckpointSeconds) * time.Second
	r.walMu.Lock()
	if r.walStopped {
		r.walMu.Unlock()
		return
	}
	if r.idleTimer != nil {
		if r.idleTimer.Stop() {
			r.bgWG.Done()
		}
		r.idleTimer = nil
	}
	r.bgWG.Add(1)
	var t *time.Timer
	t = time.AfterFunc(idleDelay, func() {
		defer r.bgWG.Done()
		r.walMu.Lock()
		if r.idleTimer == t {
			r.idleTimer = nil
		}
		stopped := r.walStopped
		r.walMu.Unlock()
		if stopped || r.ctx.Err() != nil {
			return
		}
		cpCtx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
		defer cancel()
		r.flushWAL(cpCtx)
		// Best-effort idle checkpoint; dirty state stays persisted for next sweep on failure.
		_, _ = r.engine.checkpointRoom(cpCtx, r, "collab_auto", "Automatic collaborative checkpoint", false)
	})
	r.idleTimer = t
	r.walMu.Unlock()
}

// stopTimersAndWait stops room timers, cancels room context, and waits for any active
// timer callback to quiesce. Caller MUST NOT hold r.mu, e.roomsMu, or r.walMu.
func (r *collabRoom) stopTimersAndWait() {
	r.walMu.Lock()
	r.walStopped = true
	if r.walTimer != nil {
		if r.walTimer.Stop() {
			r.bgWG.Done()
		}
		r.walTimer = nil
	}
	if r.idleTimer != nil {
		if r.idleTimer.Stop() {
			r.bgWG.Done()
		}
		r.idleTimer = nil
	}
	r.walMu.Unlock()
	if r.cancel != nil {
		r.cancel()
	}
	r.bgWG.Wait()
}

func (r *collabRoom) flushWAL(ctx context.Context) int64 {
	r.walFlushMu.Lock()
	defer r.walFlushMu.Unlock()

	r.mu.Lock()
	evicted := r.evicted
	r.mu.Unlock()

	r.walMu.Lock()
	if r.walTimer != nil {
		if r.walTimer.Stop() {
			r.bgWG.Done()
		}
		r.walTimer = nil
	}
	if evicted || len(r.pendingV1) == 0 {
		seq := r.walFlushedSeq
		r.walMu.Unlock()
		return seq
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
	seq, err := r.engine.appendWALUpdate(ctx, r, actorID, merged)
	if err != nil {
		// Re-queue failed batch ahead of any newer deltas so no authorized edit is dropped.
		r.walMu.Lock()
		r.pendingV1 = append(batch, r.pendingV1...)
		if r.pendingActor == "" {
			r.pendingActor = actorID
		}
		flushed := r.walFlushedSeq
		r.walMu.Unlock()
		return flushed
	}
	r.walMu.Lock()
	if seq > r.walFlushedSeq {
		r.walFlushedSeq = seq
	}
	flushed := r.walFlushedSeq
	r.walMu.Unlock()
	return flushed
}

func (e *Engine) appendWALUpdate(ctx context.Context, r *collabRoom, actorID string, updateV1 []byte) (int64, error) {
	st, err := e.ds()
	if err != nil || len(updateV1) == 0 {
		return 0, err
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
			Set("modality", r.modality).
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
		return 0, err
	}
	seq := updatedDoc.LastSeq
	if seq <= 0 {
		seq = 1
	}
	if err := st.Collection(colCollabUpdates).Insert(ctx, CollabUpdateRecord{
		ID:         updateRecordID(r.spaceID, r.nodeID, seq),
		SpaceID:    r.spaceID,
		NodeID:     r.nodeID,
		Seq:        seq,
		ActorID:    actorID,
		PayloadB64: base64.StdEncoding.EncodeToString(updateV1),
		CreatedAt:  now,
	}); err != nil {
		return 0, err
	}

	// Compact WAL when pending entries exceed configured cap.
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	if seq-updatedDoc.CompactedUpToSeq >= int64(cfg.MaxUpdateHistoryEntries) {
		e.compactRoomWAL(ctx, r, seq)
	}
	return seq, nil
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
	// Pruning already-compacted WAL rows is best-effort; compactedStateB64 is authoritative.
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
	r.checkpointMu.Lock()
	defer r.checkpointMu.Unlock()

	// Step 1: Flush pending WAL updates before capturing snapshot.
	r.flushWAL(ctx)

	type roomSnapshot struct {
		docGen        uint64
		walSeq        int64
		baseVersionNo int64
		baseBlobHash  string
		rawBytes      []byte
		mimeType      string
		compactedV1   []byte
		actorID       string
		hasPending    bool
		skip          bool
		evicted       bool
	}

	capture := func() roomSnapshot {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.evicted {
			return roomSnapshot{evicted: true}
		}
		if !force && !r.dirty {
			return roomSnapshot{skip: true}
		}
		r.walMu.Lock()
		walSeq := r.walFlushedSeq
		hasPending := len(r.pendingV1) > 0
		r.walMu.Unlock()

		rawBytes, mimeType := materializer.MaterializeBytes(r.doc, r.modality)
		compactedV1 := crdt.EncodeStateAsUpdateV1(r.doc, nil)
		actorID := r.lastActorID
		if actorID == "" {
			for a := range r.activeActors {
				actorID = a
				break
			}
		}
		return roomSnapshot{
			docGen:        r.docGen,
			walSeq:        walSeq,
			baseVersionNo: r.baseVersionNo,
			baseBlobHash:  r.baseBlobHash,
			rawBytes:      rawBytes,
			mimeType:      mimeType,
			compactedV1:   compactedV1,
			actorID:       actorID,
			hasPending:    hasPending,
		}
	}

	snap := capture()
	if snap.evicted {
		if force {
			return api.ArchiveResult{}, errRoomEvicted
		}
		return api.ArchiveResult{}, nil
	}
	if snap.skip {
		return api.ArchiveResult{}, nil
	}
	if snap.hasPending {
		// Flush deltas that arrived between Step 1 and capture, then align snapshot & walSeq.
		r.flushWAL(ctx)
		snap = capture()
		if snap.evicted {
			if force {
				return api.ArchiveResult{}, errRoomEvicted
			}
			return api.ArchiveResult{}, nil
		}
		if snap.skip {
			return api.ArchiveResult{}, nil
		}
	}

	now := e.nowMillis()
	blobInfo, err := e.blobs.PutBytes(ctx, snap.rawBytes, snap.mimeType, snap.actorID, now)
	if err != nil {
		return api.ArchiveResult{}, err
	}
	// Sync embedded CAS blob references into collab_blob_refs BEFORE committing version.
	e.syncBlobRefs(ctx, r.spaceID, r.nodeID, materializer.ExtractBlobHashes(snap.rawBytes), now)

	// Step 2: Optimistic CAS commit to spaces guarded by snap.baseVersionNo.
	commitRes, err := e.versionWriter.CommitFileVersion(ctx, CommitFileInput{
		SpaceID:        r.spaceID,
		NodeID:         r.nodeID,
		BaseVersionNo:  snap.baseVersionNo,
		BlobHash:       blobInfo.SHA256,
		MIMEType:       snap.mimeType,
		ChangeNote:     changeNote,
		Source:         source,
		ActorAccountID: snap.actorID,
		Now:            now,
	})
	if err != nil {
		// On CAS version conflict or transient failure, never clear dirty or prune WAL.
		// Translate cross-leaf spaces.ConflictError (which cannot be imported directly)
		// into api.ErrVersionConflict so HTTP maps it to 409 collab.version_conflict.
		if errors.Is(err, api.ErrVersionConflict) || strings.Contains(strings.ToLower(err.Error()), "conflict") {
			return api.ArchiveResult{}, api.ErrVersionConflict
		}
		return api.ArchiveResult{}, err
	}

	// Step 3: Serialize memory + DB compaction metadata update under walFlushMu (rank 2 -> 4 -> 5)
	// so concurrent appendWALUpdate/compactRoomWAL cannot interleave or regress compactedStateB64.
	r.walFlushMu.Lock()
	r.mu.Lock()
	if commitRes.VersionNo > r.baseVersionNo || (commitRes.VersionNo == r.baseVersionNo && r.baseBlobHash == snap.baseBlobHash) {
		r.baseVersionNo = commitRes.VersionNo
		r.baseBlobHash = commitRes.BlobHash
	}
	r.walMu.Lock()
	stillDirty := r.docGen != snap.docGen || len(r.pendingV1) > 0 || r.walFlushedSeq > snap.walSeq
	r.walMu.Unlock()
	if !stillDirty {
		r.dirty = false
		r.activeActors = make(map[string]struct{})
	}
	r.mu.Unlock()

	if st, dsErr := e.ds(); dsErr == nil {
		var cur CollabDocRecord
		found, _ := st.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("_id", r.key), &cur, datastore.WithOnePrimaryRead())
		dbDirty := stillDirty || (found && cur.LastSeq > snap.walSeq)
		upd := datastore.NewUpdate().
			SetOnInsert("_id", r.key).
			SetOnInsert("spaceId", r.spaceID).
			SetOnInsert("nodeId", r.nodeID).
			SetOnInsert("lastSeq", int64(0)).
			Set("modality", r.modality).
			Set("baseVersionNo", commitRes.VersionNo).
			Set("baseBlobHash", commitRes.BlobHash).
			Set("dirty", dbDirty).
			Set("lastArchivedAt", now).
			Set("updatedAt", now)
		// Never overwrite compactedStateB64 with an older snapshot if compactRoomWAL already
		// compacted newer WAL entries while CommitFileVersion was in flight.
		shouldCompact := !found || snap.walSeq > cur.CompactedUpToSeq || (snap.walSeq == cur.CompactedUpToSeq && cur.CompactedStateB64 == "")
		if shouldCompact {
			upd = upd.
				Set("compactedStateB64", base64.StdEncoding.EncodeToString(snap.compactedV1)).
				Set("compactedUpToSeq", snap.walSeq)
		}
		// Best-effort metadata compaction update; spaces CAS version is already durably committed.
		_, _ = st.Collection(colCollabDocs).FindOneAndUpdate(
			ctx,
			datastore.Eq("_id", r.key),
			upd,
			&cur,
			datastore.WithFAUUpsert(true),
		)
		if shouldCompact && snap.walSeq > 0 {
			// Prune strictly WAL entries covered by snap.walSeq; newer entries remain untouched.
			_, _ = st.Collection(colCollabUpdates).DeleteMany(
				ctx,
				datastore.And(
					datastore.Eq("spaceId", r.spaceID),
					datastore.Eq("nodeId", r.nodeID),
					datastore.Lte("seq", snap.walSeq),
				),
			)
		}
	}
	r.walFlushMu.Unlock()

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
	// Best-effort refresh of embedded blob pin rows before CAS version commit.
	_, _ = col.DeleteMany(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)))
	for _, h := range hashes {
		// Duplicate-key or transient insert failure is retried on next checkpoint.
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
	if r.peers[p.id] == p {
		delete(r.peers, p.id)
	}
	p.state = peerStateEvicted
	p.canWrite.Store(false)
	remaining := len(r.peers)
	r.lastAccessMs = e.nowMillis()
	r.mu.Unlock()
	p.evictAndClose()

	e.publishRoomPresence(context.Background(), r)

	if remaining == 0 {
		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		r.flushWAL(bgCtx)
		// Unconditionally invoke checkpointRoom (fast no-op when !r.dirty under checkpointMu).
		_, cpErr := e.checkpointRoom(bgCtx, r, "collab_auto", "Last participant exited checkpoint", false)
		e.evictRoomIfEmpty(r, cpErr != nil)
	}
}

// evictRoomIfEmpty removes an idle room strictly serialized against in-flight checkpointRoom
// and flushWAL operations (lock DAG 1 -> 2 -> 3 -> 4 -> 5) so getOrLoadRoom can never load
// a duplicate room with stale baseVersionNo while a checkpoint is still mid-flight.
func (e *Engine) evictRoomIfEmpty(r *collabRoom, allowDirtyEvict bool) {
	r.checkpointMu.Lock()
	r.walFlushMu.Lock()
	e.roomsMu.Lock()
	r.mu.Lock()
	r.walMu.Lock()

	canEvict := len(r.peers) == 0 &&
		len(r.pendingV1) == 0 &&
		(!r.dirty || allowDirtyEvict) &&
		e.rooms[r.key] == r
	if canEvict {
		r.evicted = true
		r.walStopped = true
		if r.walTimer != nil {
			if r.walTimer.Stop() {
				r.bgWG.Done()
			}
			r.walTimer = nil
		}
		if r.idleTimer != nil {
			if r.idleTimer.Stop() {
				r.bgWG.Done()
			}
			r.idleTimer = nil
		}
		delete(e.rooms, r.key)
	}

	r.walMu.Unlock()
	r.mu.Unlock()
	e.roomsMu.Unlock()
	r.walFlushMu.Unlock()
	r.checkpointMu.Unlock()

	if canEvict {
		if r.cancel != nil {
			r.cancel()
		}
		r.bgWG.Wait()
		r.unsubscribeOnce()
	}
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
		r.mu.Unlock()
		if empty && stale {
			r.flushWAL(ctx)
			_, cpErr := e.checkpointRoom(ctx, r, "collab_auto", "Idle room eviction checkpoint", false)
			e.evictRoomIfEmpty(r, cpErr != nil || forceAllEmpty)
		}
	}
}

func (e *Engine) enforceMemoryRoomCap(ctx context.Context) {
	cfg := cfgpkg.Load(ctx, e.runtimeCfg)
	type evictionCandidate struct {
		room         *collabRoom
		lastAccessMs int64
	}
	e.roomsMu.Lock()
	if len(e.rooms) <= cfg.MaxActiveMemoryRooms {
		e.roomsMu.Unlock()
		return
	}
	var candidates []evictionCandidate
	for _, r := range e.rooms {
		r.mu.Lock()
		if len(r.peers) == 0 && !r.evicted {
			candidates = append(candidates, evictionCandidate{room: r, lastAccessMs: r.lastAccessMs})
		}
		r.mu.Unlock()
	}
	e.roomsMu.Unlock()
	slices.SortFunc(candidates, func(a, b evictionCandidate) int {
		if a.lastAccessMs < b.lastAccessMs {
			return -1
		}
		if a.lastAccessMs > b.lastAccessMs {
			return 1
		}
		return 0
	})
	for _, c := range candidates {
		c.room.flushWAL(ctx)
		_, cpErr := e.checkpointRoom(ctx, c.room, "collab_auto", "Memory cap eviction checkpoint", false)
		e.evictRoomIfEmpty(c.room, cpErr != nil || true)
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
			SpaceID  string `json:"spaceId"`
			ACLEpoch int64  `json:"aclEpoch"`
			Epoch    int64  `json:"epoch"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.SpaceID != "" {
			hint := max(msg.ACLEpoch, msg.Epoch)
			e.reevaluateRooms(msg.SpaceID, hint, "")
		} else {
			e.reevaluateRooms("", 0, "")
		}
	})
	addSub(locksInvalidChannel, func(raw []byte) {
		var msg struct {
			SpaceID string `json:"spaceId"`
		}
		if json.Unmarshal(raw, &msg) == nil && msg.SpaceID != "" {
			e.reevaluateRooms(msg.SpaceID, 0, "")
		}
	})
	addSub(teamsInvalidChannel, func(_ []byte) {
		e.reevaluateRooms("", 0, "")
	})
	addSub(rbacInvalidChannel, func(_ []byte) {
		e.reevaluateRooms("", 0, "")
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
			verNo, blobHash := msg.VersionNo, msg.BlobHash
			if (verNo <= 0 || blobHash == "") && e.metadata != nil {
				if node, err := e.metadata.GetNodeDetail(nCtx, msg.SpaceID, msg.NodeID); err == nil && node.Exists {
					verNo = node.CurrentVersionNo
					blobHash = node.BlobHash
				}
			}
			// Best-effort async external reconciliation; next room load also reconciles from node metadata.
			_ = e.NotifyExternalVersion(nCtx, msg.SpaceID, msg.NodeID, verNo, blobHash)
		}
	})
}

func (e *Engine) reevaluateRooms(spaceIDFilter string, hintedEpoch int64, accountFilter string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e.reevaluateRoomsWithCtx(ctx, spaceIDFilter, hintedEpoch, accountFilter)
}

func (e *Engine) reevaluateRoomsWithCtx(ctx context.Context, spaceIDFilter string, hintedEpoch int64, accountFilter string) {
	type fencedRoom struct {
		room          *collabRoom
		targetEpoch   int64
		targetEvalSeq uint64
		peers         []*roomPeer
	}

	// Phase 1 (sub-millisecond synchronous fence, zero I/O):
	// Advance space floor and immediately fence all writable peers in matching rooms.
	e.roomsMu.Lock()
	if spaceIDFilter != "" && hintedEpoch > e.spaceEpochFloor[spaceIDFilter] {
		e.spaceEpochFloor[spaceIDFilter] = hintedEpoch
	}
	fenced := make([]fencedRoom, 0, len(e.rooms))
	for _, r := range e.rooms {
		if spaceIDFilter != "" && r.spaceID != spaceIDFilter {
			continue
		}
		r.mu.Lock()
		if r.evicted {
			r.mu.Unlock()
			continue
		}
		targetEp := max(r.aclEpoch, e.spaceEpochFloor[r.spaceID])
		if spaceIDFilter != "" && hintedEpoch > targetEp {
			targetEp = hintedEpoch
		}
		ep, seq := r.fenceEpochLocked(targetEp, true)
		peers := make([]*roomPeer, 0, len(r.peers))
		for _, p := range r.peers {
			if p.state == peerStateEvicted {
				continue
			}
			if accountFilter == "" || p.accountID == accountFilter {
				peers = append(peers, p)
			}
		}
		r.mu.Unlock()
		fenced = append(fenced, fencedRoom{
			room:          r,
			targetEpoch:   ep,
			targetEvalSeq: seq,
			peers:         peers,
		})
	}
	e.roomsMu.Unlock()

	// Phase 2: Query authoritative live SpaceACLEpoch & evaluate each peer outside room locks.
	// Force fresh primary reads so collab/engine never observes stale L1 access/acl hotcache
	// if its broker subscriber runs before access/acl's own cache-eviction subscriber.
	freshCtx := hotcache.WithFreshReads(ctx)
	for _, fr := range fenced {
		liveEp := fr.targetEpoch
		if ep, err := e.readSpaceACLEpoch(freshCtx, fr.room.spaceID); err == nil && ep > liveEp {
			liveEp = ep
			fr.room.mu.Lock()
			if !fr.room.evicted && liveEp > fr.room.aclEpoch {
				fr.targetEpoch, fr.targetEvalSeq = fr.room.fenceEpochLocked(liveEp, true)
			}
			fr.room.mu.Unlock()
		}
		evictedAny := false
		for _, p := range fr.peers {
			if e.settlePeerAtEpoch(freshCtx, fr.room, p, fr.targetEpoch, fr.targetEvalSeq) {
				evictedAny = true
			}
		}
		if evictedAny {
			e.publishRoomPresence(ctx, fr.room)
		}
	}
}

func (e *Engine) reevaluateRoom(ctx context.Context, r *collabRoom, hintedEpoch int64, accountFilter string) {
	if r == nil {
		return
	}
	freshCtx := hotcache.WithFreshReads(ctx)
	if hintedEpoch > 0 {
		e.advanceSpaceFloor(r.spaceID, hintedEpoch)
	}
	liveEp := hintedEpoch
	if ep, err := e.readSpaceACLEpoch(freshCtx, r.spaceID); err == nil && ep > liveEp {
		liveEp = ep
	}

	r.mu.Lock()
	if r.evicted {
		r.mu.Unlock()
		return
	}
	targetEp, targetSeq := r.fenceEpochLocked(liveEp, true)
	peers := make([]*roomPeer, 0, len(r.peers))
	for _, p := range r.peers {
		if p.state == peerStateEvicted {
			continue
		}
		if accountFilter == "" || p.accountID == accountFilter {
			peers = append(peers, p)
		}
	}
	r.mu.Unlock()

	evictedAny := false
	for _, p := range peers {
		if e.settlePeerAtEpoch(freshCtx, r, p, targetEp, targetSeq) {
			evictedAny = true
		}
	}
	if evictedAny {
		e.publishRoomPresence(ctx, r)
	}
}

func (e *Engine) reevaluateSinglePeer(ctx context.Context, r *collabRoom, p *roomPeer, minEpoch int64) {
	if r == nil || p == nil {
		return
	}
	freshCtx := hotcache.WithFreshReads(ctx)
	r.mu.Lock()
	if r.evicted || p.state == peerStateEvicted || r.peers[p.id] != p {
		r.mu.Unlock()
		return
	}
	targetEp, targetSeq := r.fenceEpochLocked(minEpoch, false)
	r.mu.Unlock()

	if e.settlePeerAtEpoch(freshCtx, r, p, targetEp, targetSeq) {
		e.publishRoomPresence(ctx, r)
	}
}

// settlePeerAtEpoch re-evaluates one peer's access and applies the result monotonically
// so an out-of-order stale evaluation can never resurrect a downgraded or evicted peer.
// Returns true if the peer was evicted.
func (e *Engine) settlePeerAtEpoch(ctx context.Context, r *collabRoom, p *roomPeer, minEpoch int64, targetEvalSeq uint64) bool {
	freshCtx := hotcache.WithFreshReads(ctx)
	actor := p.actor()
	node, dec, canEdit, _, evalEp, err := e.evaluateAccessWithEpoch(freshCtx, r.spaceID, r.nodeID, actor)
	if err != nil {
		if errors.Is(err, api.ErrForbidden) || errors.Is(err, api.ErrNotFound) {
			evictedNow := false
			var closeEp int64
			r.mu.Lock()
			if evalEp > r.aclEpoch {
				r.fenceEpochLocked(evalEp, false)
			}
			closeEp = max(r.aclEpoch, minEpoch)
			if p.state != peerStateEvicted {
				p.state = peerStateEvicted
				p.canWrite.Store(false)
				p.aclEpoch.Store(closeEp)
				delete(r.peers, p.id)
				evictedNow = true
			}
			r.mu.Unlock()
			if evictedNow {
				p.evictAndClose(
					api.WireFrame{
						Control: &api.ControlMessage{
							Type:     "acl_revoked",
							ACLEpoch: closeEp,
							Reason:   "access_revoked",
						},
					},
					api.WireFrame{Close: wsCloseAccessRevoked, Reason: "access revoked"},
				)
			}
			return evictedNow
		}
		// Transient evaluation failure (including ErrStaleEpoch): fail closed (keep peer fenced / non-writable).
		r.mu.Lock()
		if p.state != peerStateEvicted && r.peers[p.id] == p {
			p.state = peerStateFenced
			p.canWrite.Store(false)
		}
		r.mu.Unlock()
		return false
	}

	allowWrite := canEdit && actor.ScopeAllowed("files:write")
	if allowWrite {
		if guardErr := e.checkWritableGuards(freshCtx, r.spaceID, r.nodeID, node, dec, actor); guardErr != nil {
			allowWrite = false
		}
	}

	var catchupFrame []byte
	r.mu.Lock()
	if r.evicted || p.state == peerStateEvicted || r.peers[p.id] != p {
		r.mu.Unlock()
		return false
	}
	if evalEp > r.aclEpoch {
		r.fenceEpochLocked(evalEp, false)
	}
	// Monotonicity guard: reject stale evaluation if a newer epoch or invalidation already superseded it.
	if evalEp < r.aclEpoch || targetEvalSeq < r.evalSeq {
		if p.state == peerStateWritable {
			p.state = peerStateFenced
			p.canWrite.Store(false)
		}
		r.mu.Unlock()
		return false
	}
	if allowWrite {
		p.state = peerStateWritable
		p.canWrite.Store(true)
	} else {
		p.state = peerStateReadOnly
		p.canWrite.Store(false)
	}
	p.verifiedEpoch = evalEp
	p.verifiedEvalSeq = targetEvalSeq
	p.aclEpoch.Store(r.aclEpoch)

	if allowWrite != p.lastNotifiedWrite || r.aclEpoch > p.notifiedEpoch {
		ro := !allowWrite
		p.lastNotifiedWrite = allowWrite
		p.notifiedEpoch = r.aclEpoch
		// Enqueue under r.mu (rank 4 -> sendMu rank 6, non-blocking) so concurrent
		// settlePeerAtEpoch calls can never deliver acl_updated frames out of order.
		p.sendACLUpdate(r.aclEpoch, targetEvalSeq, api.WireFrame{
			Control: &api.ControlMessage{
				Type:     "acl_updated",
				ReadOnly: &ro,
				ACLEpoch: r.aclEpoch,
				Reason:   "permission_changed",
			},
		})
	}
	if p.missedBroadcast {
		p.missedBroadcast = false
		if full := crdt.EncodeStateAsUpdateV1(r.doc, nil); len(full) > 0 {
			catchupFrame = wrapSyncStep2(full)
		}
	}
	r.mu.Unlock()

	if len(catchupFrame) > 0 {
		p.trySend(api.WireFrame{Binary: catchupFrame})
	}
	return false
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
		var toEvict []*roomPeer
		for id, p := range r.peers {
			if p.accountID == accountID {
				p.state = peerStateEvicted
				p.canWrite.Store(false)
				delete(r.peers, id)
				toEvict = append(toEvict, p)
			}
		}
		curEpoch := r.aclEpoch
		r.mu.Unlock()
		for _, p := range toEvict {
			p.evictAndClose(
				api.WireFrame{
					Control: &api.ControlMessage{
						Type:     "acl_revoked",
						ACLEpoch: curEpoch,
						Reason:   "session_revoked",
					},
				},
				api.WireFrame{Close: wsCloseAccessRevoked, Reason: "session revoked"},
			)
		}
		if len(toEvict) > 0 {
			e.publishRoomPresence(context.Background(), r)
		}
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
	// Best-effort realtime presence fanout; room state is authoritative.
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

func (e *Engine) activeRoomModality(key string) string {
	e.roomsMu.Lock()
	r := e.rooms[key]
	e.roomsMu.Unlock()
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.evicted {
		return ""
	}
	return r.modality
}

// ── Ticket Storage (RemoteCache -> Local Map Fallback) ────────────────────────

func (e *Engine) storeTicket(ctx context.Context, token string, tkt collabTicket) {
	if e.cacheRouter != nil {
		if cs := e.cacheRouter.For(OwnerID); cache.IsActive(cs) {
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
		if cs := e.cacheRouter.For(OwnerID); cache.IsActive(cs) {
			key := ticketCachePrefix + token
			if raw, ok, gErr := cs.Get(ctx, key); gErr == nil && ok {
				// Single-use cache ticket delete is best-effort; ticket also expires via TTL.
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

// WrapEpochSyncUpdate wraps a Yjs V1 update payload with an explicit SpaceACLEpoch fence.
func WrapEpochSyncUpdate(aclEpoch int64, updateV1 []byte) []byte {
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgEpochSync)
	enc.WriteVarUint(uint64(max(aclEpoch, 0)))
	enc.WriteVarUint(ysync.MsgUpdate)
	enc.WriteVarBytes(updateV1)
	return enc.Bytes()
}

// WrapEpochSyncStep2 wraps a Yjs V1 SyncStep2 (e.g. y-indexeddb offline replay) with an explicit SpaceACLEpoch fence.
func WrapEpochSyncStep2(aclEpoch int64, updateV1 []byte) []byte {
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgEpochSync)
	enc.WriteVarUint(uint64(max(aclEpoch, 0)))
	enc.WriteVarUint(ysync.MsgSyncStep2)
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
