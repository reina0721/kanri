package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/engine"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	rbacPermCacheTTL         = 120 * time.Second
	rbacInvalidationChannel  = "rbac:invalidate"
	teamsInvalidationChannel = "teams:membership-invalidated"
)

type rbacInvalidationMsg struct {
	AccountID string `json:"accountId,omitempty"`
}

type teamsInvalidationMsg struct {
	AccountID string `json:"accountId,omitempty"`
	PurgeAll  bool   `json:"purgeAll,omitempty"`
}

type cachedAccountEval struct {
	IsSuperAdmin     bool
	EffectiveRoles   []string
	DirectRoles      []string
	InheritedRoles   []string
	EffectivePerms   []string
	ExactPerms       map[string]struct{}
	PermissionScopes map[string][]engine.PermissionScopeGrant
	OrgCeilings      []engine.OrgCeiling
	ManagedTeamIDs   []string
	NearestExpiryMs  int64 // 0 when no expiring grants
}

type Roles struct {
	Handle     datastore.Handle
	Accounts   AccountDirectory
	Teams      TeamsMembership
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Cache      hotcache.Namespace
	Broker     realtime.Broker
	epoch      atomic.Int64
}

func NewRoles(handle datastore.Handle, accounts AccountDirectory, factory hotcache.Factory) (*Roles, error) {
	return NewRolesWithBroker(handle, accounts, factory, nil)
}

func NewRolesWithBroker(handle datastore.Handle, accounts AccountDirectory, factory hotcache.Factory, broker realtime.Broker) (*Roles, error) {
	return NewRolesFull(handle, accounts, nil, nil, nil, factory, broker)
}

func NewRolesFull(
	handle datastore.Handle,
	accounts AccountDirectory,
	teams TeamsMembership,
	runtimeCfg runtimecfg.Reader,
	clk clock.Source,
	factory hotcache.Factory,
	broker realtime.Broker,
) (*Roles, error) {
	r := &Roles{
		Handle:     handle,
		Accounts:   accounts,
		Teams:      teams,
		RuntimeCfg: runtimeCfg,
		Clock:      clk,
		Broker:     broker,
	}
	r.epoch.Store(1)
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "rbac-permissions",
			MaxEntries: 4096,
			DefaultTTL: rbacPermCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		r.Cache = ns
	}
	return r, nil
}

// Unit attaches cross-node RBAC AND team-membership cache invalidation subscriptions to the host lifecycle.
func (p *Roles) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if p.Broker == nil {
				return nil
			}
			unsubRBAC, err := p.Broker.Subscribe(ctx, rbacInvalidationChannel, func(_ context.Context, payload []byte) {
				p.epoch.Add(1)
				if p.Cache == nil {
					return
				}
				var msg rbacInvalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.AccountID == "" {
					p.Cache.Purge()
					return
				}
				p.Cache.Delete(msg.AccountID)
			})
			if err != nil {
				return err
			}
			if err := res.Defer("rbac-cache-invalidation-unsub", func(context.Context) error {
				unsubRBAC()
				return nil
			}); err != nil {
				unsubRBAC()
				return err
			}

			// Subscribe to team membership / reparent / SCP / reporting-line invalidations so
			// inherited RBAC permissions revoke immediately across all replicas (zero stale window).
			unsubTeams, err := p.Broker.Subscribe(ctx, teamsInvalidationChannel, func(_ context.Context, payload []byte) {
				p.epoch.Add(1)
				if p.Cache == nil {
					return
				}
				var msg teamsInvalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll || msg.AccountID == "" {
					p.Cache.Purge()
					return
				}
				p.Cache.Delete(msg.AccountID)
			})
			if err != nil {
				return err
			}
			return res.Defer("rbac-teams-invalidation-unsub", func(context.Context) error {
				unsubTeams()
				return nil
			})
		},
	}
}

func (p *Roles) InvalidateAccount(accountID string) {
	if p == nil || accountID == "" {
		return
	}
	p.epoch.Add(1)
	if p.Cache != nil {
		p.Cache.Delete(accountID)
	}
	if p.Broker != nil {
		if raw, err := json.Marshal(rbacInvalidationMsg{AccountID: accountID}); err == nil {
			_ = p.Broker.Publish(context.Background(), rbacInvalidationChannel, raw)
		}
	}
}

