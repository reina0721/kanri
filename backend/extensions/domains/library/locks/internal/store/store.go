package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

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
	OwnerID  = "domains.locks"
	colLocks = "kb_node_locks"

	locksInvalidChannel = "locks:space-invalidated"
	locksCacheTTL       = 120 * time.Second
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

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colLocks},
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

type Deps struct {
	Handle     datastore.Handle
	ACL        ACLEvaluator
	Metadata   MetadataReader
	Broker     realtime.Broker
	Realtime   realtime.Publisher
	Events     domainevents.Dispatcher
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Checker    api.Checker
}

type Store struct {
	handle     datastore.Handle
	acl        ACLEvaluator
	metadata   MetadataReader
	broker     realtime.Broker
	realtime   realtime.Publisher
	events     domainevents.Dispatcher
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
	checker    api.Checker
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		acl:        d.ACL,
		metadata:   d.Metadata,
		broker:     d.Broker,
		realtime:   d.Realtime,
		events:     d.Events,
		runtimeCfg: d.RuntimeCfg,
		clock:      d.Clock,
		checker:    d.Checker,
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

func lockNodeKey(spaceID, nodeID string) string {
	return spaceID + ":" + nodeID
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
		key := lockNodeKey(l.SpaceID, l.NodeID)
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
						nodeNames[lockNodeKey(sid, nid)] = detail.Name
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
				nodeNames[lockNodeKey(sid, nid)] = detail.Name
			}
		}
	}
	for i := range locks {
		locks[i].SpaceName = spaceNames[locks[i].SpaceID]
		locks[i].NodeName = nodeNames[lockNodeKey(locks[i].SpaceID, locks[i].NodeID)]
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
