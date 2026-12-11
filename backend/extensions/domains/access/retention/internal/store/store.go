package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/config"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID             = "domains.retention"
	LegalHoldsCol       = "retention_legal_holds"
	WORMPoliciesCol     = "retention_worm_policies"
	PinnedBlobsCol      = "retention_pinned_blobs"
	invalidChannel      = "retention:invalidate"
	cacheNamespace      = "retention-active-rules"
	defaultCacheTTL     = 30 * time.Second
	defaultCacheEntries = 512
	globalCacheKey      = "_global_active"
)

type legalHoldDoc struct {
	HoldID        string `ds:"holdId"`
	CaseNumber    string `ds:"caseNumber"`
	Name          string `ds:"name"`
	Reason        string `ds:"reason"`
	ScopeType     string `ds:"scopeType"`
	SpaceID       string `ds:"spaceId,omitempty"`
	TargetID      string `ds:"targetId"`
	Status        string `ds:"status"`
	CreatedBy     string `ds:"createdBy"`
	CreatedAt     int64  `ds:"createdAt"`
	ReleasedBy    string `ds:"releasedBy,omitempty"`
	ReleasedAt    int64  `ds:"releasedAt,omitempty"`
	ReleaseReason string `ds:"releaseReason,omitempty"`
}

type wormPolicyDoc struct {
	PolicyID       string `ds:"policyId"`
	Name           string `ds:"name"`
	Description    string `ds:"description,omitempty"`
	ScopeType      string `ds:"scopeType"`
	SpaceID        string `ds:"spaceId"`
	TargetID       string `ds:"targetId"`
	RetentionDays  int    `ds:"retentionDays"`
	Mode           string `ds:"mode"`
	ImmutableEdits bool   `ds:"immutableEdits"`
	Enabled        bool   `ds:"enabled"`
	EffectiveFrom  int64  `ds:"effectiveFrom"`
	CreatedBy      string `ds:"createdBy"`
	CreatedAt      int64  `ds:"createdAt"`
	UpdatedBy      string `ds:"updatedBy"`
	UpdatedAt      int64  `ds:"updatedAt"`
}

type pinnedBlobDoc struct {
	PinKey      string `ds:"pinKey"`
	BlobHash    string `ds:"blobHash"`
	SourceType  string `ds:"sourceType"`
	SourceID    string `ds:"sourceId"`
	SpaceID     string `ds:"spaceId,omitempty"`
	NodeID      string `ds:"nodeId,omitempty"`
	RetainUntil int64  `ds:"retainUntil"`
	CreatedAt   int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "security",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{LegalHoldsCol, WORMPoliciesCol, PinnedBlobsCol},
		Order:       36,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: LegalHoldsCol,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_retention_hold_id", Keys: []datastore.IndexKey{{Field: "holdId"}}, Unique: true},
				{Name: "idx_retention_hold_status_space", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "spaceId"}}},
				{Name: "idx_retention_hold_scope_target", Keys: []datastore.IndexKey{{Field: "scopeType"}, {Field: "targetId"}, {Field: "status"}}},
				{Name: "idx_retention_hold_case", Keys: []datastore.IndexKey{{Field: "caseNumber"}}},
			},
		},
		{
			Collection: WORMPoliciesCol,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_retention_worm_id", Keys: []datastore.IndexKey{{Field: "policyId"}}, Unique: true},
				{Name: "idx_retention_worm_space_enabled", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "enabled"}}},
				{Name: "idx_retention_worm_target", Keys: []datastore.IndexKey{{Field: "scopeType"}, {Field: "targetId"}}},
			},
		},
		{
			Collection: PinnedBlobsCol,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_retention_pin_key", Keys: []datastore.IndexKey{{Field: "pinKey"}}, Unique: true},
				{Name: "idx_retention_pin_source", Keys: []datastore.IndexKey{{Field: "sourceType"}, {Field: "sourceId"}}},
				{Name: "idx_retention_pin_retain", Keys: []datastore.IndexKey{{Field: "retainUntil"}}},
			},
		},
	}
}

