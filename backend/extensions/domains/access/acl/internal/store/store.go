package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/engine"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID                = "domains.acl"
	spacesOwnerID          = "domains.spaces"
	colRules               = "acl_rules"
	colNodePolicies        = "acl_node_policies"
	colPresets             = "acl_presets"
	colEpochs              = "acl_epochs"
	snapCacheTTL           = 120 * time.Second
	aclInvalidationChannel = "acl:space-invalidated"
)

type aclInvalidationMsg struct {
	SpaceID string `json:"spaceId,omitempty"`
}

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

// TeamsMembership structurally matches teams.membership@1.
type TeamsMembership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type AccountOrgContext = struct {
	DirectTeams      []TeamMembershipEntry
	EffectiveTeamIDs []string
	ManagedTeamIDs   []string
	OrgCeilings      []OrgCeilingEntry
	ManagerAccountID string
	AncestorManagers []string
	PrimaryTeamID    string
	SubordinateIDs   []string
}

type TeamOwnerRef = struct {
	TeamID          string
	TeamName        string
	LeadAccountID   string
	OwnerAccountIDs []string
}

type teamsOrgContextReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
}

type teamsOwnerResolver interface {
	ResolveTeamOwners(ctx context.Context, teamID string, includeAncestors bool) ([]TeamOwnerRef, error)
}

type teamsStewardResolver interface {
	ResolveTeamStewards(ctx context.Context, teamID string, includeAncestors, includeManagers bool) ([]TeamOwnerRef, error)
}

// RBACUserRoles structurally matches rbac.user-roles@1.
type RBACUserRoles interface {
	RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error)
}

type rbacCachedUserRoles interface {
	EffectiveRolesCached(ctx context.Context, accountID string) ([]string, error)
	RoleAssignmentEpoch(ctx context.Context) (int64, error)
}

// SpaceMeta structurally matches spaces.node-lookup@1 SpaceMeta.
type SpaceMeta = struct {
	Exists         bool
	SpaceID        string
	Slug           string
	Name           string
	OwnerAccountID string
	OwnerTeamID    string
}

type SpaceMetaLookup interface {
	LookupSpaceMeta(ctx context.Context, spaceID string) (SpaceMeta, error)
}

type SpaceStewardLookup interface {
	LookupSpaceStewardTeamIDs(ctx context.Context, spaceID string) ([]string, error)
}

type ruleDoc struct {
	RuleID            string   `json:"ruleId"`
	SpaceID           string   `json:"spaceId"`
	TargetKind        string   `json:"targetKind"`
	TargetID          string   `json:"targetId"`
	TargetAncestorIDs []string `json:"targetAncestorIds"`
	PrincipalKind     string   `json:"principalKind"`
	PrincipalID       string   `json:"principalId,omitempty"`
	IncludeSubteams   *bool    `json:"includeSubteams,omitempty"`
	TeamRoleScope     string   `json:"teamRoleScope,omitempty"`
	Effect            string   `json:"effect"`
	Capabilities      []string `json:"capabilities"`
	PresetKey         string   `json:"presetKey,omitempty"`
	InheritToChildren bool     `json:"inheritToChildren"`
	ExpiresAt         *int64   `json:"expiresAt,omitempty"`
	Note              string   `json:"note,omitempty"`
	CreatedBy         string   `json:"createdBy"`
	CreatedAt         int64    `json:"createdAt"`
	UpdatedAt         int64    `json:"updatedAt"`
}

type nodePolicyDoc struct {
	SpaceID          string   `json:"spaceId"`
	NodeID           string   `json:"nodeId"`
	InheritParent    bool     `json:"inheritParent"`
	RequireStepUp2FA bool     `json:"requireStepUp2FA,omitempty"`
	ApprovalRequired bool     `json:"approvalRequired,omitempty"`
	AllowedCIDRs     []string `json:"allowedCidrs,omitempty"`
	UpdatedBy        string   `json:"updatedBy,omitempty"`
	UpdatedAt        int64    `json:"updatedAt"`
}

func toNodePolicy(d nodePolicyDoc) api.NodePolicy {
	cidrs := d.AllowedCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	return api.NodePolicy{
		SpaceID:          d.SpaceID,
		NodeID:           d.NodeID,
		InheritParent:    d.InheritParent,
		RequireStepUp2FA: d.RequireStepUp2FA,
		ApprovalRequired: d.ApprovalRequired,
		AllowedCIDRs:     cidrs,
		UpdatedBy:        d.UpdatedBy,
		UpdatedAt:        d.UpdatedAt,
	}
}

type presetDoc struct {
	PresetID          string   `json:"presetId"`
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Builtin           bool     `json:"builtin"`
	AllowCapabilities []string `json:"allowCapabilities"`
	DenyCapabilities  []string `json:"denyCapabilities"`
	CreatedAt         int64    `json:"createdAt"`
	UpdatedAt         int64    `json:"updatedAt"`
}

type epochDoc struct {
	SpaceID string `json:"spaceId"`
	Epoch   int64  `json:"epoch"`
}

func toRule(d ruleDoc) api.Rule {
	anc := d.TargetAncestorIDs
	if anc == nil {
		anc = []string{}
	}
	caps := d.Capabilities
	if caps == nil {
		caps = []string{}
	}
	includeSub := true
	if d.IncludeSubteams != nil {
		includeSub = *d.IncludeSubteams
	}
	roleScope := d.TeamRoleScope
	if roleScope == "" {
		roleScope = api.TeamRoleScopeAny
	}
	return api.Rule{
		RuleID:            d.RuleID,
		SpaceID:           d.SpaceID,
		TargetKind:        d.TargetKind,
		TargetID:          d.TargetID,
		TargetAncestorIDs: anc,
		PrincipalKind:     engine.NormalizePrincipalKind(d.PrincipalKind),
		PrincipalID:       d.PrincipalID,
		IncludeSubteams:   includeSub,
		TeamRoleScope:     roleScope,
		Effect:            d.Effect,
		Capabilities:      caps,
		PresetKey:         d.PresetKey,
		InheritToChildren: d.InheritToChildren,
		ExpiresAt:         d.ExpiresAt,
		Note:              d.Note,
		CreatedBy:         d.CreatedBy,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func toPreset(d presetDoc) api.Preset {
	allow := d.AllowCapabilities
	if allow == nil {
		allow = []string{}
	}
	deny := d.DenyCapabilities
	if deny == nil {
		deny = []string{}
	}
	return api.Preset{
		PresetID:          d.PresetID,
		Key:               d.Key,
		Name:              d.Name,
		Description:       d.Description,
		Builtin:           d.Builtin,
		AllowCapabilities: allow,
		DenyCapabilities:  deny,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

// Schemas declares all collections and indexes owned by domains.acl.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colRules,
			Indexes: []datastore.IndexSpec{
				{Name: "ruleId_unique", Keys: []datastore.IndexKey{{Field: "ruleId"}}, Unique: true},
				{Name: "space_target", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "targetKind"}, {Field: "targetId"}}},
				{Name: "principal_space", Keys: []datastore.IndexKey{{Field: "principalKind"}, {Field: "principalId"}, {Field: "spaceId"}}},
				{Name: "effect_space", Keys: []datastore.IndexKey{{Field: "effect"}, {Field: "spaceId"}}},
				{Name: "expiresAt_idx", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
		{
			Collection: colNodePolicies,
			Indexes: []datastore.IndexSpec{
				{Name: "space_node_unique", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "policy_updatedAt", Keys: []datastore.IndexKey{{Field: "updatedAt", Desc: true}}},
				{Name: "policy_stepup_space", Keys: []datastore.IndexKey{{Field: "requireStepUp2FA"}, {Field: "spaceId"}, {Field: "updatedAt", Desc: true}}},
				{Name: "policy_approval_space", Keys: []datastore.IndexKey{{Field: "approvalRequired"}, {Field: "spaceId"}, {Field: "updatedAt", Desc: true}}},
				{Name: "policy_inherit_space", Keys: []datastore.IndexKey{{Field: "inheritParent"}, {Field: "spaceId"}, {Field: "updatedAt", Desc: true}}},
			},
		},
		{
			Collection: colPresets,
			Indexes: []datastore.IndexSpec{
				{Name: "presetId_unique", Keys: []datastore.IndexKey{{Field: "presetId"}}, Unique: true},
				{Name: "key_unique", Keys: []datastore.IndexKey{{Field: "key"}}, Unique: true},
			},
		},
		{
			Collection: colEpochs,
			Indexes: []datastore.IndexSpec{
				{Name: "spaceId_unique", Keys: []datastore.IndexKey{{Field: "spaceId"}}, Unique: true},
			},
		},
	}
}

// Descriptor registers domains.acl on the default Data datastore role and seeds builtin presets.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "access",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colRules, colNodePolicies, colPresets, colEpochs},
		TxPartners:  []string{spacesOwnerID},
		Order:       44,
	}.WithSchemas(Schemas(), seedBuiltinPresets)
}

