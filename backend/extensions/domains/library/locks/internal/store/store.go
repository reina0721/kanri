package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/config"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID          = "domains.locks"
	colLocks         = "kb_node_locks"
	colCollabDocs    = "kb_collab_docs"
	colCollabUpdates = "kb_collab_updates"

	locksInvalidChannel = "locks:space-invalidated"
	locksCacheTTL       = 120 * time.Second
	maxCollabSeedBytes  = int64(4 << 20) // 4 MiB matching spaces inline text limit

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

type EffectiveNodePolicy = struct {
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
}

type PolicyEvaluator interface {
	EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (EffectiveNodePolicy, error)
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

type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
}

type batchNodeDetailsReader interface {
	BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeDetail, error)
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
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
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
	SpaceID           string `ds:"spaceId"`
	NodeID            string `ds:"nodeId"`
	LastSeq           int64  `ds:"lastSeq"`
	CompactedStateB64 string `ds:"compactedStateB64,omitempty"`
	CompactedUpToSeq  int64  `ds:"compactedUpToSeq,omitempty"`
	SnapshotText      string `ds:"snapshotText,omitempty"`
	LastActorID       string `ds:"lastActorId,omitempty"`
	LastArchivedAt    int64  `ds:"lastArchivedAt,omitempty"`
	UpdatedAt         int64  `ds:"updatedAt"`
}

type collabUpdateRecord struct {
	SpaceID    string `ds:"spaceId"`
	NodeID     string `ds:"nodeId"`
	Seq        int64  `ds:"seq"`
	ActorID    string `ds:"actorId"`
	PayloadB64 string `ds:"payloadB64"`
	CreatedAt  int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colLocks, colCollabDocs, colCollabUpdates},
		Order:       50,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colLocks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_lock_space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "idx_lock_expires", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
				{Name: "idx_lock_holder", Keys: []datastore.IndexKey{{Field: "holderId"}}},
			},
		},
		{
			Collection: colCollabDocs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_doc_space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "idx_collab_doc_updated", Keys: []datastore.IndexKey{{Field: "updatedAt"}}},
			},
		},
		{
			Collection: colCollabUpdates,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_updates_space_node_seq", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "seq"}}, Unique: true},
			},
		},
	}
}

// CheckerStore implements the zero-cycle locks.checker@1 capability using only datastore.
// When both HotCache and Broker are wired, active locks per space are cached coherently in L1
// and invalidated on AcquireLock/RenewLock/ReleaseLock across all nodes; without a broker it
// reads the primary datastore directly.
type CheckerStore struct {
	handle datastore.Handle
	clock  clock.Source
	cache  hotcache.Namespace
	broker realtime.Broker
}

type lockInvalidMsg struct {
	SpaceID string `json:"spaceId"`
}

func NewChecker(handle datastore.Handle, clk clock.Source) *CheckerStore {
	return &CheckerStore{handle: handle, clock: clk}
}

type spaceInvalidator interface {
	InvalidateSpace(spaceID string)
}

// CountAccountLocks returns the number of active checkout locks currently held by accountID.
func CountAccountLocks(ctx context.Context, handle datastore.Handle, accountID string) (int64, error) {
	if accountID == "" || handle == nil {
		return 0, nil
	}
	st, err := handle.Store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colLocks).Count(ctx, datastore.Eq("holderId", accountID))
}

// ReleaseAccountLocks releases all checkout locks currently held by accountID and invalidates affected spaces.
func ReleaseAccountLocks(ctx context.Context, handle datastore.Handle, checker api.Checker, accountID string) error {
	if accountID == "" || handle == nil {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	col := st.Collection(colLocks)
	docs, err := datastore.FindAll[lockDoc](ctx, col, datastore.Eq("holderId", accountID))
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return nil
	}
	if _, err := col.DeleteMany(ctx, datastore.Eq("holderId", accountID)); err != nil {
		return err
	}
	if inv, ok := checker.(spaceInvalidator); ok {
		seen := make(map[string]struct{}, len(docs))
		for _, d := range docs {
			if d.SpaceID == "" {
				continue
			}
			if _, exists := seen[d.SpaceID]; exists {
				continue
			}
			seen[d.SpaceID] = struct{}{}
			inv.InvalidateSpace(d.SpaceID)
		}
	}
	return nil
}

func (c *CheckerStore) ConfigureCoherentCache(factory hotcache.Factory, broker realtime.Broker) error {
	if c == nil || factory == nil || broker == nil {
		return nil
	}
	ns, err := factory.Namespace(hotcache.Spec{
		Name:       "locks-space-active",
		MaxEntries: 1024,
		DefaultTTL: locksCacheTTL,
	})
	if err != nil {
		return err
	}
	c.cache = ns
	c.broker = broker
	return nil
}

func (c *CheckerStore) PurgeCaches() {
	if c != nil && c.cache != nil {
		c.cache.Purge()
	}
}

func (c *CheckerStore) InvalidateSpace(spaceID string) {
	if c == nil || c.cache == nil {
		return
	}
	if spaceID == "" {
		c.cache.Purge()
		return
	}
	c.cache.Delete(spaceID)
}