type cachedActiveRules struct {
	holds []legalHoldDoc
	worms []wormPolicyDoc
}

type invalidationMsg struct {
	SpaceID string `json:"spaceId,omitempty"`
}

// Checker implements api.Guard ("retention.guard@1") with zero dependency on spaces.
type Checker struct {
	handle     datastore.Handle
	clock      clock.Source
	runtimeCfg runtimecfg.Reader
	cache      hotcache.Namespace
	broker     realtime.Broker
}

func NewChecker(handle datastore.Handle, clk clock.Source, rcfg runtimecfg.Reader) *Checker {
	return &Checker{
		handle:     handle,
		clock:      clk,
		runtimeCfg: rcfg,
	}
}

func (c *Checker) ConfigureCoherentCache(factory hotcache.Factory, broker realtime.Broker) error {
	c.broker = broker
	if factory == nil {
		return nil
	}
	ns, err := factory.Namespace(hotcache.Spec{
		Name:       cacheNamespace,
		MaxEntries: defaultCacheEntries,
		DefaultTTL: defaultCacheTTL,
	})
	if err != nil {
		return err
	}
	c.cache = ns
	return nil
}

func (c *Checker) PurgeCaches() {
	if c != nil && c.cache != nil {
		c.cache.Purge()
	}
}

func (c *Checker) NotifyChanged(ctx context.Context, spaceID string) {
	if c == nil {
		return
	}
	if c.cache != nil {
		if spaceID == "" {
			c.cache.Purge()
		} else {
			c.cache.Delete(spaceID)
			c.cache.Delete(globalCacheKey)
		}
	}
	if c.broker != nil {
		payload, err := json.Marshal(invalidationMsg{SpaceID: spaceID})
		if err == nil {
			// Best-effort cross-node cache invalidation; bounded L1 TTL provides eventual convergence.
			_ = c.broker.Publish(ctx, invalidChannel, payload)
		}
	}
}

func (c *Checker) InvalidationUnit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if c == nil || c.broker == nil || c.cache == nil {
				return nil
			}
			unsub, err := c.broker.Subscribe(ctx, invalidChannel, func(_ context.Context, payload []byte) {
				var msg invalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.SpaceID == "" {
					c.cache.Purge()
					return
				}
				c.cache.Delete(msg.SpaceID)
				c.cache.Delete(globalCacheKey)
			})
			if err != nil {
				return err
			}
			return res.Defer("retention-cache-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (c *Checker) ds() (datastore.Store, error) {
	if c == nil || c.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := c.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (c *Checker) loadActiveForSpace(ctx context.Context, spaceID string) (cachedActiveRules, error) {
	key := spaceID
	if key == "" {
		key = globalCacheKey
	}
	if c.cache != nil {
		if raw, ok := c.cache.Get(ctx, key); ok {
			if rules, ok := raw.(cachedActiveRules); ok {
				return rules, nil
			}
		}
	}
	st, err := c.ds()
	if err != nil {
		return cachedActiveRules{}, err
	}
	var holdFilter datastore.Filter
	if spaceID != "" {
		holdFilter = datastore.And(
			datastore.Eq("status", api.HoldStatusActive),
			datastore.Or(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("scopeType", api.ScopeAccount),
			),
		)
	} else {
		holdFilter = datastore.Eq("status", api.HoldStatusActive)
	}
	holds, err := datastore.FindAll[legalHoldDoc](ctx, st.Collection(LegalHoldsCol), holdFilter, datastore.WithPrimaryRead())
	if err != nil {
		return cachedActiveRules{}, err
	}
	var worms []wormPolicyDoc
	if spaceID != "" {
		worms, err = datastore.FindAll[wormPolicyDoc](ctx, st.Collection(WORMPoliciesCol),
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("enabled", true)),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return cachedActiveRules{}, err
		}
	}
	rules := cachedActiveRules{holds: holds, worms: worms}
	if c.cache != nil {
		c.cache.Set(ctx, key, hotcache.Entry{Value: rules, TTL: defaultCacheTTL})
	}
	return rules, nil
}