func seedBuiltinPresets(ctx context.Context, ds datastore.Store) error {
	presets := engine.BuiltinPresets(time.Now().UTC().UnixMilli())
	seeds := make([]datastore.SeedRecord, 0, len(presets))
	for _, p := range presets {
		allow := p.AllowCapabilities
		if allow == nil {
			allow = []string{}
		}
		deny := p.DenyCapabilities
		if deny == nil {
			deny = []string{}
		}
		seeds = append(seeds, datastore.SeedRecord{Filter: datastore.Eq("key", p.Key), Document: presetDoc{
			PresetID: p.PresetID, Key: p.Key, Name: p.Name, Description: p.Description, Builtin: true,
			AllowCapabilities: allow, DenyCapabilities: deny, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		}})
	}
	return datastore.EnsureSeeds(ctx, ds, colPresets, seeds)
}

type GuestScopeLookup interface {
	ResolveGuestScope(ctx context.Context, accountID string) (isGuest bool, allowedSpaceIDs []string, err error)
}

type Store struct {
	handle      datastore.Handle
	teams       TeamsMembership
	rbacRoles   RBACUserRoles
	guestScope  GuestScopeLookup
	runtimeCfg  runtimecfg.Reader
	spaceLookup any
	cache       hotcache.Namespace
	realtime    realtime.Publisher
	broker      realtime.Broker
	clock       clock.Source
}

func (s *Store) SetGuestScope(gs GuestScopeLookup) {
	s.guestScope = gs
}

func New(handle datastore.Handle, teams TeamsMembership, factory hotcache.Factory, rt realtime.Publisher, clk clock.Source) (*Store, error) {
	return NewWithBroker(handle, teams, factory, rt, nil, clk)
}

func NewWithBroker(handle datastore.Handle, teams TeamsMembership, factory hotcache.Factory, rt realtime.Publisher, broker realtime.Broker, clk clock.Source) (*Store, error) {
	return NewFull(handle, teams, nil, nil, nil, factory, rt, broker, clk)
}

func NewFull(
	handle datastore.Handle,
	teams TeamsMembership,
	rbacRoles RBACUserRoles,
	runtimeCfg runtimecfg.Reader,
	spaceLookup any,
	factory hotcache.Factory,
	rt realtime.Publisher,
	broker realtime.Broker,
	clk clock.Source,
) (*Store, error) {
	s := &Store{
		handle:      handle,
		teams:       teams,
		rbacRoles:   rbacRoles,
		runtimeCfg:  runtimeCfg,
		spaceLookup: spaceLookup,
		realtime:    rt,
		broker:      broker,
		clock:       clk,
	}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "acl-space-snapshots",
			MaxEntries: 2048,
			DefaultTTL: snapCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		s.cache = ns
	}
	return s, nil
}

// Unit attaches cross-node ACL snapshot cache invalidation to the host lifecycle.
func (s *Store) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if s.broker == nil {
				return nil
			}
			unsub, err := s.broker.Subscribe(ctx, aclInvalidationChannel, func(_ context.Context, payload []byte) {
				if s.cache == nil {
					return
				}
				var msg aclInvalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.SpaceID == "" {
					s.cache.Purge()
					return
				}
				s.cache.Delete("snap:" + msg.SpaceID)
				s.cache.Delete("epoch:" + msg.SpaceID)
			})
			if err != nil {
				return err
			}
			return res.Defer("acl-cache-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

// PurgeCaches flushes cached ACL snapshots and space epochs locally and across nodes.
func (s *Store) PurgeCaches() {
	if s.cache != nil {
		s.cache.Purge()
	}
	if s.broker != nil {
		if raw, err := json.Marshal(aclInvalidationMsg{SpaceID: ""}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cluster purge broadcast; local L1 cache is already cleared.
			_ = s.broker.Publish(pubCtx, aclInvalidationChannel, raw)
			cancel()
		}
	}
}

func (s *Store) bumpSpaceEpoch(ctx context.Context, st datastore.Store, spaceID string) (int64, error) {
	var updated epochDoc
	_, err := st.Collection(colEpochs).FindOneAndUpdate(
		ctx,
		datastore.Eq("spaceId", spaceID),
		datastore.NewUpdate().Inc("epoch", int64(1)),
		&updated,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	return updated.Epoch, err
}

func (s *Store) invalidateSpace(ctx context.Context, spaceID string, newEpoch int64) {
	datastore.AfterCommit(ctx, func() {
		if s.cache != nil {
			s.cache.Delete("snap:" + spaceID)
			s.cache.Delete("epoch:" + spaceID)
		}
		if s.broker != nil {
			if raw, err := json.Marshal(aclInvalidationMsg{SpaceID: spaceID}); err == nil {
				pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				// Best-effort cross-node ACL invalidation; local cache is already evicted.
				_ = s.broker.Publish(pubCtx, aclInvalidationChannel, raw)
				cancel()
			}
		}
		if s.realtime != nil && spaceID != "" {
			payload, _ := json.Marshal(map[string]any{"spaceId": spaceID, "aclEpoch": newEpoch})
			rtCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort realtime room notification after commit.
			_ = realtime.PublishRoom(rtCtx, s.realtime, "space:"+spaceID, "space.acl_changed", payload)
			cancel()
		}
	})
}

func (s *Store) combinedExternalEpoch(ctx context.Context) (int64, error) {
	var teamEp int64
	if s.teams != nil {
		te, err := s.teams.MembershipEpoch(ctx)
		if err != nil {
			return 0, err
		}
		teamEp = te
	}
	var rbacEp int64
	if s.rbacRoles != nil {
		if cached, ok := s.rbacRoles.(rbacCachedUserRoles); ok {
			if re, err := cached.RoleAssignmentEpoch(ctx); err == nil {
				rbacEp = re
			}
		}
	}
	return teamEp + rbacEp, nil
}

// SpaceACLEpochs batch-loads ACL epochs for multiple spaces in at most 1 datastore RTT.
func (s *Store) SpaceACLEpochs(ctx context.Context, spaceIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(spaceIDs))
	if len(spaceIDs) == 0 {
		return out, nil
	}
	extEp, err := s.combinedExternalEpoch(ctx)
	if err != nil {
		return nil, err
	}
	fresh := hotcache.IsFreshRead(ctx)
	var missing []string
	seen := make(map[string]bool, len(spaceIDs))
	for _, id := range spaceIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if s.cache != nil && !fresh {
			if v, ok := s.cache.Get(ctx, "epoch:"+id); ok {
				if ep, ok := v.(int64); ok {
					out[id] = ep*1_000_000 + extEp
					continue
				}
			}
		}
		missing = append(missing, id)
	}
	if len(missing) > 0 {
		cacheEpoch := hotcache.Epoch(s.cache)
		st, err := s.store()
		if err != nil {
			return nil, err
		}
		docs, err := datastore.FindAll[epochDoc](ctx, st.Collection(colEpochs),
			datastore.In("spaceId", missing...), datastore.WithPrimaryRead())
		if err != nil {
			return nil, err
		}
		bySpace := make(map[string]int64, len(docs))
		for _, d := range docs {
			bySpace[d.SpaceID] = d.Epoch
		}
		for _, id := range missing {
			ep := bySpace[id]
			if s.cache != nil {
				hotcache.SetIfEpoch(ctx, s.cache, "epoch:"+id, hotcache.Entry{Value: ep}, cacheEpoch)
			}
			out[id] = ep*1_000_000 + extEp
		}
	}
	return out, nil
}