func (c *CheckerStore) InvalidationUnit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if c == nil || c.broker == nil || c.cache == nil {
				return nil
			}
			unsub, err := c.broker.Subscribe(ctx, locksInvalidChannel, func(_ context.Context, payload []byte) {
				var msg lockInvalidMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.SpaceID == "" {
					c.cache.Purge()
					return
				}
				c.cache.Delete(msg.SpaceID)
			})
			if err != nil {
				return err
			}
			return res.Defer("locks-cache-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (c *CheckerStore) CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (api.LockCheckResult, error) {
	if c == nil || c.handle == nil {
		return api.LockCheckResult{Allowed: true}, nil
	}
	var doc lockDoc
	var found bool
	if c.cache != nil && c.broker != nil && spaceID != "" {
		byNode, err := hotcache.GetOrLoad(ctx, c.cache, spaceID, func(loadCtx context.Context) (map[string]lockDoc, error) {
			st, stErr := c.handle.Store()
			if stErr != nil {
				return nil, stErr
			}
			docs, qErr := datastore.FindAll[lockDoc](
				loadCtx,
				st.Collection(colLocks),
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.Gt("expiresAt", clock.Now(c.clock).UnixMilli()),
				),
				datastore.WithPrimaryRead(),
			)
			if qErr != nil {
				return nil, qErr
			}
			m := make(map[string]lockDoc, len(docs))
			for _, d := range docs {
				m[d.NodeID] = d
			}
			return m, nil
		})
		if err != nil {
			// Fail closed on datastore/cache lookup failure so active exclusive locks are never bypassed.
			return api.LockCheckResult{Allowed: false}, err
		}
		doc, found = byNode[nodeID]
	} else {
		st, err := c.handle.Store()
		if err != nil {
			return api.LockCheckResult{Allowed: false}, err
		}
		var errFind error
		found, errFind = st.Collection(colLocks).FindOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
			&doc,
			datastore.WithOnePrimaryRead(),
		)
		if errFind != nil {
			return api.LockCheckResult{Allowed: false}, errFind
		}
	}
	if !found {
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

// CheckWriteAllowedBatch validates exclusive locks for multiple nodes in one space using a single lookup.
func (c *CheckerStore) CheckWriteAllowedBatch(ctx context.Context, spaceID string, nodeIDs []string, accountID string) (map[string]api.LockCheckResult, error) {
	out := make(map[string]api.LockCheckResult, len(nodeIDs))
	if len(nodeIDs) == 0 {
		return out, nil
	}
	if c == nil || c.handle == nil {
		for _, id := range nodeIDs {
			out[id] = api.LockCheckResult{Allowed: true}
		}
		return out, nil
	}
	now := clock.Now(c.clock).UnixMilli()
	var byNode map[string]lockDoc
	if c.cache != nil && c.broker != nil && spaceID != "" {
		loaded, err := hotcache.GetOrLoad(ctx, c.cache, spaceID, func(loadCtx context.Context) (map[string]lockDoc, error) {
			st, stErr := c.handle.Store()
			if stErr != nil {
				return nil, stErr
			}
			docs, qErr := datastore.FindAll[lockDoc](
				loadCtx,
				st.Collection(colLocks),
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.Gt("expiresAt", clock.Now(c.clock).UnixMilli()),
				),
				datastore.WithPrimaryRead(),
			)
			if qErr != nil {
				return nil, qErr
			}
			m := make(map[string]lockDoc, len(docs))
			for _, d := range docs {
				m[d.NodeID] = d
			}
			return m, nil
		})
		if err != nil {
			return nil, err
		}
		byNode = loaded
	} else {
		st, err := c.handle.Store()
		if err != nil {
			return nil, err
		}
		docs, err := datastore.FindAll[lockDoc](
			ctx,
			st.Collection(colLocks),
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.In("nodeId", nodeIDs...),
				datastore.Gt("expiresAt", now),
			),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, err
		}
		byNode = make(map[string]lockDoc, len(docs))
		for _, d := range docs {
			byNode[d.NodeID] = d
		}
	}
	for _, id := range nodeIDs {
		doc, found := byNode[id]
		if !found || doc.ExpiresAt <= now {
			out[id] = api.LockCheckResult{Allowed: true}
			continue
		}
		if doc.Kind == api.LockKindExclusive && doc.HolderID != accountID {
			out[id] = api.LockCheckResult{
				Allowed:       false,
				LockedBy:      doc.HolderID,
				LockKind:      doc.Kind,
				LockExpiresAt: doc.ExpiresAt,
			}
			continue
		}
		out[id] = api.LockCheckResult{
			Allowed:       true,
			LockedBy:      doc.HolderID,
			LockKind:      doc.Kind,
			LockExpiresAt: doc.ExpiresAt,
		}
	}
	return out, nil
}

type collabTicket struct {
	SpaceID   string
	NodeID    string
	AccountID string
	ReadOnly  bool
	ExpiresAt int64
}

type wireCollabTicket struct {
	SpaceID   string `json:"spaceId"`
	NodeID    string `json:"nodeId"`
	AccountID string `json:"accountId"`
	ReadOnly  bool   `json:"readOnly"`
	ExpiresAt int64  `json:"expiresAt"`
}

type collabPeer struct {
	store      *Store
	room       *collabRoom
	maxHistory int
	id         string
	accountID  string
	readOnly   bool
	send       chan []byte
	closeOnce  sync.Once
}

func (p *collabPeer) closeSend() {
	p.closeOnce.Do(func() {
		close(p.send)
	})
}

type collabRoom struct {
	key            string
	spaceID        string
	nodeID         string
	store          *Store
	mu             sync.Mutex
	peers          map[string]*collabPeer
	unsubscribe    func()
	flushMu        sync.Mutex
	pendingFrames  [][]byte
	pendingActorID string
	pendingMaxHist int
	flushTimer     *time.Timer
}

const maxBufferedCollabFrames = 64

func (r *collabRoom) enqueueUpdate(actorID string, frame []byte, maxHist int, flushInterval time.Duration) {
	if r == nil || r.store == nil || len(frame) == 0 {
		return
	}
	copied := slices.Clone(frame)
	var flushNow bool
	r.flushMu.Lock()
	r.pendingFrames = append(r.pendingFrames, copied)
	r.pendingActorID = actorID
	if maxHist > r.pendingMaxHist {
		r.pendingMaxHist = maxHist
	}
	if len(r.pendingFrames) >= maxBufferedCollabFrames {
		if r.flushTimer != nil {
			r.flushTimer.Stop()
			r.flushTimer = nil
		}
		flushNow = true
	} else if r.flushTimer == nil {
		if flushInterval <= 0 {
			flushInterval = 400 * time.Millisecond
		}
		r.flushTimer = time.AfterFunc(flushInterval, func() {
			flushCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			r.flushPending(flushCtx)
		})
	}
	r.flushMu.Unlock()
	if flushNow {
		flushCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.flushPending(flushCtx)
	}
}

func (r *collabRoom) flushPending(ctx context.Context) {
	if r == nil || r.store == nil {
		return
	}
	r.flushMu.Lock()
	if r.flushTimer != nil {
		r.flushTimer.Stop()
		r.flushTimer = nil
	}
	if len(r.pendingFrames) == 0 {
		r.flushMu.Unlock()
		return
	}
	frames := r.pendingFrames
	actorID := r.pendingActorID
	maxHist := r.pendingMaxHist
	r.pendingFrames = nil
	r.flushMu.Unlock()

	if len(frames) == 1 {
		r.store.appendUpdate(ctx, r.spaceID, r.nodeID, actorID, frames[0], maxHist)
		return
	}
	if merged, ok := compactYjsUpdates(nil, frames); ok {
		if wrapped := wrapYjsUpdateFrame(merged); len(wrapped) > 0 {
			r.store.appendUpdate(ctx, r.spaceID, r.nodeID, actorID, wrapped, maxHist)
			return
		}
	}
	for _, f := range frames {
		r.store.appendUpdate(ctx, r.spaceID, r.nodeID, actorID, f, maxHist)
	}
}