// CheckAllowed evaluates active Legal Holds and WORM policies against an attempted mutation/purge.
// Fails closed on datastore errors when retention governance is enabled.
func (c *Checker) CheckAllowed(ctx context.Context, in api.CheckInput) (api.CheckResult, error) {
	cfg := cfgpkg.Load(ctx, c.runtimeCfg)
	if !cfg.Enabled {
		return api.CheckResult{Allowed: true}, nil
	}
	rules, err := c.loadActiveForSpace(ctx, strings.TrimSpace(in.SpaceID))
	if err != nil {
		// Fail closed: never allow destructive mutations when compliance state cannot be verified.
		return api.CheckResult{Allowed: false, BlockedBy: "retention_unavailable"}, err
	}

	op := strings.ToLower(strings.TrimSpace(in.Operation))
	if op == "" {
		op = api.OpDelete
	}
	nowMs := clock.Now(c.clock).UnixMilli()

	// 1. Evaluate Legal Holds (blocks delete, purge, and trash-policy shortening; permits edits which create new immutable versions).
	if !(in.ActorIsAdmin && cfg.AllowAdminOverrideHold) {
		if op == api.OpDelete || op == api.OpPurge || op == api.OpTrashPolicy {
			for _, h := range rules.holds {
				if matchesHold(h, in) {
					return api.CheckResult{
						Allowed:    false,
						BlockedBy:  "legal_hold",
						HoldID:     h.HoldID,
						CaseNumber: h.CaseNumber,
						Reason:     h.Reason,
					}, nil
				}
			}
		}
	}

	// 2. Evaluate WORM retention policies (blocks delete/purge/trash-policy, and also blocks overwrite/move/restore when immutableEdits is true).
	for _, w := range rules.worms {
		if !w.Enabled || w.RetentionDays <= 0 {
			continue
		}
		if w.EffectiveFrom > 0 && nowMs < w.EffectiveFrom {
			continue
		}
		if !matchesWORM(w, in) {
			continue
		}
		retainUntil := computeRetainUntil(in.NodeCreatedAt, nowMs, w.RetentionDays)
		if nowMs >= retainUntil {
			continue
		}
		blocked := op == api.OpDelete || op == api.OpPurge || op == api.OpTrashPolicy
		if !blocked && w.ImmutableEdits {
			blocked = op == api.OpOverwrite || op == api.OpMove || op == api.OpRestore
		}
		if blocked {
			return api.CheckResult{
				Allowed:       false,
				BlockedBy:     "worm",
				PolicyID:      w.PolicyID,
				RetainUntilAt: retainUntil,
				Reason:        w.Description,
			}, nil
		}
	}

	return api.CheckResult{Allowed: true}, nil
}

// PinBlob records an explicit GC pin for a protected blob digest so blobs.gc-sweep never reclaims it.
func (c *Checker) PinBlob(ctx context.Context, blobHash, sourceType, sourceID, spaceID, nodeID string, retainUntil int64) error {
	blobHash = strings.ToLower(strings.TrimSpace(blobHash))
	sourceID = strings.TrimSpace(sourceID)
	if len(blobHash) != 64 || sourceID == "" {
		return nil
	}
	st, err := c.ds()
	if err != nil {
		return err
	}
	doc := pinnedBlobDoc{
		PinKey:      blobHash + "|" + sourceID,
		BlobHash:    blobHash,
		SourceType:  strings.TrimSpace(sourceType),
		SourceID:    sourceID,
		SpaceID:     strings.TrimSpace(spaceID),
		NodeID:      strings.TrimSpace(nodeID),
		RetainUntil: retainUntil,
		CreatedAt:   clock.Now(c.clock).UnixMilli(),
	}
	_, err = st.Collection(PinnedBlobsCol).Replace(ctx, datastore.Eq("pinKey", doc.PinKey), doc, datastore.WithUpsert(true))
	return err
}