func (s *Store) SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error) {
	spaceEp, err := hotcache.GetOrLoad(ctx, s.cache, "epoch:"+spaceID, func(loadCtx context.Context) (int64, error) {
		st, err := s.store()
		if err != nil {
			return 0, err
		}
		var d epochDoc
		found, err := st.Collection(colEpochs).FindOne(loadCtx, datastore.Eq("spaceId", spaceID), &d, datastore.WithOnePrimaryRead())
		if err != nil {
			return 0, err
		}
		if !found {
			return 0, nil
		}
		return d.Epoch, nil
	})
	if err != nil {
		return 0, err
	}
	extEp, err := s.combinedExternalEpoch(ctx)
	if err != nil {
		return 0, err
	}
	return spaceEp*1_000_000 + extEp, nil
}

func (s *Store) loadSpaceSnapshot(ctx context.Context, spaceID string) (engine.SpaceSnapshot, error) {
	return hotcache.GetOrLoad(ctx, s.cache, "snap:"+spaceID, func(loadCtx context.Context) (engine.SpaceSnapshot, error) {
		st, err := s.store()
		if err != nil {
			return engine.SpaceSnapshot{}, err
		}
		var ruleDocs []ruleDoc
		var policyDocs []nodePolicyDoc
		if err := datastore.ExecuteReadBatch(loadCtx, st, []datastore.ReadOp{
			datastore.FindAllOp(colRules, datastore.Eq("spaceId", spaceID), &ruleDocs, datastore.WithPrimaryRead()),
			datastore.FindAllOp(colNodePolicies, datastore.Eq("spaceId", spaceID), &policyDocs, datastore.WithPrimaryRead()),
		}); err != nil {
			return engine.SpaceSnapshot{}, err
		}
		return buildSpaceSnapshot(spaceID, ruleDocs, policyDocs), nil
	})
}

func buildSpaceSnapshot(spaceID string, ruleDocs []ruleDoc, policyDocs []nodePolicyDoc) engine.SpaceSnapshot {
	snap := engine.SpaceSnapshot{
		SpaceID:          spaceID,
		BreakInheritance: make(map[string]bool),
		Policies:         make(map[string]api.NodePolicy),
		Rules:            make([]api.Rule, 0, len(ruleDocs)),
	}
	for _, d := range ruleDocs {
		snap.Rules = append(snap.Rules, toRule(d))
	}
	for _, d := range policyDocs {
		snap.Policies[d.NodeID] = toNodePolicy(d)
		if !d.InheritParent {
			snap.BreakInheritance[d.NodeID] = true
		}
	}
	return snap
}

func (s *Store) loadSpaceSnapshotsBatch(ctx context.Context, st datastore.Store, spaceIDs []string) (map[string]engine.SpaceSnapshot, error) {
	out := make(map[string]engine.SpaceSnapshot, len(spaceIDs))
	fresh := hotcache.IsFreshRead(ctx)
	var missing []string
	for _, id := range spaceIDs {
		if s.cache != nil && !fresh {
			if v, ok := s.cache.Get(ctx, "snap:"+id); ok {
				if snap, ok := v.(engine.SpaceSnapshot); ok {
					out[id] = snap
					continue
				}
			}
		}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return out, nil
	}
	cacheEpoch := hotcache.Epoch(s.cache)
	var allRules []ruleDoc
	var allPolicies []nodePolicyDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.FindAllOp(colRules, datastore.In("spaceId", missing...), &allRules, datastore.WithPrimaryRead()),
		datastore.FindAllOp(colNodePolicies, datastore.In("spaceId", missing...), &allPolicies, datastore.WithPrimaryRead()),
	}); err != nil {
		return nil, err
	}
	rulesBySpace := make(map[string][]ruleDoc, len(missing))
	for _, r := range allRules {
		rulesBySpace[r.SpaceID] = append(rulesBySpace[r.SpaceID], r)
	}
	polsBySpace := make(map[string][]nodePolicyDoc, len(missing))
	for _, p := range allPolicies {
		polsBySpace[p.SpaceID] = append(polsBySpace[p.SpaceID], p)
	}
	for _, id := range missing {
		snap := buildSpaceSnapshot(id, rulesBySpace[id], polsBySpace[id])
		if s.cache != nil {
			hotcache.SetIfEpoch(ctx, s.cache, "snap:"+id, hotcache.Entry{Value: snap}, cacheEpoch)
		}
		out[id] = snap
	}
	return out, nil
}

func (s *Store) resolvePrincipals(ctx context.Context, accountID string) (engine.Principals, error) {
	return s.resolvePrincipalsForSpace(ctx, accountID, "")
}