type brokerEnvelope struct {
	SenderID string `json:"senderId"`
	DataB64  string `json:"dataB64"`
}

type Deps struct {
	Handle        datastore.Handle
	ACL           ACLEvaluator
	PolicyEval    PolicyEvaluator
	Metadata      MetadataReader
	VersionWriter VersionWriter
	Blobs         BlobStore
	Broker        realtime.Broker
	Realtime      realtime.Publisher
	CacheRouter   cache.Router
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Checker       api.Checker
}

type Store struct {
	handle        datastore.Handle
	acl           ACLEvaluator
	policyEval    PolicyEvaluator
	metadata      MetadataReader
	versionWriter VersionWriter
	blobs         BlobStore
	broker        realtime.Broker
	realtime      realtime.Publisher
	cacheRouter   cache.Router
	events        domainevents.Dispatcher
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
	checker       api.Checker
	instanceID    string

	ticketMu  sync.Mutex
	tickets   map[string]collabTicket
	compactMu sync.Mutex

	roomMu sync.Mutex
	rooms  map[string]*collabRoom
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		acl:           d.ACL,
		policyEval:    d.PolicyEval,
		metadata:      d.Metadata,
		versionWriter: d.VersionWriter,
		blobs:         d.Blobs,
		broker:        d.Broker,
		realtime:      d.Realtime,
		cacheRouter:   d.CacheRouter,
		events:        d.Events,
		runtimeCfg:    d.RuntimeCfg,
		clock:         d.Clock,
		checker:       d.Checker,
		instanceID:    randomHex(8),
		tickets:       make(map[string]collabTicket),
		rooms:         make(map[string]*collabRoom),
	}
}