func matchesHold(h legalHoldDoc, in api.CheckInput) bool {
	switch h.ScopeType {
	case api.ScopeSpace:
		return h.TargetID != "" && h.TargetID == in.SpaceID
	case api.ScopeFolder:
		if h.SpaceID != "" && in.SpaceID != "" && h.SpaceID != in.SpaceID {
			return false
		}
		return h.TargetID != "" && (h.TargetID == in.NodeID || slices.Contains(in.AncestorIDs, h.TargetID))
	case api.ScopeNode:
		if h.SpaceID != "" && in.SpaceID != "" && h.SpaceID != in.SpaceID {
			return false
		}
		return h.TargetID != "" && h.TargetID == in.NodeID
	case api.ScopeAccount:
		return h.TargetID != "" && in.OwnerAccountID != "" && h.TargetID == in.OwnerAccountID
	default:
		return false
	}
}

func matchesWORM(w wormPolicyDoc, in api.CheckInput) bool {
	if w.SpaceID != "" && in.SpaceID != "" && w.SpaceID != in.SpaceID {
		return false
	}
	switch w.ScopeType {
	case api.ScopeSpace:
		return w.TargetID == in.SpaceID
	case api.ScopeFolder:
		return w.TargetID != "" && (w.TargetID == in.NodeID || slices.Contains(in.AncestorIDs, w.TargetID))
	default:
		return false
	}
}

func computeRetainUntil(nodeCreatedAt, nowMs int64, retentionDays int) int64 {
	durMs := int64(retentionDays) * 24 * 60 * 60 * 1000
	if nodeCreatedAt > 0 {
		return nodeCreatedAt + durMs
	}
	return nowMs + durMs
}

// Store implements api.Store ("retention.store@1") for CRUD governance and GC blob pinning.
type Store struct {
	handle     datastore.Handle
	checker    *Checker
	clock      clock.Source
	runtimeCfg runtimecfg.Reader
}