func (s *Store) Evaluate(ctx context.Context, in api.EvaluateInput) (api.Decision, error) {
	if in.SuperAdmin {
		return api.Decision{Capabilities: api.AllCapabilities(), TraverseOnly: false}, nil
	}
	snap, err := s.loadSpaceSnapshot(ctx, in.SpaceID)
	if err != nil {
		return api.Decision{}, err
	}
	princ, err := s.resolvePrincipalsForSpace(ctx, in.AccountID, in.SpaceID)
	if err != nil {
		return api.Decision{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	traverse := engine.ComputeTraverseAncestors(snap, princ, now)
	return engine.EvaluateWithTraverse(snap, princ, in.NodeID, in.AncestorIDs, traverse, now, false), nil
}

func (s *Store) EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []api.NodeTarget) (map[string]api.Decision, error) {
	out := make(map[string]api.Decision, len(targets))
	if superAdmin {
		all := api.AllCapabilities()
		for _, t := range targets {
			out[t.NodeID] = api.Decision{Capabilities: slices.Clone(all), TraverseOnly: false}
		}
		return out, nil
	}
	snap, err := s.loadSpaceSnapshot(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	princ, err := s.resolvePrincipalsForSpace(ctx, accountID, spaceID)
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	traverse := engine.ComputeTraverseAncestors(snap, princ, now)
	for _, t := range targets {
		out[t.NodeID] = engine.EvaluateWithTraverse(snap, princ, t.NodeID, t.AncestorIDs, traverse, now, false)
	}
	return out, nil
}

func (s *Store) Explain(ctx context.Context, in api.EvaluateInput) (api.ExplainResult, error) {
	snap, err := s.loadSpaceSnapshot(ctx, in.SpaceID)
	if err != nil {
		return api.ExplainResult{}, err
	}
	princ, err := s.resolvePrincipalsForSpace(ctx, in.AccountID, in.SpaceID)
	if err != nil {
		return api.ExplainResult{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	res := engine.EvaluateNode(snap, princ, in.NodeID, in.AncestorIDs, now, in.SuperAdmin)
	if len(res.Effective) == 0 && !in.SuperAdmin && in.NodeID != "" {
		traverse := engine.ComputeTraverseAncestors(snap, princ, now)
		if _, ok := traverse[in.NodeID]; ok {
			res.TraverseOnly = true
		}
	}
	return res, nil
}

func (s *Store) AccessibleSpaceIDs(ctx context.Context, accountID string) ([]string, error) {
	if accountID == "" {
		return []string{}, nil
	}
	princ, err := s.resolvePrincipals(ctx, accountID)
	if err != nil {
		return nil, err
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	principalClauses := []datastore.Filter{
		datastore.And(datastore.Eq("principalKind", api.PrincipalUser), datastore.Eq("principalId", accountID)),
	}
	if !princ.IsExternalGuest {
		principalClauses = append(principalClauses, datastore.Eq("principalKind", api.PrincipalAllUsers))
	}
	if princ.IsExternalGuest && len(princ.AllowedSpaceIDs) == 0 {
		return []string{}, nil
	}
	if len(princ.TeamIDs) > 0 {
		tids := make([]string, 0, len(princ.TeamIDs))
		for id := range princ.TeamIDs {
			tids = append(tids, id)
		}
		principalClauses = append(principalClauses, datastore.And(
			datastore.Eq("principalKind", api.PrincipalTeam),
			datastore.In("principalId", tids...),
		))
	}
	if princ.EnableRolePrincipals && len(princ.EffectiveRoles) > 0 {
		rnames := make([]string, 0, len(princ.EffectiveRoles))
		for rn := range princ.EffectiveRoles {
			rnames = append(rnames, rn)
		}
		principalClauses = append(principalClauses, datastore.And(
			datastore.Eq("principalKind", api.PrincipalRole),
			datastore.In("principalId", rnames...),
		))
	}
	now := clock.Now(s.clock).UnixMilli()
	filter := datastore.And(
		datastore.Eq("effect", api.EffectAllow),
		datastore.Or(principalClauses...),
		datastore.Or(
			datastore.Exists("expiresAt", false),
			datastore.Eq("expiresAt", nil),
			datastore.Gt("expiresAt", now),
		),
	)
	rows, err := datastore.FindAll[struct {
		SpaceID      string   `json:"spaceId"`
		Capabilities []string `json:"capabilities"`
	}](
		ctx,
		st.Collection(colRules),
		filter,
		datastore.WithProjection("spaceId", "capabilities"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.SpaceID != "" && slices.Contains(row.Capabilities, api.CapBrowse) {
			if princ.IsExternalGuest {
				if _, ok := princ.AllowedSpaceIDs[row.SpaceID]; !ok {
					continue
				}
			}
			seen[row.SpaceID] = struct{}{}
		}
	}
	candidates := make([]string, 0, len(seen))
	for spaceID := range seen {
		candidates = append(candidates, spaceID)
	}
	snaps, err := s.loadSpaceSnapshotsBatch(ctx, st, candidates)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(candidates))
	for _, spaceID := range candidates {
		snap, ok := snaps[spaceID]
		if !ok {
			continue
		}
		evRoot := engine.EvaluateNode(snap, princ, "", nil, now, false)
		if slices.Contains(evRoot.Effective, api.CapBrowse) {
			out = append(out, spaceID)
			continue
		}
		if len(engine.ComputeTraverseAncestors(snap, princ, now)) > 0 {
			out = append(out, spaceID)
			continue
		}
		// Check direct root-child node grants (whose ancestor list is empty!).
		for _, r := range snap.Rules {
			if r.TargetKind == api.TargetNode && r.Effect == api.EffectAllow && len(r.TargetAncestorIDs) == 0 && princ.Matches(r) && slices.Contains(r.Capabilities, api.CapBrowse) {
				evNode := engine.EvaluateNode(snap, princ, r.TargetID, nil, now, false)
				if slices.Contains(evNode.Effective, api.CapBrowse) {
					out = append(out, spaceID)
					break
				}
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *Store) InitSpaceOwner(ctx context.Context, spaceID, ownerAccountID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	ruleID, err := engine.NewID(time.UnixMilli(now))
	if err != nil {
		return err
	}
	doc := ruleDoc{
		RuleID:            ruleID,
		SpaceID:           spaceID,
		TargetKind:        api.TargetSpace,
		TargetID:          spaceID,
		TargetAncestorIDs: []string{},
		PrincipalKind:     api.PrincipalUser,
		PrincipalID:       ownerAccountID,
		Effect:            api.EffectAllow,
		Capabilities:      api.AllCapabilities(),
		PresetKey:         "manager",
		InheritToChildren: true,
		Note:              "Space owner initial full permission",
		CreatedBy:         ownerAccountID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		rulesCol := st.Collection(colRules)
		var existing ruleDoc
		found, err := rulesCol.FindOne(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("targetKind", api.TargetSpace),
				datastore.Eq("targetId", spaceID),
				datastore.Eq("principalKind", api.PrincipalUser),
				datastore.Eq("principalId", ownerAccountID),
				datastore.Eq("effect", api.EffectAllow),
			),
			&existing,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return err
		}
		if !found {
			if err := rulesCol.Insert(txCtx, doc); err != nil {
				return err
			}
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

// TransferSpaceOwner grants full space-level manager permissions to toAccountID and updates or
// removes fromAccountID's space-level rule according to keepPreviousAs ("editor" | "viewer" | "none").
func (s *Store) TransferSpaceOwner(ctx context.Context, spaceID, fromAccountID, toAccountID, keepPreviousAs, actorID string, now int64) error {
	spaceID = strings.TrimSpace(spaceID)
	toAccountID = strings.TrimSpace(toAccountID)
	fromAccountID = strings.TrimSpace(fromAccountID)
	if spaceID == "" || toAccountID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	ruleID, err := engine.NewID(time.UnixMilli(now))
	if err != nil {
		return err
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		rulesCol := st.Collection(colRules)
		targetFilter := datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("targetKind", api.TargetSpace),
			datastore.Eq("targetId", spaceID),
			datastore.Eq("principalKind", api.PrincipalUser),
			datastore.Eq("principalId", toAccountID),
			datastore.Eq("effect", api.EffectAllow),
		)
		var existing ruleDoc
		found, err := rulesCol.FindOne(txCtx, targetFilter, &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			if err := rulesCol.Insert(txCtx, ruleDoc{
				RuleID:            ruleID,
				SpaceID:           spaceID,
				TargetKind:        api.TargetSpace,
				TargetID:          spaceID,
				TargetAncestorIDs: []string{},
				PrincipalKind:     api.PrincipalUser,
				PrincipalID:       toAccountID,
				Effect:            api.EffectAllow,
				Capabilities:      api.AllCapabilities(),
				PresetKey:         "manager",
				InheritToChildren: true,
				Note:              "Space ownership transfer",
				CreatedBy:         actorID,
				CreatedAt:         now,
				UpdatedAt:         now,
			}); err != nil {
				return err
			}
		} else {
			if _, err := rulesCol.UpdateOne(txCtx,
				datastore.Eq("ruleId", existing.RuleID),
				datastore.NewUpdate().
					Set("capabilities", api.AllCapabilities()).
					Set("presetKey", "manager").
					Set("inheritToChildren", true).
					Set("updatedAt", now),
			); err != nil {
				return err
			}
		}
		if fromAccountID != "" && fromAccountID != toAccountID {
			prevFilter := datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("targetKind", api.TargetSpace),
				datastore.Eq("targetId", spaceID),
				datastore.Eq("principalKind", api.PrincipalUser),
				datastore.Eq("principalId", fromAccountID),
				datastore.Eq("effect", api.EffectAllow),
			)
			switch strings.ToLower(strings.TrimSpace(keepPreviousAs)) {
			case "none":
				if _, err := rulesCol.DeleteMany(txCtx, prevFilter); err != nil {
					return err
				}
			case "viewer":
				viewerCaps := []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapHistoryView}
				if _, err := rulesCol.UpdateMany(txCtx, prevFilter, datastore.NewUpdate().Set("capabilities", viewerCaps).Set("presetKey", "viewer").Set("updatedAt", now)); err != nil {
					return err
				}
			case "editor":
				editorCaps := []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapCreate, api.CapEdit, api.CapRenameMove, api.CapHistoryView}
				if _, err := rulesCol.UpdateMany(txCtx, prevFilter, datastore.NewUpdate().Set("capabilities", editorCaps).Set("presetKey", "editor").Set("updatedAt", now)); err != nil {
					return err
				}
			}
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) SyncNodeAncestors(ctx context.Context, spaceID string, nodeAncestors map[string][]string, now int64) error {
	if len(nodeAncestors) == 0 {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		rulesCol := st.Collection(colRules)
		// rtt-guard:bounded per-moved-subtree node ancestor rewrite inside single space transaction
		for nodeID, anc := range nodeAncestors {
			cleanAnc := anc
			if cleanAnc == nil {
				cleanAnc = []string{}
			}
			if _, err := rulesCol.UpdateMany(
				txCtx,
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.Eq("targetKind", api.TargetNode),
					datastore.Eq("targetId", nodeID),
				),
				datastore.NewUpdate().Set("targetAncestorIds", cleanAnc).Set("updatedAt", now),
			); err != nil {
				return err
			}
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) PurgeNodeRules(ctx context.Context, spaceID string, nodeIDs []string, _ int64) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := st.Collection(colRules).DeleteMany(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("targetKind", api.TargetNode),
				datastore.In("targetId", nodeIDs...),
			),
		); err != nil {
			return err
		}
		if _, err := st.Collection(colNodePolicies).DeleteMany(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.In("nodeId", nodeIDs...),
			),
		); err != nil {
			return err
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) PurgeSpaceRules(ctx context.Context, spaceID string) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := st.Collection(colRules).DeleteMany(txCtx, datastore.Eq("spaceId", spaceID)); err != nil {
			return err
		}
		if _, err := st.Collection(colNodePolicies).DeleteMany(txCtx, datastore.Eq("spaceId", spaceID)); err != nil {
			return err
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) ListPresets(ctx context.Context) ([]api.Preset, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[presetDoc](
		ctx,
		st.Collection(colPresets),
		datastore.All(),
		datastore.WithSort(datastore.Desc("builtin"), datastore.Asc("key")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.Preset, 0, len(docs))
	for _, d := range docs {
		out = append(out, toPreset(d))
	}
	return out, nil
}

func (s *Store) GetPresetByKey(ctx context.Context, key string) (api.Preset, error) {
	st, err := s.store()
	if err != nil {
		return api.Preset{}, err
	}
	var d presetDoc
	found, err := st.Collection(colPresets).FindOne(
		ctx,
		datastore.Eq("key", strings.ToLower(strings.TrimSpace(key))),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.Preset{}, err
	}
	if !found {
		return api.Preset{}, api.ErrNotFound
	}
	return toPreset(d), nil
}

func (s *Store) CreatePreset(ctx context.Context, in api.CreatePresetInput) (api.Preset, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	name := strings.TrimSpace(in.Name)
	if !engine.ValidPresetKey(key) || name == "" {
		return api.Preset{}, api.ErrInvalidInput
	}
	allow, ok1 := engine.NormalizeCapabilities(in.AllowCapabilities)
	deny, ok2 := engine.NormalizeCapabilities(in.DenyCapabilities)
	if !ok1 || !ok2 || (len(allow) == 0 && len(deny) == 0) {
		return api.Preset{}, api.ErrInvalidInput
	}
	id, err := engine.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Preset{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Preset{}, err
	}
	doc := presetDoc{
		PresetID:          id,
		Key:               key,
		Name:              name,
		Description:       strings.TrimSpace(in.Description),
		Builtin:           false,
		AllowCapabilities: allow,
		DenyCapabilities:  deny,
		CreatedAt:         in.Now,
		UpdatedAt:         in.Now,
	}
	if err := st.Collection(colPresets).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.Preset{}, api.ErrPresetKeyTaken
		}
		return api.Preset{}, err
	}
	return toPreset(doc), nil
}

func (s *Store) UpdatePreset(ctx context.Context, in api.UpdatePresetInput) (api.Preset, error) {
	st, err := s.store()
	if err != nil {
		return api.Preset{}, err
	}
	col := st.Collection(colPresets)
	var existing presetDoc
	found, err := col.FindOne(ctx, datastore.Eq("presetId", in.PresetID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Preset{}, err
	}
	if !found {
		return api.Preset{}, api.ErrNotFound
	}
	if existing.Builtin {
		return api.Preset{}, api.ErrBuiltinProtected
	}
	upd := datastore.NewUpdate().Set("updatedAt", in.Now)
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return api.Preset{}, api.ErrInvalidInput
		}
		upd = upd.Set("name", n)
	}
	if in.Description != nil {
		upd = upd.Set("description", strings.TrimSpace(*in.Description))
	}
	if in.HasAllow {
		allow, ok := engine.NormalizeCapabilities(in.AllowCapabilities)
		if !ok {
			return api.Preset{}, api.ErrInvalidInput
		}
		upd = upd.Set("allowCapabilities", allow)
	}
	if in.HasDeny {
		deny, ok := engine.NormalizeCapabilities(in.DenyCapabilities)
		if !ok {
			return api.Preset{}, api.ErrInvalidInput
		}
		upd = upd.Set("denyCapabilities", deny)
	}
	var updated presetDoc
	found, err = col.FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("presetId", in.PresetID), datastore.Eq("builtin", false)),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Preset{}, err
	}
	if !found {
		return api.Preset{}, api.ErrNotFound
	}
	return toPreset(updated), nil
}

func (s *Store) DeletePreset(ctx context.Context, presetID string) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	col := st.Collection(colPresets)
	var d presetDoc
	found, err := col.FindOne(ctx, datastore.Eq("presetId", presetID), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if d.Builtin {
		return api.ErrBuiltinProtected
	}
	_, err = col.DeleteOne(ctx, datastore.Eq("presetId", presetID))
	return err
}

func (s *Store) ListTargetRules(ctx context.Context, spaceID, targetKind, targetID string) ([]api.Rule, bool, error) {
	st, err := s.store()
	if err != nil {
		return nil, true, err
	}
	docs, err := datastore.FindAll[ruleDoc](
		ctx,
		st.Collection(colRules),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("targetKind", targetKind),
			datastore.Eq("targetId", targetID),
		),
		datastore.WithSort(datastore.Asc("createdAt"), datastore.Asc("ruleId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, true, err
	}
	out := make([]api.Rule, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRule(d))
	}
	inheritParent := true
	if targetKind == api.TargetNode {
		var pol nodePolicyDoc
		found, err := st.Collection(colNodePolicies).FindOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", targetID)),
			&pol,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return nil, true, err
		}
		if found {
			inheritParent = pol.InheritParent
		}
	}
	return out, inheritParent, nil
}

func (s *Store) GetRule(ctx context.Context, spaceID, ruleID string) (api.Rule, error) {
	st, err := s.store()
	if err != nil {
		return api.Rule{}, err
	}
	var d ruleDoc
	found, err := st.Collection(colRules).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("ruleId", ruleID)),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.Rule{}, err
	}
	if !found {
		return api.Rule{}, api.ErrNotFound
	}
	return toRule(d), nil
}