func (p *Roles) InvalidateAll() {
	if p == nil {
		return
	}
	p.epoch.Add(1)
	if p.Cache != nil {
		p.Cache.Purge()
	}
	if p.Broker != nil {
		if raw, err := json.Marshal(rbacInvalidationMsg{}); err == nil {
			_ = p.Broker.Publish(context.Background(), rbacInvalidationChannel, raw)
		}
	}
}

func (p *Roles) nowMillis() int64 {
	return clock.Now(p.Clock).UnixMilli()
}

func (p *Roles) evalAccount(ctx context.Context, accountID string) (cachedAccountEval, error) {
	st, err := p.Handle.Store()
	if err != nil {
		return cachedAccountEval{}, err
	}
	return evalAccountCore(ctx, st, p.Accounts, p.Teams, cfgpkg.Load(ctx, p.RuntimeCfg), accountID, p.nowMillis())
}

func evalAccountCore(
	ctx context.Context,
	st datastore.Store,
	accounts AccountDirectory,
	teams TeamsMembership,
	pol cfgpkg.Policy,
	accountID string,
	now int64,
) (cachedAccountEval, error) {
	out, orgCtx, _, err := runEngineForAccount(ctx, st, accounts, teams, pol, accountID, now)
	if err != nil {
		return cachedAccountEval{}, err
	}
	exact := make(map[string]struct{}, len(out.EffectivePerms))
	for _, c := range out.EffectivePerms {
		exact[c] = struct{}{}
	}
	directRoles := make([]string, 0, len(out.DirectRoles))
	var nearestExpiry int64
	trackExpiry := func(exp *int64) {
		if exp != nil && *exp > now && (nearestExpiry == 0 || *exp < nearestExpiry) {
			nearestExpiry = *exp
		}
	}
	for _, dr := range out.DirectRoles {
		if !slices.Contains(directRoles, dr.RoleName) {
			directRoles = append(directRoles, dr.RoleName)
		}
		trackExpiry(dr.ExpiresAt)
	}
	inheritedRoles := make([]string, 0, len(out.InheritedTeamRoles))
	for _, tr := range out.InheritedTeamRoles {
		if !slices.Contains(inheritedRoles, tr.RoleName) && !slices.Contains(directRoles, tr.RoleName) {
			inheritedRoles = append(inheritedRoles, tr.RoleName)
		}
		trackExpiry(tr.ExpiresAt)
	}
	ceilings := make([]engine.OrgCeiling, 0, len(orgCtx.OrgCeilings))
	for _, c := range orgCtx.OrgCeilings {
		ceilings = append(ceilings, engine.OrgCeiling{
			TeamID:            c.TeamID,
			TeamName:          c.TeamName,
			DeniedPermissions: c.DeniedPermissions,
		})
	}
	return cachedAccountEval{
		IsSuperAdmin:     out.IsSuperAdmin,
		EffectiveRoles:   out.EffectiveRoleNames,
		DirectRoles:      directRoles,
		InheritedRoles:   inheritedRoles,
		EffectivePerms:   out.EffectivePerms,
		ExactPerms:       exact,
		PermissionScopes: out.PermissionScopes,
		OrgCeilings:      ceilings,
		ManagedTeamIDs:   orgCtx.ManagedTeamIDs,
		NearestExpiryMs:  nearestExpiry,
	}, nil
}