func NewStore(handle datastore.Handle, checker *Checker, clk clock.Source, rcfg runtimecfg.Reader) *Store {
	return &Store{
		handle:     handle,
		checker:    checker,
		clock:      clk,
		runtimeCfg: rcfg,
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

func (s *Store) ListLegalHolds(ctx context.Context, status, scopeType, spaceID string, page, pageSize int) ([]api.LegalHold, int64, error) {
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	var conds []datastore.Filter
	if stVal := strings.TrimSpace(status); stVal != "" {
		conds = append(conds, datastore.Eq("status", stVal))
	}
	if scVal := strings.TrimSpace(scopeType); scVal != "" {
		conds = append(conds, datastore.Eq("scopeType", scVal))
	}
	if spVal := strings.TrimSpace(spaceID); spVal != "" {
		conds = append(conds, datastore.Eq("spaceId", spVal))
	}
	filter := datastore.All()
	if len(conds) == 1 {
		filter = conds[0]
	} else if len(conds) > 1 {
		filter = datastore.And(conds...)
	}
	col := st.Collection(LegalHoldsCol)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[legalHoldDoc](ctx, col, filter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64(page-1)*int64(pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.LegalHold, 0, len(docs))
	for _, d := range docs {
		out = append(out, toAPILegalHold(d))
	}
	return out, total, nil
}

func (s *Store) CreateLegalHold(ctx context.Context, in api.CreateLegalHoldInput) (api.LegalHold, error) {
	caseNum := strings.TrimSpace(in.CaseNumber)
	name := strings.TrimSpace(in.Name)
	reason := strings.TrimSpace(in.Reason)
	scope := strings.ToLower(strings.TrimSpace(in.ScopeType))
	spaceID := strings.TrimSpace(in.SpaceID)
	targetID := strings.TrimSpace(in.TargetID)
	if name == "" || len(name) > 160 || len(caseNum) > 80 || len(reason) > 1000 || targetID == "" {
		return api.LegalHold{}, api.ErrInvalidInput
	}
	switch scope {
	case api.ScopeSpace:
		if spaceID == "" {
			spaceID = targetID
		}
		targetID = spaceID
	case api.ScopeFolder, api.ScopeNode:
		if spaceID == "" {
			return api.LegalHold{}, api.ErrInvalidInput
		}
	case api.ScopeAccount:
		spaceID = ""
	default:
		return api.LegalHold{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.LegalHold{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return api.LegalHold{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	doc := legalHoldDoc{
		HoldID:     id.String(),
		CaseNumber: caseNum,
		Name:       name,
		Reason:     reason,
		ScopeType:  scope,
		SpaceID:    spaceID,
		TargetID:   targetID,
		Status:     api.HoldStatusActive,
		CreatedBy:  strings.TrimSpace(in.ActorAccountID),
		CreatedAt:  now,
	}
	if err := st.Collection(LegalHoldsCol).Insert(ctx, doc); err != nil {
		return api.LegalHold{}, err
	}
	s.checker.NotifyChanged(ctx, spaceID)
	return toAPILegalHold(doc), nil
}

func (s *Store) ReleaseLegalHold(ctx context.Context, holdID, reason, actorAccountID string) (api.LegalHold, error) {
	holdID = strings.TrimSpace(holdID)
	if holdID == "" {
		return api.LegalHold{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.LegalHold{}, err
	}
	var doc legalHoldDoc
	found, err := st.Collection(LegalHoldsCol).FindOne(ctx, datastore.Eq("holdId", holdID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.LegalHold{}, err
	}
	if !found {
		return api.LegalHold{}, api.ErrNotFound
	}
	if doc.Status == api.HoldStatusReleased {
		return api.LegalHold{}, api.ErrAlreadyReleased
	}
	doc.Status = api.HoldStatusReleased
	doc.ReleasedBy = strings.TrimSpace(actorAccountID)
	doc.ReleasedAt = clock.Now(s.clock).UnixMilli()
	doc.ReleaseReason = strings.TrimSpace(reason)
	if _, err := st.Collection(LegalHoldsCol).Replace(ctx, datastore.Eq("holdId", holdID), doc); err != nil {
		return api.LegalHold{}, err
	}
	// Release explicit pins created specifically for this hold so GC can reclaim unreferenced blobs after grace.
	_, _ = st.Collection(PinnedBlobsCol).DeleteMany(ctx, datastore.And(datastore.Eq("sourceType", "hold"), datastore.Eq("sourceId", holdID))) // Best-effort cleanup of explicit hold pins.
	s.checker.NotifyChanged(ctx, doc.SpaceID)
	return toAPILegalHold(doc), nil
}

func (s *Store) ListWORMPolicies(ctx context.Context, spaceID string, page, pageSize int) ([]api.WORMPolicy, int64, error) {
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	filter := datastore.All()
	if spVal := strings.TrimSpace(spaceID); spVal != "" {
		filter = datastore.Eq("spaceId", spVal)
	}
	col := st.Collection(WORMPoliciesCol)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[wormPolicyDoc](ctx, col, filter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64(page-1)*int64(pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.WORMPolicy, 0, len(docs))
	for _, d := range docs {
		out = append(out, toAPIWORM(d))
	}
	return out, total, nil
}

func (s *Store) CreateWORMPolicy(ctx context.Context, in api.CreateWORMPolicyInput) (api.WORMPolicy, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	name := strings.TrimSpace(in.Name)
	scope := strings.ToLower(strings.TrimSpace(in.ScopeType))
	spaceID := strings.TrimSpace(in.SpaceID)
	targetID := strings.TrimSpace(in.TargetID)
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = api.WORMModeGovernance
	}
	if name == "" || len(name) > 160 || in.RetentionDays < 1 || in.RetentionDays > cfg.DefaultWORMMaxDays {
		return api.WORMPolicy{}, api.ErrInvalidInput
	}
	if mode != api.WORMModeGovernance && mode != api.WORMModeCompliance {
		return api.WORMPolicy{}, api.ErrInvalidInput
	}
	switch scope {
	case api.ScopeSpace:
		if spaceID == "" {
			spaceID = targetID
		}
		targetID = spaceID
		if spaceID == "" {
			return api.WORMPolicy{}, api.ErrInvalidInput
		}
	case api.ScopeFolder:
		if spaceID == "" || targetID == "" {
			return api.WORMPolicy{}, api.ErrInvalidInput
		}
	default:
		return api.WORMPolicy{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.WORMPolicy{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return api.WORMPolicy{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := clock.Now(s.clock).UnixMilli()
	doc := wormPolicyDoc{
		PolicyID:       id.String(),
		Name:           name,
		Description:    strings.TrimSpace(in.Description),
		ScopeType:      scope,
		SpaceID:        spaceID,
		TargetID:       targetID,
		RetentionDays:  in.RetentionDays,
		Mode:           mode,
		ImmutableEdits: in.ImmutableEdits,
		Enabled:        enabled,
		EffectiveFrom:  now,
		CreatedBy:      strings.TrimSpace(in.ActorAccountID),
		CreatedAt:      now,
		UpdatedBy:      strings.TrimSpace(in.ActorAccountID),
		UpdatedAt:      now,
	}
	if err := st.Collection(WORMPoliciesCol).Insert(ctx, doc); err != nil {
		return api.WORMPolicy{}, err
	}
	s.checker.NotifyChanged(ctx, spaceID)
	return toAPIWORM(doc), nil
}

func (s *Store) UpdateWORMPolicy(ctx context.Context, in api.UpdateWORMPolicyInput) (api.WORMPolicy, error) {
	policyID := strings.TrimSpace(in.PolicyID)
	if policyID == "" {
		return api.WORMPolicy{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.WORMPolicy{}, err
	}
	var doc wormPolicyDoc
	found, err := st.Collection(WORMPoliciesCol).FindOne(ctx, datastore.Eq("policyId", policyID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.WORMPolicy{}, err
	}
	if !found {
		return api.WORMPolicy{}, api.ErrNotFound
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if doc.Mode == api.WORMModeCompliance && doc.Enabled {
		if in.Enabled != nil && !*in.Enabled {
			return api.WORMPolicy{}, api.ErrComplianceProtected
		}
		if in.RetentionDays != nil && *in.RetentionDays < doc.RetentionDays {
			return api.WORMPolicy{}, api.ErrComplianceProtected
		}
		if in.ImmutableEdits != nil && doc.ImmutableEdits && !*in.ImmutableEdits {
			return api.WORMPolicy{}, api.ErrComplianceProtected
		}
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 160 {
			return api.WORMPolicy{}, api.ErrInvalidInput
		}
		doc.Name = n
	}
	if in.Description != nil {
		doc.Description = strings.TrimSpace(*in.Description)
	}
	if in.RetentionDays != nil {
		if *in.RetentionDays < 1 || *in.RetentionDays > cfg.DefaultWORMMaxDays {
			return api.WORMPolicy{}, api.ErrInvalidInput
		}
		doc.RetentionDays = *in.RetentionDays
	}
	if in.ImmutableEdits != nil {
		doc.ImmutableEdits = *in.ImmutableEdits
	}
	if in.Enabled != nil {
		doc.Enabled = *in.Enabled
	}
	doc.UpdatedBy = strings.TrimSpace(in.ActorAccountID)
	doc.UpdatedAt = clock.Now(s.clock).UnixMilli()
	if _, err := st.Collection(WORMPoliciesCol).Replace(ctx, datastore.Eq("policyId", policyID), doc); err != nil {
		return api.WORMPolicy{}, err
	}
	s.checker.NotifyChanged(ctx, doc.SpaceID)
	return toAPIWORM(doc), nil
}

func (s *Store) DeleteWORMPolicy(ctx context.Context, policyID, _ string) error {
	policyID = strings.TrimSpace(policyID)
	if policyID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var doc wormPolicyDoc
	found, err := st.Collection(WORMPoliciesCol).FindOne(ctx, datastore.Eq("policyId", policyID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if doc.Mode == api.WORMModeCompliance && doc.Enabled {
		return api.ErrComplianceProtected
	}
	if _, err := st.Collection(WORMPoliciesCol).DeleteOne(ctx, datastore.Eq("policyId", policyID)); err != nil {
		return err
	}
	s.checker.NotifyChanged(ctx, doc.SpaceID)
	return nil
}

func (s *Store) SpaceStatus(ctx context.Context, spaceID string) (api.SpaceRetentionStatus, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return api.SpaceRetentionStatus{}, api.ErrInvalidInput
	}
	rules, err := s.checker.loadActiveForSpace(ctx, spaceID)
	if err != nil {
		return api.SpaceRetentionStatus{}, err
	}
	out := api.SpaceRetentionStatus{
		SpaceID:      spaceID,
		Holds:        make([]api.LegalHold, 0, len(rules.holds)),
		WORMPolicies: make([]api.WORMPolicy, 0, len(rules.worms)),
	}
	for _, h := range rules.holds {
		if h.ScopeType == api.ScopeAccount {
			continue
		}
		out.Holds = append(out.Holds, toAPILegalHold(h))
	}
	for _, w := range rules.worms {
		if w.Enabled {
			out.WORMPolicies = append(out.WORMPolicies, toAPIWORM(w))
		}
	}
	out.HasLegalHold = len(out.Holds) > 0
	out.HasWORM = len(out.WORMPolicies) > 0
	return out, nil
}

// PinnedBlobHashes returns all blob SHA-256 digests pinned by active Legal Holds or unexpired WORM rules
// for blobs.gc-sweep ("blobs.uses@1").
func (s *Store) PinnedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	docs, err := datastore.FindAll[pinnedBlobDoc](ctx, st.Collection(PinnedBlobsCol), datastore.Or(
		datastore.Eq("retainUntil", int64(0)),
		datastore.Gt("retainUntil", now),
	), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		if len(d.BlobHash) == 64 {
			out[d.BlobHash] = struct{}{}
		}
	}
	return out, nil
}

func toAPILegalHold(d legalHoldDoc) api.LegalHold {
	return api.LegalHold{
		HoldID:        d.HoldID,
		CaseNumber:    d.CaseNumber,
		Name:          d.Name,
		Reason:        d.Reason,
		ScopeType:     d.ScopeType,
		SpaceID:       d.SpaceID,
		TargetID:      d.TargetID,
		Status:        d.Status,
		CreatedBy:     d.CreatedBy,
		CreatedAt:     d.CreatedAt,
		ReleasedBy:    d.ReleasedBy,
		ReleasedAt:    d.ReleasedAt,
		ReleaseReason: d.ReleaseReason,
	}
}

func toAPIWORM(d wormPolicyDoc) api.WORMPolicy {
	return api.WORMPolicy{
		PolicyID:       d.PolicyID,
		Name:           d.Name,
		Description:    d.Description,
		ScopeType:      d.ScopeType,
		SpaceID:        d.SpaceID,
		TargetID:       d.TargetID,
		RetentionDays:  d.RetentionDays,
		Mode:           d.Mode,
		ImmutableEdits: d.ImmutableEdits,
		Enabled:        d.Enabled,
		EffectiveFrom:  d.EffectiveFrom,
		CreatedBy:      d.CreatedBy,
		CreatedAt:      d.CreatedAt,
		UpdatedBy:      d.UpdatedBy,
		UpdatedAt:      d.UpdatedAt,
	}
}