func (s *Store) CreateRules(ctx context.Context, inputs []api.CreateRuleInput) ([]api.Rule, error) {
	if len(inputs) == 0 {
		return nil, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	pol := cfgpkg.Load(ctx, s.runtimeCfg)
	spaceID := inputs[0].SpaceID
	var created []api.Rule
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		created = make([]api.Rule, 0, len(inputs))
		batchDocs := make([]any, 0, len(inputs))
		for _, in := range inputs {
			normKind := engine.NormalizePrincipalKind(in.PrincipalKind)
			if in.SpaceID != spaceID || !engine.ValidPrincipal(normKind, in.PrincipalID) || !engine.ValidEffect(in.Effect) || !engine.ValidNote(in.Note) {
				return api.ErrInvalidInput
			}
			roleScope, scopeOK := engine.NormalizeTeamRoleScope(in.TeamRoleScope)
			if !scopeOK {
				return api.ErrInvalidInput
			}
			caps, ok := engine.NormalizeCapabilities(in.Capabilities)
			if !ok || len(caps) == 0 {
				return api.ErrInvalidInput
			}
			id, err := engine.NewID(time.UnixMilli(in.Now))
			if err != nil {
				return err
			}
			anc := in.TargetAncestorIDs
			if anc == nil {
				anc = []string{}
			}
			principalID := strings.TrimSpace(in.PrincipalID)
			if normKind == api.PrincipalAllUsers {
				principalID = ""
			}
			var includeSubPtr *bool
			var persistRoleScope string
			if normKind == api.PrincipalTeam {
				val := pol.TeamRuleDefaultIncludeSubteams
				if in.IncludeSubteams != nil {
					val = *in.IncludeSubteams
				}
				includeSubPtr = &val
				persistRoleScope = roleScope
			}
			doc := ruleDoc{
				RuleID:            id,
				SpaceID:           in.SpaceID,
				TargetKind:        in.TargetKind,
				TargetID:          in.TargetID,
				TargetAncestorIDs: anc,
				PrincipalKind:     normKind,
				PrincipalID:       principalID,
				IncludeSubteams:   includeSubPtr,
				TeamRoleScope:     persistRoleScope,
				Effect:            in.Effect,
				Capabilities:      caps,
				PresetKey:         strings.TrimSpace(in.PresetKey),
				InheritToChildren: in.InheritToChildren,
				ExpiresAt:         in.ExpiresAt,
				Note:              strings.TrimSpace(in.Note),
				CreatedBy:         in.ActorID,
				CreatedAt:         in.Now,
				UpdatedAt:         in.Now,
			}
			batchDocs = append(batchDocs, doc)
			created = append(created, toRule(doc))
		}
		if err := datastore.InsertBatch(txCtx, st, colRules, batchDocs); err != nil {
			return err
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return epErr
	})
	if err != nil {
		return nil, err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return created, nil
}

func (s *Store) UpdateRule(ctx context.Context, in api.UpdateRuleInput) (api.Rule, error) {
	st, err := s.store()
	if err != nil {
		return api.Rule{}, err
	}
	var updated ruleDoc
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		upd := datastore.NewUpdate().Set("updatedAt", in.Now)
		if in.Effect != nil {
			if !engine.ValidEffect(*in.Effect) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("effect", *in.Effect)
		}
		if in.HasCapabilities {
			caps, ok := engine.NormalizeCapabilities(in.Capabilities)
			if !ok || len(caps) == 0 {
				return api.ErrInvalidInput
			}
			upd = upd.Set("capabilities", caps)
		}
		if in.InheritToChildren != nil {
			upd = upd.Set("inheritToChildren", *in.InheritToChildren)
		}
		if in.IncludeSubteams != nil {
			upd = upd.Set("includeSubteams", *in.IncludeSubteams)
		}
		if in.TeamRoleScope != nil {
			scope, ok := engine.NormalizeTeamRoleScope(*in.TeamRoleScope)
			if !ok {
				return api.ErrInvalidInput
			}
			upd = upd.Set("teamRoleScope", scope)
		}
		if in.ClearExpiry {
			upd = upd.Unset("expiresAt")
		} else if in.ExpiresAt != nil {
			upd = upd.Set("expiresAt", *in.ExpiresAt)
		}
		if in.Note != nil {
			if !engine.ValidNote(*in.Note) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("note", strings.TrimSpace(*in.Note))
		}
		found, err := st.Collection(colRules).FindOneAndUpdate(
			txCtx,
			datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("ruleId", in.RuleID)),
			upd,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		ep, err = s.bumpSpaceEpoch(txCtx, st, in.SpaceID)
		return err
	})
	if err != nil {
		return api.Rule{}, err
	}
	s.invalidateSpace(ctx, in.SpaceID, ep)
	return toRule(updated), nil
}