func runEngineForAccount(
	ctx context.Context,
	st datastore.Store,
	accounts AccountDirectory,
	teams TeamsMembership,
	pol cfgpkg.Policy,
	accountID string,
	now int64,
) (engine.EvalOutput, AccountOrgContext, AccountSummary, error) {
	if accounts == nil {
		return engine.EvalOutput{}, AccountOrgContext{}, AccountSummary{}, nil
	}
	summary, found, err := accounts.ByAccountID(ctx, accountID)
	if err != nil {
		return engine.EvalOutput{}, AccountOrgContext{}, AccountSummary{}, err
	}
	if !found {
		return engine.EvalOutput{AccountID: accountID}, AccountOrgContext{}, AccountSummary{}, nil
	}
	canonicalID := summary.AccountID

	// 1. Direct user role assignments (fallback to summary.Roles for freshly bootstrapped/legacy accounts).
	assignDocs, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		st.Collection(rbacAssignments),
		datastore.Eq("accountId", canonicalID),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return engine.EvalOutput{}, AccountOrgContext{}, summary, err
	}
	directGrants := make([]engine.DirectGrant, 0, max(len(assignDocs), len(summary.Roles)))
	if len(assignDocs) > 0 {
		for _, a := range assignDocs {
			directGrants = append(directGrants, engine.DirectGrant{
				RoleID:      a.RoleUUID,
				RoleName:    a.RoleName,
				ScopeKind:   a.ScopeKind,
				ScopeTeamID: a.ScopeTeamID,
				ExpiresAt:   a.ExpiresAt,
				Note:        a.Note,
			})
		}
	} else {
		for _, rn := range summary.Roles {
			if rn != "" {
				directGrants = append(directGrants, engine.DirectGrant{
					RoleName:  rn,
					ScopeKind: engine.ScopeGlobal,
				})
			}
		}
	}

	// 2. Org memberships + ceilings + team-to-role bindings.
	var orgCtx AccountOrgContext
	var teamBindings []engine.TeamBinding
	if teams != nil {
		if reader, ok := teams.(teamsOrgContextReader); ok {
			if oc, oErr := reader.ResolveAccountOrgContext(ctx, canonicalID); oErr == nil {
				orgCtx = oc
			}
		} else {
			if directIDs, effIDs, tErr := teams.ResolveAccountTeams(ctx, canonicalID); tErr == nil {
				orgCtx.EffectiveTeamIDs = effIDs
				for _, tid := range directIDs {
					orgCtx.DirectTeams = append(orgCtx.DirectTeams, TeamMembershipEntry{
						TeamID:          tid,
						Role:            "member",
						AncestorTeamIDs: effIDs,
					})
				}
			}
		}
		if len(orgCtx.EffectiveTeamIDs) > 0 {
			bDocs, bErr := datastore.FindAll[teamRoleBindingDoc](
				ctx,
				st.Collection(rbacTeamBindings),
				datastore.In("teamId", orgCtx.EffectiveTeamIDs...),
				datastore.WithPrimaryRead(),
			)
			if bErr != nil {
				return engine.EvalOutput{}, orgCtx, summary, bErr
			}
			var teamNames map[string]TeamSummary
			if len(bDocs) > 0 {
				tids := make([]string, 0, len(bDocs))
				for _, b := range bDocs {
					if !slices.Contains(tids, b.TeamID) {
						tids = append(tids, b.TeamID)
					}
				}
				teamNames, _ = teams.BatchTeamSummaries(ctx, tids)
			}
			teamBindings = make([]engine.TeamBinding, 0, len(bDocs))
			for _, b := range bDocs {
				tName := ""
				if sum, ok := teamNames[b.TeamID]; ok {
					tName = sum.Name
				}
				teamBindings = append(teamBindings, engine.TeamBinding{
					BindingID:       b.BindingID,
					TeamID:          b.TeamID,
					TeamName:        tName,
					RoleID:          b.RoleUUID,
					RoleName:        b.RoleName,
					IncludeSubteams: b.IncludeSubteams,
					MemberRoles:     b.MemberRoles,
					ScopeKind:       b.ScopeKind,
					ScopeTeamID:     b.ScopeTeamID,
					ExpiresAt:       b.ExpiresAt,
					Note:            b.Note,
				})
			}
		}
	}

	// 3. Load roles table (small bounded catalog) for DAG expansion & permission lookup.
	roleDocs, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return engine.EvalOutput{}, orgCtx, summary, err
	}

	directTeams := make([]engine.DirectTeamMembership, 0, len(orgCtx.DirectTeams))
	for _, dt := range orgCtx.DirectTeams {
		directTeams = append(directTeams, engine.DirectTeamMembership{
			TeamID:          dt.TeamID,
			TeamName:        dt.TeamName,
			Role:            dt.Role,
			AncestorTeamIDs: dt.AncestorTeamIDs,
		})
	}
	ceilings := make([]engine.OrgCeiling, 0, len(orgCtx.OrgCeilings))
	for _, c := range orgCtx.OrgCeilings {
		ceilings = append(ceilings, engine.OrgCeiling{
			TeamID:            c.TeamID,
			TeamName:          c.TeamName,
			DeniedPermissions: c.DeniedPermissions,
		})
	}

	out := engine.Evaluate(engine.EvalInput{
		AccountID:                  canonicalID,
		NowMillis:                  now,
		MaxInheritanceDepth:        pol.MaxRoleInheritanceDepth,
		Roles:                      toRoleDefs(roleDocs),
		DirectGrants:               directGrants,
		TeamBindings:               teamBindings,
		DirectTeams:                directTeams,
		OrgCeilings:                ceilings,
		MutuallyExclusiveRolePairs: pol.MutuallyExclusiveRolePairs,
	})
	return out, orgCtx, summary, nil
}