func (s *Store) invalidateSpaceLocks(ctx context.Context, spaceID string) {
	if s == nil {
		return
	}
	if inv, ok := s.checker.(interface{ InvalidateSpace(string) }); ok {
		inv.InvalidateSpace(spaceID)
	}
	if s.broker != nil {
		if raw, err := json.Marshal(lockInvalidMsg{SpaceID: spaceID}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			// Best-effort cross-node lock invalidation; detached from client cancellation.
			_ = s.broker.Publish(pubCtx, locksInvalidChannel, raw)
			cancel()
		}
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

func (s *Store) requireCap(ctx context.Context, spaceID, nodeID string, actor api.Actor, capName string) (NodeDetail, ACLDecision, error) {
	if actor.SuperAdmin {
		if nodeID != "" && s.metadata != nil {
			node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
			if err == nil && node.Exists {
				return node, ACLDecision{}, nil
			}
			return NodeDetail{}, ACLDecision{}, api.ErrNotFound
		}
		return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID}, ACLDecision{}, nil
	}
	if s.acl == nil {
		return NodeDetail{}, ACLDecision{}, api.ErrForbidden
	}
	var node NodeDetail
	if nodeID != "" && s.metadata != nil {
		var err error
		node, err = s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
		if err != nil || !node.Exists {
			return NodeDetail{}, ACLDecision{}, api.ErrNotFound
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
		return NodeDetail{}, ACLDecision{}, api.ErrForbidden
	}
	return node, dec, nil
}

func (s *Store) requireNotApprovalGated(ctx context.Context, spaceID, nodeID string, node NodeDetail, actor api.Actor, dec ACLDecision) error {
	if s.policyEval == nil || actor.SuperAdmin || slices.Contains(dec.Capabilities, "manage_acl") {
		return nil
	}
	targetID := node.NodeID
	if targetID == "" {
		targetID = nodeID
	}
	pol, err := s.policyEval.EffectiveNodePolicy(ctx, spaceID, targetID, node.AncestorIDs)
	if err != nil {
		return api.ErrUnavailable
	}
	if pol.ApprovalRequired {
		return api.ErrApprovalRequired
	}
	return nil
}

func (s *Store) ListSpaceLocks(ctx context.Context, spaceID string, actor api.Actor) ([]api.NodeLock, error) {
	if _, _, err := s.requireCap(ctx, spaceID, "", actor, "browse"); err != nil {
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

// AdminListLocks returns a cross-space paginated list of currently active locks
// filtered by optional spaceId, holderId, and kind, hydrated with space/node names.
func (s *Store) AdminListLocks(ctx context.Context, filter api.AdminListLocksFilter) ([]api.NodeLock, int64, error) {
	spaceID := strings.TrimSpace(filter.SpaceID)
	holderID := strings.TrimSpace(filter.HolderID)
	kind := strings.ToLower(strings.TrimSpace(filter.Kind))
	if kind != "" && kind != api.LockKindExclusive && kind != api.LockKindAdvisory {
		return nil, 0, api.ErrInvalidInput
	}
	sortField := "acquiredAt"
	switch strings.TrimSpace(filter.SortBy) {
	case "", "acquiredAt":
		sortField = "acquiredAt"
	case "expiresAt":
		sortField = "expiresAt"
	default:
		return nil, 0, api.ErrInvalidInput
	}
	desc := true
	switch strings.ToLower(strings.TrimSpace(filter.SortOrder)) {
	case "", "desc":
		desc = true
	case "asc":
		desc = false
	default:
		return nil, 0, api.ErrInvalidInput
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	conds := []datastore.Filter{datastore.Gt("expiresAt", now)}
	if spaceID != "" {
		conds = append(conds, datastore.Eq("spaceId", spaceID))
	}
	if holderID != "" {
		conds = append(conds, datastore.Eq("holderId", holderID))
	}
	if kind != "" {
		conds = append(conds, datastore.Eq("kind", kind))
	}
	q := datastore.And(conds...)
	col := st.Collection(colLocks)
	total, err := col.Count(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.NodeLock{}, 0, nil
	}
	docs, err := datastore.FindAll[lockDoc](
		ctx,
		col,
		q,
		datastore.WithSort(
			datastore.SortKey{Field: sortField, Desc: desc},
			datastore.Asc("spaceId"),
			datastore.Asc("nodeId"),
		),
		datastore.WithSkip(int64(page-1)*int64(pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.NodeLock, 0, len(docs))
	for _, d := range docs {
		out = append(out, toNodeLock(d))
	}
	if err := s.hydrateLocks(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (s *Store) hydrateLocks(ctx context.Context, locks []api.NodeLock) error {
	if s.metadata == nil || len(locks) == 0 {
		return nil
	}
	spaceNames := make(map[string]string)
	nodesBySpace := make(map[string][]string)
	seenNode := make(map[string]struct{}, len(locks))
	for _, l := range locks {
		if l.SpaceID == "" {
			continue
		}
		if _, ok := spaceNames[l.SpaceID]; !ok {
			spaceNames[l.SpaceID] = ""
		}
		if l.NodeID == "" {
			continue
		}
		key := roomKey(l.SpaceID, l.NodeID)
		if _, ok := seenNode[key]; !ok {
			seenNode[key] = struct{}{}
			nodesBySpace[l.SpaceID] = append(nodesBySpace[l.SpaceID], l.NodeID)
		}
	}
	nodeNames := make(map[string]string, len(seenNode))
	batcher, hasBatch := s.metadata.(batchNodeDetailsReader)
	for sid := range spaceNames {
		brief, err := s.metadata.GetSpaceBrief(ctx, sid)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
		} else if brief.Exists {
			spaceNames[sid] = brief.Name
		}
		nids := nodesBySpace[sid]
		if len(nids) == 0 {
			continue
		}
		if hasBatch {
			details, bErr := batcher.BatchNodeDetails(ctx, sid, nids)
			if bErr != nil {
				if errors.Is(bErr, context.Canceled) || errors.Is(bErr, context.DeadlineExceeded) {
					return bErr
				}
			} else {
				for nid, detail := range details {
					if detail.Exists {
						nodeNames[roomKey(sid, nid)] = detail.Name
					}
				}
				continue
			}
		}
		for _, nid := range nids {
			detail, nErr := s.metadata.GetNodeDetail(ctx, sid, nid)
			if nErr != nil {
				if errors.Is(nErr, context.Canceled) || errors.Is(nErr, context.DeadlineExceeded) {
					return nErr
				}
				continue
			}
			if detail.Exists {
				nodeNames[roomKey(sid, nid)] = detail.Name
			}
		}
	}
	for i := range locks {
		locks[i].SpaceName = spaceNames[locks[i].SpaceID]
		locks[i].NodeName = nodeNames[roomKey(locks[i].SpaceID, locks[i].NodeID)]
	}
	return nil
}

// AdminForceUnlock deletes an active lock across any space, invalidates the space lock cache,
// and publishes realtime and domain unlock events carrying the administrative force reason.
func (s *Store) AdminForceUnlock(ctx context.Context, spaceID, nodeID, reason string, actor api.Actor) error {
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	reason = strings.TrimSpace(reason)
	if spaceID == "" || nodeID == "" {
		return api.ErrInvalidInput
	}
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
	now := clock.Now(s.clock).UnixMilli()
	if !found || existing.ExpiresAt <= now {
		return api.ErrNotFound
	}
	deleted, err := st.Collection(colLocks).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
	)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	s.invalidateSpaceLocks(ctx, spaceID)
	extra := map[string]any{
		"forced":           true,
		"adminForceUnlock": true,
	}
	if reason != "" {
		extra["forceReason"] = reason
	}
	s.notifyLockEventWithExtra(ctx, "node.unlocked", existing, actor.AccountID, extra)
	return nil
}

func (s *Store) GetNodeLock(ctx context.Context, spaceID, nodeID string, actor api.Actor) (*api.NodeLock, error) {
	if _, _, err := s.requireCap(ctx, spaceID, nodeID, actor, "browse"); err != nil {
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
	if _, _, err := s.requireCap(ctx, in.SpaceID, in.NodeID, in.Actor, "edit"); err != nil {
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
	col := st.Collection(colLocks)
	reason := strings.TrimSpace(in.Reason)

	// rtt-guard:bounded max 2 CAS attempts to resolve unique-index race on lock acquisition
	for attempt := 0; attempt < 2; attempt++ {
		now := clock.Now(s.clock).UnixMilli()
		expiresAt := now + int64(ttl)*int64(time.Minute/time.Millisecond)

		// 1. Atomically refresh an active lock already held by this actor (preserving acquiredAt).
		var refreshed lockDoc
		found, err := col.FindOneAndUpdate(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("nodeId", in.NodeID),
				datastore.Eq("holderId", in.Actor.AccountID),
				datastore.Gt("expiresAt", now),
			),
			datastore.NewUpdate().
				Set("kind", kind).
				Set("reason", reason).
				Set("renewedAt", now).
				Set("expiresAt", expiresAt),
			&refreshed,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return api.NodeLock{}, err
		}
		if found {
			s.invalidateSpaceLocks(ctx, in.SpaceID)
			s.notifyLockEvent(ctx, "node.locked", refreshed, in.Actor.AccountID)
			return toNodeLock(refreshed), nil
		}

		// 2. Atomically take over an expired lock if one exists for (spaceId, nodeId).
		doc := lockDoc{
			SpaceID:    in.SpaceID,
			NodeID:     in.NodeID,
			HolderID:   in.Actor.AccountID,
			Kind:       kind,
			Reason:     reason,
			AcquiredAt: now,
			RenewedAt:  now,
			ExpiresAt:  expiresAt,
		}
		matched, err := col.UpdateOne(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("nodeId", in.NodeID),
				datastore.Lte("expiresAt", now),
			),
			datastore.NewUpdate().
				Set("holderId", doc.HolderID).
				Set("kind", doc.Kind).
				Set("reason", doc.Reason).
				Set("acquiredAt", doc.AcquiredAt).
				Set("renewedAt", doc.RenewedAt).
				Set("expiresAt", doc.ExpiresAt),
		)
		if err != nil {
			return api.NodeLock{}, err
		}
		if matched > 0 {
			s.invalidateSpaceLocks(ctx, in.SpaceID)
			s.notifyLockEvent(ctx, "node.locked", doc, in.Actor.AccountID)
			return toNodeLock(doc), nil
		}

		// 3. Insert a brand-new lock guarded by the unique (spaceId, nodeId) index.
		if err := col.Insert(ctx, doc); err == nil {
			s.invalidateSpaceLocks(ctx, in.SpaceID)
			s.notifyLockEvent(ctx, "node.locked", doc, in.Actor.AccountID)
			return toNodeLock(doc), nil
		} else if !errors.Is(err, datastore.ErrDuplicateKey) {
			return api.NodeLock{}, err
		}
		// Another actor or concurrent refresh already owns (spaceId, nodeId). Check once more
		// in case that record just expired or belongs to this actor.
		var competing lockDoc
		exists, findErr := col.FindOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID)),
			&competing,
			datastore.WithOnePrimaryRead(),
		)
		if findErr != nil {
			return api.NodeLock{}, findErr
		}
		if exists && competing.ExpiresAt > now && competing.HolderID != in.Actor.AccountID {
			return api.NodeLock{}, api.ErrLockConflict
		}
	}
	return api.NodeLock{}, api.ErrLockConflict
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
	ttl := ttlMinutes
	if ttl <= 0 {
		ttl = cfg.DefaultLockTTLMinutes
	}
	if ttl > cfg.MaxLockTTLMinutes {
		ttl = cfg.MaxLockTTLMinutes
	}
	now := clock.Now(s.clock).UnixMilli()
	expiresAt := now + int64(ttl)*int64(time.Minute/time.Millisecond)
	conds := []datastore.Filter{
		datastore.Eq("spaceId", spaceID),
		datastore.Eq("nodeId", nodeID),
		datastore.Gt("expiresAt", now),
	}
	if !actor.SuperAdmin {
		conds = append(conds, datastore.Eq("holderId", actor.AccountID))
	}
	var updated lockDoc
	found, err := st.Collection(colLocks).FindOneAndUpdate(
		ctx,
		datastore.And(conds...),
		datastore.NewUpdate().
			Set("renewedAt", now).
			Set("expiresAt", expiresAt),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.NodeLock{}, err
	}
	if !found {
		// Distinguish missing/expired vs held by another user.
		var existing lockDoc
		exists, fErr := st.Collection(colLocks).FindOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
			&existing,
			datastore.WithOnePrimaryRead(),
		)
		if fErr != nil {
			return api.NodeLock{}, fErr
		}
		if !exists || existing.ExpiresAt <= now {
			return api.NodeLock{}, api.ErrNotFound
		}
		return api.NodeLock{}, api.ErrLockConflict
	}
	s.invalidateSpaceLocks(ctx, spaceID)
	return toNodeLock(updated), nil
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
		if _, _, err := s.requireCap(ctx, spaceID, nodeID, actor, "manage_acl"); err != nil {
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
	s.invalidateSpaceLocks(ctx, spaceID)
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
	node, dec, err := s.requireCap(ctx, spaceID, nodeID, actor, "edit")
	if err != nil {
		var pErr error
		node, dec, pErr = s.requireCap(ctx, spaceID, nodeID, actor, "preview")
		if pErr != nil {
			return api.CollabSession{}, api.ErrForbidden
		}
		readOnly = true
	}
	// If writable, enforce publish-approval directory policies and exclusive locks.
	if !readOnly {
		if err := s.requireNotApprovalGated(ctx, spaceID, nodeID, node, actor, dec); err != nil {
			return api.CollabSession{}, err
		}
		var chk api.LockCheckResult
		var chkErr error
		if s.checker != nil {
			chk, chkErr = s.checker.CheckWriteAllowed(ctx, spaceID, nodeID, actor.AccountID)
		} else {
			chk, chkErr = NewChecker(s.handle, s.clock).CheckWriteAllowed(ctx, spaceID, nodeID, actor.AccountID)
		}
		if chkErr != nil {
			return api.CollabSession{}, api.ErrUnavailable
		}
		if !chk.Allowed {
			return api.CollabSession{}, api.ErrLockConflict
		}
	}
	key := roomKey(spaceID, nodeID)
	participants := s.roomParticipantCount(key)
	if participants >= cfg.MaxRoomParticipants {
		return api.CollabSession{}, api.ErrRoomFull
	}

	const ticketTTL = 2 * time.Minute
	now := clock.Now(s.clock).UnixMilli()
	exp := now + int64(ticketTTL/time.Millisecond)
	tok := randomHex(24)
	ticket := collabTicket{
		SpaceID:   spaceID,
		NodeID:    nodeID,
		AccountID: actor.AccountID,
		ReadOnly:  readOnly,
		ExpiresAt: exp,
	}
	if err := s.storeTicket(ctx, tok, ticket, ticketTTL); err != nil {
		return api.CollabSession{}, api.ErrUnavailable
	}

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
	node, dec, err := s.requireCap(ctx, spaceID, nodeID, actor, "edit")
	if err != nil {
		return api.ArchiveResult{}, err
	}
	if err := s.requireNotApprovalGated(ctx, spaceID, nodeID, node, actor, dec); err != nil {
		return api.ArchiveResult{}, err
	}
	if s.blobs == nil || s.versionWriter == nil {
		return api.ArchiveResult{}, api.ErrUnavailable
	}
	now := clock.Now(s.clock).UnixMilli()
	if contentText == "" {
		if st, dsErr := s.ds(); dsErr == nil {
			var rec collabDocRecord
			if found, fErr := st.Collection(colCollabDocs).FindOne(
				ctx,
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
				&rec,
			); fErr == nil && found {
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
		// Recording lastArchivedAt after a committed version is best-effort metadata; the version itself is durable.
		_, _ = st.Collection(colCollabDocs).UpdateOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
			datastore.NewUpdate().
				Set("spaceId", spaceID).
				Set("nodeId", nodeID).
				Set("snapshotText", contentText).
				Set("lastActorId", actor.AccountID).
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

// ArchiveDirtyCollabDocs periodically persists collaborative snapshots modified since their
// last archival into official file version history while respecting approval policies and locks.
func (s *Store) ArchiveDirtyCollabDocs(ctx context.Context) (int, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.CollabEnabled || s.blobs == nil || s.versionWriter == nil || s.metadata == nil {
		return 0, nil
	}
	st, err := s.ds()
	if err != nil {
		return 0, err
	}
	docs, err := datastore.FindAll[collabDocRecord](
		ctx,
		st.Collection(colCollabDocs),
		datastore.Ne("snapshotText", ""),
		datastore.WithSort(datastore.SortKey{Field: "updatedAt"}),
		datastore.WithLimit(100),
	)
	if err != nil {
		return 0, err
	}
	archived := 0
	// rtt-guard:bounded background archive batch capped at 100 dirty docs per scheduled tick
	for _, rec := range docs {
		if ctx.Err() != nil {
			return archived, ctx.Err()
		}
		if rec.SnapshotText == "" || rec.UpdatedAt <= rec.LastArchivedAt {
			continue
		}
		node, nErr := s.metadata.GetNodeDetail(ctx, rec.SpaceID, rec.NodeID)
		if nErr != nil || !node.Exists {
			continue
		}
		if s.policyEval != nil {
			pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, rec.SpaceID, node.NodeID, node.AncestorIDs)
			if pErr != nil || pol.ApprovalRequired {
				continue
			}
		}
		actorID := rec.LastActorID
		if actorID == "" {
			actorID = "system:collab-archive"
		}
		if s.checker != nil {
			chk, cErr := s.checker.CheckWriteAllowed(ctx, rec.SpaceID, rec.NodeID, actorID)
			if cErr != nil || !chk.Allowed {
				continue
			}
		}
		now := clock.Now(s.clock).UnixMilli()
		mt := node.MIMEType
		if mt == "" {
			mt = "text/markdown"
		}
		blob, bErr := s.blobs.PutBytes(ctx, []byte(rec.SnapshotText), mt, actorID, now)
		if bErr != nil {
			continue
		}
		if _, cErr := s.versionWriter.CommitFileVersion(ctx, CommitFileInput{
			SpaceID:        rec.SpaceID,
			NodeID:         rec.NodeID,
			ParentID:       node.ParentID,
			Name:           node.Name,
			BaseVersionNo:  node.CurrentVersionNo,
			BlobHash:       blob.SHA256,
			MIMEType:       mt,
			ChangeNote:     "Scheduled collaborative snapshot archive",
			Source:         "collab_auto_archive",
			ActorAccountID: actorID,
			Now:            now,
		}); cErr != nil {
			continue
		}
		// Advance archival watermark only when the snapshot has not been overwritten concurrently.
		_, _ = st.Collection(colCollabDocs).UpdateOne(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", rec.SpaceID),
				datastore.Eq("nodeId", rec.NodeID),
				datastore.Eq("updatedAt", rec.UpdatedAt),
			),
			datastore.NewUpdate().Set("lastArchivedAt", now),
		)
		archived++
	}
	return archived, nil
}

// CollabHeartbeatSeconds returns the configured WebSocket ping heartbeat interval for collaboration rooms.
func (s *Store) CollabHeartbeatSeconds(ctx context.Context) int {
	if s == nil {
		return cfgpkg.Defaults().CollabHeartbeatSeconds
	}
	return cfgpkg.Load(ctx, s.runtimeCfg).CollabHeartbeatSeconds
}

// AllowedOrigins returns normalized cross-origin WebSocket origins configured for collaboration.
func (s *Store) AllowedOrigins(ctx context.Context) []string {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(cfg.AllowedOrigins) == 0 {
		return nil
	}
	out := make([]string, 0, len(cfg.AllowedOrigins))
	for _, raw := range cfg.AllowedOrigins {
		if trimmed := strings.TrimSpace(strings.ToLower(raw)); trimmed != "" {
			out = append(out, strings.TrimRight(trimmed, "/"))
		}
	}
	return out
}

// JoinCollabRoom consumes a single-use ticket and reserves a participant slot.
func (s *Store) JoinCollabRoom(ctx context.Context, spaceID, nodeID, ticket string) (api.CollabPeer, error) {
	t, ok := s.consumeTicket(ctx, spaceID, nodeID, ticket)
	if !ok {
		return nil, api.ErrInvalidTicket
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.CollabEnabled {
		return nil, api.ErrDisabled
	}
	peer := &collabPeer{
		store:      s,
		id:         randomHex(8),
		accountID:  t.AccountID,
		readOnly:   t.ReadOnly,
		send:       make(chan []byte, 64),
		maxHistory: cfg.MaxUpdateHistoryEntries,
	}
	if !s.joinRoom(ctx, spaceID, nodeID, peer, cfg.MaxRoomParticipants) {
		return nil, api.ErrRoomFull
	}
	return peer, nil
}

func (p *collabPeer) Leave() {
	p.store.leaveRoom(p.room, p.id)
}

func (p *collabPeer) Updates() <-chan []byte { return p.send }

func (p *collabPeer) History(ctx context.Context) ([][]byte, error) {
	if p.room != nil {
		p.room.flushPending(ctx)
	}
	updates, err := p.store.loadPersistedUpdates(ctx, p.room.spaceID, p.room.nodeID, p.maxHistory)
	if err != nil || len(updates) > 0 {
		return updates, err
	}
	return p.store.seedInitialYjsUpdates(ctx, p.room.spaceID, p.room.nodeID, p.maxHistory)
}

func (p *collabPeer) SaveSnapshot(ctx context.Context, text string) {
	if !p.readOnly {
		p.store.saveSnapshotText(ctx, p.room.spaceID, p.room.nodeID, p.accountID, text)
	}
}

func (p *collabPeer) ApplyFrame(ctx context.Context, data []byte) {
	if len(data) == 0 {
		return
	}
	isMutation := len(data) >= 2 && data[0] == yjsMsgSync && (data[1] == yjsSyncUpdate || data[1] == yjsSyncStep2)
	if isMutation && p.readOnly {
		return
	}
	// Broadcast in memory immediately for low-latency typing, then coalesce Yjs persistence asynchronously.
	p.room.broadcastLocal(p.id, data)
	if p.store.broker != nil {
		env, _ := json.Marshal(brokerEnvelope{
			SenderID: p.store.instanceID + ":" + p.id,
			DataB64:  base64.StdEncoding.EncodeToString(data),
		})
		_ = p.store.broker.Publish(ctx, "collab:"+p.room.key, env)
	}
	if isMutation {
		flushMs := cfgpkg.Load(ctx, p.store.runtimeCfg).CollabFlushIntervalMs
		p.room.enqueueUpdate(p.accountID, data, p.maxHistory, time.Duration(flushMs)*time.Millisecond)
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
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		r.flushPending(flushCtx)
		cancel()
		r.mu.Lock()
		for id, p := range r.peers {
			p.closeSend()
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

const collabTicketCachePrefix = "locks:collab-ticket:"

func (s *Store) resolveRemoteCache() cache.RemoteStore {
	if s == nil || s.cacheRouter == nil {
		return nil
	}
	if rc := s.cacheRouter.For(OwnerID); cache.IsActive(rc) {
		return rc
	}
	return nil
}

func (s *Store) storeTicket(ctx context.Context, tok string, ticket collabTicket, ttl time.Duration) error {
	if rc := s.resolveRemoteCache(); rc != nil {
		raw, err := json.Marshal(wireCollabTicket{
			SpaceID:   ticket.SpaceID,
			NodeID:    ticket.NodeID,
			AccountID: ticket.AccountID,
			ReadOnly:  ticket.ReadOnly,
			ExpiresAt: ticket.ExpiresAt,
		})
		if err != nil {
			return err
		}
		if err := rc.Set(ctx, collabTicketCachePrefix+tok, raw, ttl); err == nil {
			return nil
		}
	}
	now := clock.Now(s.clock).UnixMilli()
	s.ticketMu.Lock()
	for k, v := range s.tickets {
		if v.ExpiresAt <= now {
			delete(s.tickets, k)
		}
	}
	// Bound local fallback map size under abuse.
	if len(s.tickets) >= 4096 {
		for k := range s.tickets {
			delete(s.tickets, k)
			if len(s.tickets) < 3072 {
				break
			}
		}
	}
	s.tickets[tok] = ticket
	s.ticketMu.Unlock()
	return nil
}

func (s *Store) consumeTicket(ctx context.Context, spaceID, nodeID, tok string) (collabTicket, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return collabTicket{}, false
	}
	now := clock.Now(s.clock).UnixMilli()
	if rc := s.resolveRemoteCache(); rc != nil {
		key := collabTicketCachePrefix + tok
		raw, found, err := rc.Get(ctx, key)
		if err == nil && found {
			// Single-use ticket: delete immediately; fail closed if delete cannot be confirmed.
			if delErr := rc.Delete(ctx, key); delErr != nil {
				return collabTicket{}, false
			}
			var w wireCollabTicket
			if json.Unmarshal(raw, &w) != nil {
				return collabTicket{}, false
			}
			t := collabTicket{
				SpaceID:   w.SpaceID,
				NodeID:    w.NodeID,
				AccountID: w.AccountID,
				ReadOnly:  w.ReadOnly,
				ExpiresAt: w.ExpiresAt,
			}
			if t.ExpiresAt <= now || t.SpaceID != spaceID || t.NodeID != nodeID {
				return collabTicket{}, false
			}
			return t, true
		}
	}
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

func (s *Store) joinRoom(ctx context.Context, spaceID, nodeID string, peer *collabPeer, maxPeers int) bool {
	key := roomKey(spaceID, nodeID)
	s.roomMu.Lock()
	room, exists := s.rooms[key]
	created := false
	if !exists {
		room = &collabRoom{
			key:     key,
			spaceID: spaceID,
			nodeID:  nodeID,
			store:   s,
			peers:   make(map[string]*collabPeer),
		}
		s.rooms[key] = room
		created = true
	}

	room.mu.Lock()
	if len(room.peers) >= maxPeers {
		room.mu.Unlock()
		if created && len(room.peers) == 0 {
			delete(s.rooms, key)
		}
		s.roomMu.Unlock()
		return false
	}
	peer.room = room
	room.peers[peer.id] = peer
	room.mu.Unlock()
	s.roomMu.Unlock()

	// Subscribe to cross-instance broker outside s.roomMu so broker network latency never stalls
	// unrelated collaboration rooms on this instance.
	if created && s.broker != nil {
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
		if err == nil && unsub != nil {
			s.roomMu.Lock()
			if s.rooms[key] == room {
				room.unsubscribe = unsub
			} else {
				// Room was already emptied & removed while Subscribe was in flight.
				s.roomMu.Unlock()
				unsub()
				return true
			}
			s.roomMu.Unlock()
		}
	}
	return true
}

func (s *Store) leaveRoom(room *collabRoom, peerID string) {
	s.roomMu.Lock()
	room.mu.Lock()
	if p, ok := room.peers[peerID]; ok {
		p.closeSend()
		delete(room.peers, peerID)
	}
	var unsub func()
	isEmpty := len(room.peers) == 0
	if isEmpty {
		unsub = room.unsubscribe
		room.unsubscribe = nil
		if s.rooms[room.key] == room {
			delete(s.rooms, room.key)
		}
	}
	room.mu.Unlock()
	s.roomMu.Unlock()
	if unsub != nil {
		unsub()
	}
	if isEmpty {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		room.flushPending(flushCtx)
		cancel()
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
			// Never silently drop CRDT frames: disconnect slow peers so they reconnect and replay full state.
			delete(r.peers, id)
			p.closeSend()
		}
	}
}

func (s *Store) appendUpdate(ctx context.Context, spaceID, nodeID, actorID string, frame []byte, maxHistory int) {
	st, err := s.ds()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	payloadB64 := base64.StdEncoding.EncodeToString(frame)
	var doc collabDocRecord
	var seq int64
	// rtt-guard:bounded max 2 attempts to skip past atomic seq=1 initial seed on concurrent edit
	for attempt := 0; attempt < 2; attempt++ {
		// Sequence increment failures fall back to timestamp ordering so live relay continues.
		_, _ = st.Collection(colCollabDocs).FindOneAndUpdate(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
			datastore.NewUpdate().
				Set("spaceId", spaceID).
				Set("nodeId", nodeID).
				Set("lastActorId", actorID).
				Set("updatedAt", now).
				Inc("lastSeq", int64(1)),
			&doc,
			datastore.WithFAUUpsert(true),
			datastore.WithReturnAfter(true),
		)
		seq = doc.LastSeq
		if seq <= 0 {
			seq = now + int64(attempt)
		}
		insErr := st.Collection(colCollabUpdates).Insert(ctx, collabUpdateRecord{
			SpaceID:    spaceID,
			NodeID:     nodeID,
			Seq:        seq,
			ActorID:    actorID,
			PayloadB64: payloadB64,
			CreatedAt:  now,
		})
		if insErr == nil {
			break
		}
		if !errors.Is(insErr, datastore.ErrDuplicateKey) || attempt == 1 {
			return
		}
	}
	if maxHistory > 0 && seq-doc.CompactedUpToSeq > int64(maxHistory) {
		keepTail := int64(maxHistory) / 2
		if keepTail < 1 {
			keepTail = 1
		}
		cutoff := seq - keepTail
		if cutoff > doc.CompactedUpToSeq {
			s.compactUpdatesUpTo(ctx, st, spaceID, nodeID, cutoff, now)
		}
	}
}

func (s *Store) compactUpdatesUpTo(ctx context.Context, st datastore.Store, spaceID, nodeID string, cutoff, now int64) {
	s.compactMu.Lock()
	defer s.compactMu.Unlock()

	var doc collabDocRecord
	found, err := st.Collection(colCollabDocs).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found || cutoff <= doc.CompactedUpToSeq {
		return
	}
	rows, err := datastore.FindAll[collabUpdateRecord](
		ctx,
		st.Collection(colCollabUpdates),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Gt("seq", doc.CompactedUpToSeq),
			datastore.Lte("seq", cutoff),
		),
		datastore.WithSort(datastore.SortKey{Field: "seq"}),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(rows) == 0 {
		return
	}
	var base []byte
	if doc.CompactedStateB64 != "" {
		if decoded, dErr := base64.StdEncoding.DecodeString(doc.CompactedStateB64); dErr == nil {
			base = decoded
		}
	}
	frames := make([][]byte, 0, len(rows))
	var maxSeq int64
	for _, r := range rows {
		if r.Seq > maxSeq {
			maxSeq = r.Seq
		}
		if raw, dErr := base64.StdEncoding.DecodeString(r.PayloadB64); dErr == nil && len(raw) > 0 {
			frames = append(frames, raw)
		}
	}
	merged, ok := compactYjsUpdates(base, frames)
	if !ok {
		// Do not delete rows if none could be compacted into a valid Yjs CRDT state.
		return
	}
	// Persist the compacted Yjs state BEFORE pruning compacted rows so crashes never lose history.
	if _, uErr := st.Collection(colCollabDocs).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.NewUpdate().
			Set("compactedStateB64", base64.StdEncoding.EncodeToString(merged)).
			Set("compactedUpToSeq", maxSeq).
			Set("updatedAt", now),
	); uErr != nil {
		return
	}
	// Pruned rows are already merged into compactedStateB64; cleanup failure will retry on next compaction.
	_, _ = st.Collection(colCollabUpdates).DeleteMany(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Lte("seq", maxSeq),
		),
	)
}

func (s *Store) saveSnapshotText(ctx context.Context, spaceID, nodeID, actorID, text string) {
	st, err := s.ds()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	// Client snapshot caching is best-effort; Yjs update log remains authoritative.
	_, _ = st.Collection(colCollabDocs).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.NewUpdate().
			Set("spaceId", spaceID).
			Set("nodeId", nodeID).
			Set("snapshotText", text).
			Set("lastActorId", actorID).
			Set("updatedAt", now),
		datastore.WithUpsert(true),
	)
}

func (s *Store) loadPersistedUpdates(ctx context.Context, spaceID, nodeID string, limit int) ([][]byte, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	out := make([][]byte, 0)
	var doc collabDocRecord
	var compactedUpTo int64
	if found, dErr := st.Collection(colCollabDocs).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	); dErr == nil && found {
		compactedUpTo = doc.CompactedUpToSeq
		if doc.CompactedStateB64 != "" {
			if raw, bErr := base64.StdEncoding.DecodeString(doc.CompactedStateB64); bErr == nil && len(raw) > 0 {
				if frame := wrapYjsUpdateFrame(raw); len(frame) > 0 {
					out = append(out, frame)
				}
			}
		}
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID))
	if compactedUpTo > 0 {
		filter = datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Gt("seq", compactedUpTo),
		)
	}
	cur, err := st.Collection(colCollabUpdates).Find(
		ctx,
		filter,
		datastore.WithSort(datastore.SortKey{Field: "seq"}),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release datastore cursor after loading Yjs update history.
		_ = cur.Close(ctx)
	}()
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

// seedInitialYjsUpdates atomically seeds seq=1 in kb_collab_updates from existing UTF-8 file
// content when a collaborative document has no persisted Yjs history yet. Concurrent first
// joiners race on the unique (spaceId, nodeId, seq) index and reload the single canonical seed.
func (s *Store) seedInitialYjsUpdates(ctx context.Context, spaceID, nodeID string, limit int) ([][]byte, error) {
	if s.metadata == nil || s.blobs == nil {
		return nil, nil
	}
	node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, nil
	}
	if !node.Exists || node.BlobHash == "" || (node.Kind != "" && node.Kind != "file") {
		return nil, nil
	}
	raw, _, err := s.blobs.ReadBounded(ctx, node.BlobHash, maxCollabSeedBytes)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, nil
	}
	if len(raw) == 0 || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, nil
	}
	v1 := encodeInitialYjsTextUpdate(string(raw))
	frame := wrapYjsUpdateFrame(v1)
	if len(frame) == 0 {
		return nil, nil
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	insErr := st.Collection(colCollabUpdates).Insert(ctx, collabUpdateRecord{
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Seq:        1,
		ActorID:    "system:collab-seed",
		PayloadB64: base64.StdEncoding.EncodeToString(frame),
		CreatedAt:  now,
	})
	if insErr != nil {
		if errors.Is(insErr, datastore.ErrDuplicateKey) {
			return s.loadPersistedUpdates(ctx, spaceID, nodeID, limit)
		}
		return nil, insErr
	}
	// Advance kb_collab_docs.lastSeq to at least 1 so subsequent appendUpdate calls start at seq=2.
	if docErr := st.Collection(colCollabDocs).Insert(ctx, collabDocRecord{
		SpaceID:   spaceID,
		NodeID:    nodeID,
		LastSeq:   1,
		UpdatedAt: now,
	}); errors.Is(docErr, datastore.ErrDuplicateKey) {
		// Document metadata row already exists; bump lastSeq only if it has not yet reached 1.
		_, _ = st.Collection(colCollabDocs).UpdateOne(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("nodeId", nodeID),
				datastore.Lte("lastSeq", int64(0)),
			),
			datastore.NewUpdate().Set("lastSeq", int64(1)).Set("updatedAt", now),
		)
	}
	return s.loadPersistedUpdates(ctx, spaceID, nodeID, limit)
}

func (s *Store) notifyLockEvent(ctx context.Context, evtType string, doc lockDoc, actorID string) {
	s.notifyLockEventWithExtra(ctx, evtType, doc, actorID, nil)
}

func (s *Store) notifyLockEventWithExtra(ctx context.Context, evtType string, doc lockDoc, actorID string, extra map[string]any) {
	payload := map[string]any{
		"spaceId":   doc.SpaceID,
		"nodeId":    doc.NodeID,
		"holderId":  doc.HolderID,
		"kind":      doc.Kind,
		"expiresAt": doc.ExpiresAt,
	}
	for k, v := range extra {
		payload[k] = v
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