func (s *Store) DeleteRule(ctx context.Context, spaceID, ruleID string, _ int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		deleted, err := st.Collection(colRules).DeleteOne(
			txCtx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("ruleId", ruleID)),
		)
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrNotFound
		}
		ep, err = s.bumpSpaceEpoch(txCtx, st, spaceID)
		return err
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (api.EffectiveNodePolicy, error) {
	snap, err := s.loadSpaceSnapshot(ctx, spaceID)
	if err != nil {
		return api.EffectiveNodePolicy{}, err
	}
	return engine.EvaluateNodePolicy(snap, nodeID, ancestorIDs), nil
}

func isProtectedNodePolicy(d nodePolicyDoc) bool {
	return d.RequireStepUp2FA || d.ApprovalRequired || len(d.AllowedCIDRs) > 0 || !d.InheritParent
}

// ListProtectedNodePolicies returns paginated node policies that activate at least one
// protection control (step-up 2FA, publish approval, IP allowlist, or broken inheritance).
func (s *Store) ListProtectedNodePolicies(ctx context.Context, filter api.ProtectedNodePolicyFilter) ([]api.NodePolicy, int64, error) {
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	spaceID := strings.TrimSpace(filter.SpaceID)
	kind := strings.ToLower(strings.TrimSpace(filter.Filter))
	if kind == "" {
		kind = api.ProtectedFilterAll
	}
	col := st.Collection(colNodePolicies)
	sortOpts := datastore.WithSort(datastore.Desc("updatedAt"), datastore.Asc("spaceId"), datastore.Asc("nodeId"))

	var dbFilter datastore.Filter
	useDBPagination := false
	switch kind {
	case api.ProtectedFilterStepUp:
		dbFilter = datastore.Eq("requireStepUp2FA", true)
		useDBPagination = true
	case api.ProtectedFilterApproval:
		dbFilter = datastore.Eq("approvalRequired", true)
		useDBPagination = true
	case api.ProtectedFilterBrokenInheritance:
		dbFilter = datastore.Eq("inheritParent", false)
		useDBPagination = true
	case api.ProtectedFilterIPRestricted, api.ProtectedFilterAll:
		dbFilter = datastore.All()
	default:
		return nil, 0, api.ErrInvalidInput
	}
	if spaceID != "" {
		dbFilter = datastore.And(datastore.Eq("spaceId", spaceID), dbFilter)
	}

	if useDBPagination {
		total, err := col.Count(ctx, dbFilter)
		if err != nil {
			return nil, 0, err
		}
		docs, err := datastore.FindAll[nodePolicyDoc](
			ctx,
			col,
			dbFilter,
			sortOpts,
			datastore.WithSkip(int64(page-1)*int64(pageSize)),
			datastore.WithLimit(int64(pageSize)),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, 0, err
		}
		out := make([]api.NodePolicy, 0, len(docs))
		for _, d := range docs {
			out = append(out, toNodePolicy(d))
		}
		return out, total, nil
	}

	docs, err := datastore.FindAll[nodePolicyDoc](ctx, col, dbFilter, sortOpts, datastore.WithPrimaryRead())
	if err != nil {
		return nil, 0, err
	}
	matched := make([]api.NodePolicy, 0, len(docs))
	for _, d := range docs {
		switch kind {
		case api.ProtectedFilterIPRestricted:
			if len(d.AllowedCIDRs) == 0 {
				continue
			}
		case api.ProtectedFilterAll:
			if !isProtectedNodePolicy(d) {
				continue
			}
		}
		matched = append(matched, toNodePolicy(d))
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start >= len(matched) {
		return []api.NodePolicy{}, total, nil
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return matched[start:end], total, nil
}

func (s *Store) GetNodePolicy(ctx context.Context, spaceID, nodeID string) (api.NodePolicy, error) {
	st, err := s.store()
	if err != nil {
		return api.NodePolicy{}, err
	}
	var doc nodePolicyDoc
	found, err := st.Collection(colNodePolicies).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.NodePolicy{}, err
	}
	if !found {
		return api.NodePolicy{
			SpaceID:       spaceID,
			NodeID:        nodeID,
			InheritParent: true,
			AllowedCIDRs:  []string{},
		}, nil
	}
	return toNodePolicy(doc), nil
}

func (s *Store) UpdateNodePolicy(ctx context.Context, in api.UpdateNodePolicyInput) (api.NodePolicy, error) {
	st, err := s.store()
	if err != nil {
		return api.NodePolicy{}, err
	}
	var cidrs []string
	if in.HasAllowedCIDRs {
		var ok bool
		cidrs, ok = engine.NormalizeAllowedCIDRs(in.AllowedCIDRs)
		if !ok {
			return api.NodePolicy{}, api.ErrInvalidInput
		}
	}
	var updated nodePolicyDoc
	var ep int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		col := st.Collection(colNodePolicies)
		filter := datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID))
		var existing nodePolicyDoc
		found, err := col.FindOne(txCtx, filter, &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			existing = nodePolicyDoc{
				SpaceID:       in.SpaceID,
				NodeID:        in.NodeID,
				InheritParent: true,
				AllowedCIDRs:  []string{},
			}
		}
		if in.InheritParent != nil {
			existing.InheritParent = *in.InheritParent
		}
		if in.RequireStepUp2FA != nil {
			existing.RequireStepUp2FA = *in.RequireStepUp2FA
		}
		if in.ApprovalRequired != nil {
			existing.ApprovalRequired = *in.ApprovalRequired
		}
		if in.HasAllowedCIDRs {
			existing.AllowedCIDRs = cidrs
		}
		existing.UpdatedBy = in.ActorID
		existing.UpdatedAt = in.Now
		upd := datastore.NewUpdate().
			Set("spaceId", existing.SpaceID).
			Set("nodeId", existing.NodeID).
			Set("inheritParent", existing.InheritParent).
			Set("requireStepUp2FA", existing.RequireStepUp2FA).
			Set("approvalRequired", existing.ApprovalRequired).
			Set("allowedCidrs", existing.AllowedCIDRs).
			Set("updatedBy", existing.UpdatedBy).
			Set("updatedAt", existing.UpdatedAt)
		if _, err := col.UpdateOne(txCtx, filter, upd, datastore.WithUpsert(true)); err != nil {
			return err
		}
		updated = existing
		ep, err = s.bumpSpaceEpoch(txCtx, st, in.SpaceID)
		return err
	})
	if err != nil {
		return api.NodePolicy{}, err
	}
	s.invalidateSpace(ctx, in.SpaceID, ep)
	return toNodePolicy(updated), nil
}