func (p *Roles) getCachedEval(ctx context.Context, accountID string) (cachedAccountEval, error) {
	if p.Cache == nil {
		return p.evalAccount(ctx, accountID)
	}
	ev, err := hotcache.GetOrLoad(ctx, p.Cache, accountID, func(loadCtx context.Context) (cachedAccountEval, error) {
		return p.evalAccount(loadCtx, accountID)
	})
	if err != nil {
		return cachedAccountEval{}, err
	}
	// If any cached grant has expired since load, fail-closed and reload fresh immediately.
	if ev.NearestExpiryMs > 0 && ev.NearestExpiryMs <= p.nowMillis() {
		p.Cache.Delete(accountID)
		return p.evalAccount(hotcache.WithFreshReads(ctx), accountID)
	}
	return ev, nil
}

func evalMatchesPermission(ev cachedAccountEval, permission string) bool {
	if ev.IsSuperAdmin {
		return true
	}
	if denied, _, _ := engine.IsDeniedByOrgCeiling(false, ev.OrgCeilings, permission); denied {
		return false
	}
	if _, exact := ev.ExactPerms[permission]; exact {
		return true
	}
	return engine.MatchAnyPermission(ev.EffectivePerms, permission)
}

func (p *Roles) LookupPermission(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.Handle == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	ev, err := p.getCachedEval(ctx, principal.AccountID)
	if err != nil {
		return false, err
	}
	return evalMatchesPermission(ev, permission), nil
}

// LookupPermissionDirect bypasses L1 cache and queries Primary directly (used by RequireBearerOnly).
func (p *Roles) LookupPermissionDirect(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.Handle == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	ev, err := p.evalAccount(hotcache.WithFreshReads(ctx), principal.AccountID)
	if err != nil {
		return false, err
	}
	return evalMatchesPermission(ev, permission), nil
}

// ResolvePermissionScope computes whether principal holds permission globally or only within
// specific delegated team subtrees / managed teams / reporting-line subordinates.
func (p *Roles) ResolvePermissionScope(ctx context.Context, principal access.Principal, permission string) (api.PermissionScope, error) {
	if p == nil || p.Accounts == nil || p.Handle == nil || principal.AccountID == "" || permission == "" {
		return api.PermissionScope{}, nil
	}
	ev, err := p.getCachedEval(ctx, principal.AccountID)
	if err != nil {
		return api.PermissionScope{}, err
	}
	if ev.IsSuperAdmin {
		return api.PermissionScope{Global: true}, nil
	}
	if denied, _, _ := engine.IsDeniedByOrgCeiling(false, ev.OrgCeilings, permission); denied {
		return api.PermissionScope{}, nil
	}

	var (
		teamRoots       []string
		wantManaged     bool
		wantSubordinate bool
	)
	for grantedPat, scopeGrants := range ev.PermissionScopes {
		if !engine.MatchPermission(grantedPat, permission) {
			continue
		}
		for _, sg := range scopeGrants {
			switch sg.ScopeKind {
			case "", engine.ScopeGlobal:
				return api.PermissionScope{Global: true}, nil
			case engine.ScopeTeam:
				if sg.ScopeTeamID != "" && !slices.Contains(teamRoots, sg.ScopeTeamID) {
					teamRoots = append(teamRoots, sg.ScopeTeamID)
				}
			case engine.ScopeManagedTeams:
				wantManaged = true
			case engine.ScopeSubordinates:
				wantSubordinate = true
			}
		}
	}

	out := api.PermissionScope{}
	teamSet := make(map[string]struct{})
	if wantManaged {
		for _, id := range ev.ManagedTeamIDs {
			teamSet[id] = struct{}{}
		}
	}
	if len(teamRoots) > 0 && p.Teams != nil {
		if reader, ok := p.Teams.(teamsOrgContextReader); ok {
			if expanded, err := reader.ResolveDescendantTeamIDs(ctx, teamRoots); err == nil {
				for _, id := range expanded {
					teamSet[id] = struct{}{}
				}
			}
		} else {
			for _, id := range teamRoots {
				teamSet[id] = struct{}{}
			}
		}
	}
	for id := range teamSet {
		out.AllowedTeamIDs = append(out.AllowedTeamIDs, id)
	}
	slices.Sort(out.AllowedTeamIDs)

	if wantSubordinate && p.Teams != nil {
		if reader, ok := p.Teams.(teamsOrgContextReader); ok {
			if subs, err := reader.ListSubordinateAccountIDs(ctx, principal.AccountID, false); err == nil {
				out.AllowedAccountIDs = subs
			}
		}
	}
	return out, nil
}