func (s *Store) SetNodeInheritance(ctx context.Context, spaceID, nodeID string, inheritParent bool, actorID string, now int64) (api.NodePolicy, error) {
	return s.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:       spaceID,
		NodeID:        nodeID,
		InheritParent: &inheritParent,
		ActorID:       actorID,
		Now:           now,
	})
}

func (s *Store) ListDirectRulesForAccount(ctx context.Context, accountID string) ([]api.Rule, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[ruleDoc](
		ctx,
		st.Collection(colRules),
		datastore.And(
			datastore.Eq("principalKind", api.PrincipalUser),
			datastore.Eq("principalId", accountID),
		),
		datastore.WithSort(datastore.Asc("spaceId"), datastore.Asc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.Rule, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRule(d))
	}
	return out, nil
}

func (s *Store) RevokeDirectRulesForAccount(ctx context.Context, accountID string, _ int64) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var deleted int64
	var epochs map[string]int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		filter := datastore.And(
			datastore.Eq("principalKind", api.PrincipalUser),
			datastore.Eq("principalId", accountID),
		)
		// Query affected spaces INSIDE the transaction so concurrently added rules
		// cannot be deleted without bumping their space epoch & invalidating cache.
		rows, findErr := datastore.FindAll[struct {
			SpaceID string `json:"spaceId"`
		}](txCtx, st.Collection(colRules), filter, datastore.WithPrimaryRead(), datastore.WithProjection("spaceId"))
		if findErr != nil {
			return findErr
		}
		if len(rows) == 0 {
			deleted = 0
			epochs = nil
			return nil
		}
		spaces := make(map[string]struct{}, len(rows))
		for _, r := range rows {
			if r.SpaceID != "" {
				spaces[r.SpaceID] = struct{}{}
			}
		}
		epochs = make(map[string]int64, len(spaces))
		cnt, err := st.Collection(colRules).DeleteMany(txCtx, filter)
		if err != nil {
			return err
		}
		deleted = cnt
		for spaceID := range spaces {
			ep, err := s.bumpSpaceEpoch(txCtx, st, spaceID)
			if err != nil {
				return err
			}
			epochs[spaceID] = ep
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for spaceID, ep := range epochs {
		s.invalidateSpace(ctx, spaceID, ep)
	}
	return deleted, nil
}

func (s *Store) CountRulesForTeam(ctx context.Context, teamID string) (int64, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colRules).Count(ctx, datastore.And(
		datastore.Eq("principalKind", api.PrincipalTeam),
		datastore.Eq("principalId", teamID),
	))
}