// IsBuiltinSuperAdmin resolves current role assignments from primary storage.
func (p *Roles) IsBuiltinSuperAdmin(ctx context.Context, accountID string) (bool, error) {
	names, err := p.RoleNamesByAccount(ctx, accountID)
	if err != nil {
		return false, err
	}
	return slices.Contains(names, SuperAdminRoleName), nil
}

// RoleNamesByAccount resolves effective RBAC role names (direct + team-inherited + role-DAG)
// for an account from primary storage.
func (p *Roles) RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error) {
	accountID = strings.TrimSpace(accountID)
	if p == nil || p.Accounts == nil || p.Handle == nil || accountID == "" {
		return nil, nil
	}
	ev, err := p.evalAccount(hotcache.WithFreshReads(ctx), accountID)
	if err != nil {
		return nil, err
	}
	return slices.Clone(ev.EffectiveRoles), nil
}

// EffectiveRolesCached resolves effective RBAC role names via the invalidated hot cache
// for high-frequency data-plane checks (such as resource ACL evaluation).
func (p *Roles) EffectiveRolesCached(ctx context.Context, accountID string) ([]string, error) {
	accountID = strings.TrimSpace(accountID)
	if p == nil || p.Accounts == nil || p.Handle == nil || accountID == "" {
		return nil, nil
	}
	ev, err := p.getCachedEval(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return slices.Clone(ev.EffectiveRoles), nil
}

// RoleAssignmentEpoch returns a monotonically increasing process epoch bumped on every
// local or cross-node RBAC / team membership invalidation so SpaceACLEpoch stays fresh.
func (p *Roles) RoleAssignmentEpoch(_ context.Context) (int64, error) {
	if p == nil {
		return 0, nil
	}
	return p.epoch.Load(), nil
}

// AllowedAccountPermission evaluates whether an arbitrary target accountID holds permission
// (including wildcard super_admin and Org SCP ceiling enforcement).
func (p *Roles) AllowedAccountPermission(ctx context.Context, accountID, permission string) (bool, error) {
	accountID = strings.TrimSpace(accountID)
	permission = strings.TrimSpace(permission)
	if p == nil || p.Accounts == nil || p.Handle == nil || accountID == "" || permission == "" {
		return false, nil
	}
	return p.LookupPermission(ctx, access.Principal{AccountID: accountID}, permission)
}

// BatchEffectiveRoles hydrates direct vs team-inherited vs effective roles for a page of accounts.
func (p *Roles) BatchEffectiveRoles(ctx context.Context, accountIDs []string) (map[string]api.AccountRoleBreakdown, error) {
	out := make(map[string]api.AccountRoleBreakdown, len(accountIDs))
	for _, raw := range accountIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := out[id]; dup {
			continue
		}
		ev, err := p.getCachedEval(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = api.AccountRoleBreakdown{
			DirectRoles:    slices.Clone(ev.DirectRoles),
			InheritedRoles: slices.Clone(ev.InheritedRoles),
			EffectiveRoles: slices.Clone(ev.EffectiveRoles),
		}
	}
	return out, nil
}