func (s *Store) PurgeRulesForTeam(ctx context.Context, teamID string, _ int64) (int64, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var deleted int64
	var epochs map[string]int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		filter := datastore.And(
			datastore.Eq("principalKind", api.PrincipalTeam),
			datastore.Eq("principalId", teamID),
		)
		rows, findErr := datastore.FindAll[struct {
			SpaceID string `json:"spaceId"`
		}](txCtx, st.Collection(colRules), filter, datastore.WithPrimaryRead(), datastore.WithProjection("spaceId"))
		if findErr != nil {
			return findErr
		}
		if len(rows) == 0 {
			return nil
		}
		spaces := make(map[string]struct{}, len(rows))
		for _, r := range rows {
			if r.SpaceID != "" {
				spaces[r.SpaceID] = struct{}{}
			}
		}
		cnt, err := st.Collection(colRules).DeleteMany(txCtx, filter)
		if err != nil {
			return err
		}
		deleted = cnt
		epochs = make(map[string]int64, len(spaces))
		for spaceID := range spaces {
			ep, err := s.bumpSpaceEpoch(txCtx, st, spaceID)
			if err != nil {
				return err
			}
			epochs[spaceID] = ep
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for spaceID, ep := range epochs {
		s.invalidateSpace(ctx, spaceID, ep)
	}
	return deleted, nil
}

func (s *Store) ListRulesForTeam(ctx context.Context, teamID string) ([]api.Rule, []api.Rule, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return nil, nil, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, nil, err
	}
	allIDs := []string{teamID}
	if s.teams != nil {
		if summ, ok := s.teams.(interface {
			BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]struct {
				TeamID          string
				Slug            string
				Name            string
				Kind            string
				ParentTeamID    string
				AncestorTeamIDs []string
				MemberCount     int64
			}, error)
		}); ok {
			if m, tErr := summ.BatchTeamSummaries(ctx, []string{teamID}); tErr == nil {
				if ts, exists := m[teamID]; exists {
					for _, anc := range ts.AncestorTeamIDs {
						if anc != "" && anc != teamID {
							allIDs = append(allIDs, anc)
						}
					}
				}
			}
		}
	}
	docs, err := datastore.FindAll[ruleDoc](
		ctx,
		st.Collection(colRules),
		datastore.And(
			datastore.Eq("principalKind", api.PrincipalTeam),
			datastore.In("principalId", allIDs...),
		),
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, nil, err
	}
	var direct, inherited []api.Rule
	for _, d := range docs {
		r := toRule(d)
		if d.PrincipalID == teamID {
			direct = append(direct, r)
		} else {
			inherited = append(inherited, r)
		}
	}
	return direct, inherited, nil
}

// ListSpaceManagers returns deduplicated account IDs holding manage_acl on the space
// via active user-scoped rules, team-scoped rules, or owning/co-owning department stewards.
func (s *Store) ListSpaceManagers(ctx context.Context, spaceID string) ([]string, error) {
	if s == nil || strings.TrimSpace(spaceID) == "" {
		return nil, nil
	}
	snap, err := s.loadSpaceSnapshot(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	seen := make(map[string]struct{})
	out := make([]string, 0)
	addAccount := func(raw string) {
		uid := strings.TrimSpace(raw)
		if uid == "" {
			return
		}
		if _, dup := seen[uid]; dup {
			return
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	type teamMembersLister interface {
		ListTeamMemberAccountIDsByRoles(ctx context.Context, teamID string, includeDescendants bool, memberRoles []string) ([]string, error)
	}
	memberLister, hasMemberLister := s.teams.(teamMembersLister)
	for _, r := range snap.Rules {
		if r.Effect != api.EffectAllow || r.TargetKind != api.TargetSpace {
			continue
		}
		if r.ExpiresAt != nil && *r.ExpiresAt > 0 && *r.ExpiresAt <= now {
			continue
		}
		if !slices.Contains(r.Capabilities, api.CapManageACL) {
			continue
		}
		switch r.PrincipalKind {
		case api.PrincipalUser:
			addAccount(r.PrincipalID)
		case api.PrincipalTeam:
			if hasMemberLister && strings.TrimSpace(r.PrincipalID) != "" {
				var roles []string
				if r.TeamRoleScope == api.TeamRoleScopeOwnerOnly {
					roles = []string{"owner"}
				} else if r.TeamRoleScope == api.TeamRoleScopeManagerAndAbove {
					roles = []string{"owner", "manager"}
				}
				if members, mErr := memberLister.ListTeamMemberAccountIDsByRoles(ctx, r.PrincipalID, r.IncludeSubteams, roles); mErr == nil {
					for _, uid := range members {
						addAccount(uid)
					}
				}
			}
		}
	}
	pol := cfgpkg.Load(ctx, s.runtimeCfg)
	if pol.OwnerTeamManagerImplicitManage && s.spaceLookup != nil && s.teams != nil {
		var stewardTeamIDs []string
		if sl, ok := s.spaceLookup.(SpaceStewardLookup); ok {
			if ids, sErr := sl.LookupSpaceStewardTeamIDs(ctx, spaceID); sErr == nil {
				stewardTeamIDs = ids
			}
		}
		if len(stewardTeamIDs) == 0 {
			if ml, ok := s.spaceLookup.(SpaceMetaLookup); ok {
				if meta, mErr := ml.LookupSpaceMeta(ctx, spaceID); mErr == nil && meta.Exists && meta.OwnerTeamID != "" {
					stewardTeamIDs = []string{meta.OwnerTeamID}
				}
			}
		}
		includeManagers := pol.OwnerTeamImplicitRoleScope == cfgpkg.ImplicitRoleManagerAndAbove
		for _, tid := range stewardTeamIDs {
			var refs []TeamOwnerRef
			var rErr error
			if sr, ok2 := s.teams.(teamsStewardResolver); ok2 {
				refs, rErr = sr.ResolveTeamStewards(ctx, tid, true, includeManagers)
			} else if ownerRes, ok2 := s.teams.(teamsOwnerResolver); ok2 {
				refs, rErr = ownerRes.ResolveTeamOwners(ctx, tid, true)
			}
			if rErr != nil {
				continue
			}
			for _, ref := range refs {
				addAccount(ref.LeadAccountID)
				for _, oid := range ref.OwnerAccountIDs {
					addAccount(oid)
				}
			}
		}
	}
	return out, nil
}

// GrantUserAccess implements api.RuleGranter by atomically persisting one direct
// user allow rule, bumping the space ACL epoch, and invalidating caches.
func (s *Store) GrantUserAccess(ctx context.Context, in api.GrantUserAccessInput) (string, error) {
	if s == nil {
		return "", api.ErrInvalidInput
	}
	targetKind := strings.TrimSpace(in.TargetKind)
	targetID := strings.TrimSpace(in.TargetID)
	if targetKind == "" {
		targetKind = api.TargetSpace
	}
	if targetKind == api.TargetSpace {
		targetID = strings.TrimSpace(in.SpaceID)
	}
	if targetKind != api.TargetSpace && targetKind != api.TargetNode {
		return "", api.ErrInvalidInput
	}
	if strings.TrimSpace(in.SpaceID) == "" || targetID == "" || strings.TrimSpace(in.UserAccountID) == "" {
		return "", api.ErrInvalidInput
	}
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	rules, err := s.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID:           strings.TrimSpace(in.SpaceID),
			TargetKind:        targetKind,
			TargetID:          targetID,
			TargetAncestorIDs: in.TargetAncestorIDs,
			PrincipalKind:     api.PrincipalUser,
			PrincipalID:       strings.TrimSpace(in.UserAccountID),
			Effect:            api.EffectAllow,
			Capabilities:      in.Capabilities,
			PresetKey:         strings.TrimSpace(in.PresetKey),
			InheritToChildren: in.InheritToChildren,
			ExpiresAt:         in.ExpiresAt,
			Note:              strings.TrimSpace(in.Note),
			ActorID:           strings.TrimSpace(in.ActorAccountID),
			Now:               now,
		},
	})
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return "", api.ErrInvalidInput
	}
	return rules[0].RuleID, nil
}

// FormatDebugSummary helps internal tests verify snapshot counts.
func (s *Store) FormatDebugSummary(snap engine.SpaceSnapshot) string {
	return fmt.Sprintf("space=%s rules=%d breaks=%d", snap.SpaceID, len(snap.Rules), len(snap.BreakInheritance))
}
