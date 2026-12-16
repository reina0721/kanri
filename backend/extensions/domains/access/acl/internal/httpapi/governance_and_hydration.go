package httpapi

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/engine"
)

// Optional structural cross-leaf interfaces for zero-import principal hydration & governance.

type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountsDirectory interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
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

type TeamsDirectory interface {
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
}

type teamsOrgReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
	ResolveTeamOwners(ctx context.Context, teamID string, includeAncestors bool) ([]TeamOwnerRef, error)
}

type SpaceMeta = struct {
	Exists         bool
	SpaceID        string
	Slug           string
	Name           string
	OwnerAccountID string
	OwnerTeamID    string
}

type spaceMetaLookup interface {
	LookupSpaceMeta(ctx context.Context, spaceID string) (SpaceMeta, error)
	BatchSpaceNames(ctx context.Context, spaceIDs []string) (map[string]string, error)
}

type spaceStewardLookup interface {
	LookupSpaceStewardTeamIDs(ctx context.Context, spaceID string) ([]string, error)
}

type accountPermChecker interface {
	AllowedAccountPermission(ctx context.Context, accountID, permission string) (bool, error)
}

type spaceManagerCounter interface {
	CountOtherActiveSpaceManagers(ctx context.Context, spaceID, excludeRuleID string, nowMillis int64) (int, error)
}

func (h Handlers) isAccountPlatformAdmin(ctx context.Context, accountID string) bool {
	accountID = strings.TrimSpace(accountID)
	if h.PermCheck == nil || accountID == "" {
		return false
	}
	if ac, ok := h.PermCheck.(accountPermChecker); ok {
		allowed, err := ac.AllowedAccountPermission(ctx, accountID, "admin.spaces.override-acl")
		return err == nil && allowed
	}
	allowed, err := h.PermCheck.AllowedPermission(ctx, access.Principal{AccountID: accountID}, "admin.spaces.override-acl")
	return err == nil && allowed
}

func (h Handlers) loadHierarchyProtectionContext(ctx context.Context, actorID, spaceID string) (spaceOwnerID string, ancestorMgrs map[string]struct{}, ownerTeamOwners map[string]struct{}) {
	ancestorMgrs = make(map[string]struct{})
	ownerTeamOwners = make(map[string]struct{})
	var stewardTeamIDs []string
	if h.NodeLookup != nil && spaceID != "" {
		if ml, ok := h.NodeLookup.(spaceMetaLookup); ok {
			if meta, err := ml.LookupSpaceMeta(ctx, spaceID); err == nil && meta.Exists {
				spaceOwnerID = meta.OwnerAccountID
				if meta.OwnerTeamID != "" {
					stewardTeamIDs = append(stewardTeamIDs, meta.OwnerTeamID)
				}
			}
		}
		if sl, ok := h.NodeLookup.(spaceStewardLookup); ok {
			if ids, err := sl.LookupSpaceStewardTeamIDs(ctx, spaceID); err == nil {
				for _, tid := range ids {
					if tid != "" && !slices.Contains(stewardTeamIDs, tid) {
						stewardTeamIDs = append(stewardTeamIDs, tid)
					}
				}
			}
		}
	}
	if h.Teams != nil {
		if orgR, ok := h.Teams.(teamsOrgReader); ok {
			if actorID != "" {
				if orgCtx, err := orgR.ResolveAccountOrgContext(ctx, actorID); err == nil {
					if orgCtx.ManagerAccountID != "" {
						ancestorMgrs[orgCtx.ManagerAccountID] = struct{}{}
					}
					for _, mgr := range orgCtx.AncestorManagers {
						if mgr != "" {
							ancestorMgrs[mgr] = struct{}{}
						}
					}
				}
			}
			for _, tid := range stewardTeamIDs {
				if refs, err := orgR.ResolveTeamOwners(ctx, tid, true); err == nil {
					for _, ref := range refs {
						if ref.LeadAccountID != "" {
							ownerTeamOwners[ref.LeadAccountID] = struct{}{}
						}
						for _, oid := range ref.OwnerAccountIDs {
							if oid != "" {
								ownerTeamOwners[oid] = struct{}{}
							}
						}
					}
				}
			}
		}
	}
	return spaceOwnerID, ancestorMgrs, ownerTeamOwners
}

func (h Handlers) validateExpiryLimit(pol cfgpkg.Policy, expiresAt *int64, now int64) error {
	if pol.MaxTemporaryRuleDays <= 0 || expiresAt == nil || *expiresAt <= 0 {
		return nil
	}
	maxAllowed := now + int64(pol.MaxTemporaryRuleDays)*86400*1000
	if *expiresAt > maxAllowed {
		return api.ErrTempRuleExceedsMaxDays
	}
	return nil
}

func (h Handlers) validateCreateRuleGovernance(ctx context.Context, p access.Principal, spaceID, nodeID string, ancestors []string, inputs []api.CreateRuleInput) error {
	pol := cfgpkg.Load(ctx, h.RuntimeCfg)
	now := clock.Now(h.Clock).UnixMilli()
	for _, in := range inputs {
		if engine.NormalizePrincipalKind(in.PrincipalKind) == api.PrincipalRole && !pol.EnableRolePrincipals {
			return api.ErrRolePrincipalsDisabled
		}
		if err := h.validateExpiryLimit(pol, in.ExpiresAt, now); err != nil {
			return err
		}
	}
	if h.isPlatformAdmin(ctx, p) {
		return nil
	}
	if pol.EnforceDelegationSuperset && h.Evaluator != nil {
		actorDec, err := h.Evaluator.Evaluate(ctx, api.EvaluateInput{
			SpaceID:     spaceID,
			NodeID:      nodeID,
			AncestorIDs: ancestors,
			AccountID:   p.AccountID,
			SuperAdmin:  false,
		})
		if err != nil {
			return err
		}
		for _, in := range inputs {
			if !engine.CheckDelegationSuperset(actorDec.Capabilities, in.Effect, in.Capabilities) {
				return api.ErrDelegationExceedsActor
			}
		}
	}
	if pol.EnforceHierarchyGuard {
		var hasDenyUser bool
		for _, in := range inputs {
			if in.Effect == api.EffectDeny && engine.NormalizePrincipalKind(in.PrincipalKind) == api.PrincipalUser {
				hasDenyUser = true
				break
			}
		}
		if hasDenyUser {
			spaceOwnerID, ancestorMgrs, ownerTeamOwners := h.loadHierarchyProtectionContext(ctx, p.AccountID, spaceID)
			for _, in := range inputs {
				if in.Effect == api.EffectDeny && engine.IsHierarchyProtectedTarget(p.AccountID, spaceOwnerID, ancestorMgrs, ownerTeamOwners, in.PrincipalKind, in.PrincipalID) {
					return api.ErrHierarchyProtected
				}
			}
		}
	}
	return nil
}

func (h Handlers) validateUpdateRuleGovernance(ctx context.Context, p access.Principal, existing api.Rule, in api.UpdateRuleInput, ancestors []string) error {
	pol := cfgpkg.Load(ctx, h.RuntimeCfg)
	if err := h.validateExpiryLimit(pol, in.ExpiresAt, in.Now); err != nil {
		return err
	}
	if h.isPlatformAdmin(ctx, p) {
		return nil
	}
	nextEffect := existing.Effect
	if in.Effect != nil {
		nextEffect = *in.Effect
	}
	nextCaps := existing.Capabilities
	if in.HasCapabilities {
		nextCaps = in.Capabilities
	}

	// Anti-lockout: prevent downgrading the last active space-level manage_acl rule.
	if pol.ProtectLastSpaceManager && existing.TargetKind == api.TargetSpace && existing.Effect == api.EffectAllow && slices.Contains(existing.Capabilities, api.CapManageACL) {
		losesManage := nextEffect != api.EffectAllow || !slices.Contains(nextCaps, api.CapManageACL)
		if losesManage {
			if counter, ok := h.Store.(spaceManagerCounter); ok {
				others, err := counter.CountOtherActiveSpaceManagers(ctx, existing.SpaceID, existing.RuleID, in.Now)
				if err != nil {
					return err
				}
				if others == 0 {
					return api.ErrLastManagerProtected
				}
			}
		}
	}

	// Hierarchy guard: prevent weakening or flipping to deny on a protected superior/owner.
	if pol.EnforceHierarchyGuard && engine.NormalizePrincipalKind(existing.PrincipalKind) == api.PrincipalUser {
		spaceOwnerID, ancestorMgrs, ownerTeamOwners := h.loadHierarchyProtectionContext(ctx, p.AccountID, existing.SpaceID)
		if engine.IsHierarchyProtectedTarget(p.AccountID, spaceOwnerID, ancestorMgrs, ownerTeamOwners, existing.PrincipalKind, existing.PrincipalID) {
			if nextEffect == api.EffectDeny {
				return api.ErrHierarchyProtected
			}
			for _, oldCap := range existing.Capabilities {
				if !slices.Contains(nextCaps, oldCap) {
					return api.ErrHierarchyProtected
				}
			}
		}
	}

	// Delegation superset: non-super-admins cannot add capabilities they do not hold.
	if pol.EnforceDelegationSuperset && nextEffect == api.EffectAllow && h.Evaluator != nil {
		targetNode := ""
		if existing.TargetKind == api.TargetNode {
			targetNode = existing.TargetID
		}
		actorDec, err := h.Evaluator.Evaluate(ctx, api.EvaluateInput{
			SpaceID:     existing.SpaceID,
			NodeID:      targetNode,
			AncestorIDs: ancestors,
			AccountID:   p.AccountID,
			SuperAdmin:  false,
		})
		if err != nil {
			return err
		}
		added := make([]string, 0, len(nextCaps))
		for _, c := range nextCaps {
			if existing.Effect != api.EffectAllow || !slices.Contains(existing.Capabilities, c) {
				added = append(added, c)
			}
		}
		if len(added) > 0 && !engine.CheckDelegationSuperset(actorDec.Capabilities, api.EffectAllow, added) {
			return api.ErrDelegationExceedsActor
		}
	}
	return nil
}

func (h Handlers) validateDeleteRuleGovernance(ctx context.Context, p access.Principal, existing api.Rule, now int64) error {
	if h.isPlatformAdmin(ctx, p) {
		return nil
	}
	pol := cfgpkg.Load(ctx, h.RuntimeCfg)
	if pol.ProtectLastSpaceManager && existing.TargetKind == api.TargetSpace && existing.Effect == api.EffectAllow && slices.Contains(existing.Capabilities, api.CapManageACL) {
		if counter, ok := h.Store.(spaceManagerCounter); ok {
			others, err := counter.CountOtherActiveSpaceManagers(ctx, existing.SpaceID, existing.RuleID, now)
			if err != nil {
				return err
			}
			if others == 0 {
				return api.ErrLastManagerProtected
			}
		}
	}
	if pol.EnforceHierarchyGuard && existing.Effect == api.EffectAllow && engine.NormalizePrincipalKind(existing.PrincipalKind) == api.PrincipalUser {
		spaceOwnerID, ancestorMgrs, ownerTeamOwners := h.loadHierarchyProtectionContext(ctx, p.AccountID, existing.SpaceID)
		if engine.IsHierarchyProtectedTarget(p.AccountID, spaceOwnerID, ancestorMgrs, ownerTeamOwners, existing.PrincipalKind, existing.PrincipalID) {
			return api.ErrHierarchyProtected
		}
	}
	return nil
}

type hydratedDisplay struct {
	name     string
	subtitle string
	avatar   string
}

type hydrationMaps struct {
	users  map[string]hydratedDisplay
	teams  map[string]hydratedDisplay
	spaces map[string]string
}

func (h Handlers) batchHydrate(ctx context.Context, userIDs, teamIDs, spaceIDs []string) hydrationMaps {
	m := hydrationMaps{
		users:  make(map[string]hydratedDisplay, len(userIDs)),
		teams:  make(map[string]hydratedDisplay, len(teamIDs)),
		spaces: make(map[string]string, len(spaceIDs)),
	}
	if len(userIDs) > 0 {
		var cards map[string]ProfileCard
		var accs map[string]AccountSummary
		if h.Profiles != nil {
			if c, err := h.Profiles.BatchByAccountIDs(ctx, userIDs); err == nil {
				cards = c
			}
		}
		if h.Accounts != nil {
			if a, err := h.Accounts.BatchByAccountIDs(ctx, userIDs); err == nil {
				accs = a
			}
		}
		for _, id := range userIDs {
			c := cards[id]
			a := accs[id]
			name := strings.TrimSpace(c.Nickname)
			if name == "" {
				name = strings.TrimSpace(c.Username)
			}
			if name == "" {
				name = strings.TrimSpace(a.Email)
			}
			sub := strings.TrimSpace(a.Email)
			if sub == name {
				sub = strings.TrimSpace(c.JobTitle)
			}
			if name != "" || sub != "" || c.Avatar != "" {
				m.users[id] = hydratedDisplay{name: name, subtitle: sub, avatar: c.Avatar}
			}
		}
	}
	if len(teamIDs) > 0 && h.Teams != nil {
		if ts, err := h.Teams.BatchTeamSummaries(ctx, teamIDs); err == nil {
			for id, t := range ts {
				m.teams[id] = hydratedDisplay{name: t.Name, subtitle: t.Kind}
			}
		}
	}
	if len(spaceIDs) > 0 && h.NodeLookup != nil {
		if ml, ok := h.NodeLookup.(spaceMetaLookup); ok {
			if sp, err := ml.BatchSpaceNames(ctx, spaceIDs); err == nil {
				m.spaces = sp
			}
		}
	}
	return m
}

func (h Handlers) hydrateRuleDTOs(ctx context.Context, rules []api.Rule) []ruleDTO {
	userIDs := make([]string, 0)
	teamIDs := make([]string, 0)
	spaceIDs := make([]string, 0)
	for _, r := range rules {
		if r.SpaceID != "" {
			spaceIDs = append(spaceIDs, r.SpaceID)
		}
		switch engine.NormalizePrincipalKind(r.PrincipalKind) {
		case api.PrincipalUser:
			if r.PrincipalID != "" {
				userIDs = append(userIDs, r.PrincipalID)
			}
		case api.PrincipalTeam:
			if r.PrincipalID != "" {
				teamIDs = append(teamIDs, r.PrincipalID)
			}
		}
	}
	hm := h.batchHydrate(ctx, userIDs, teamIDs, spaceIDs)
	out := make([]ruleDTO, 0, len(rules))
	for _, ru := range rules {
		dto := toRuleDTO(ru)
		if sn := hm.spaces[ru.SpaceID]; sn != "" {
			dto.SpaceName = sn
		}
		switch dto.PrincipalKind {
		case api.PrincipalUser:
			if d, ok := hm.users[dto.PrincipalID]; ok {
				dto.PrincipalName = d.name
				dto.PrincipalSubtitle = d.subtitle
				dto.PrincipalAvatar = d.avatar
			}
		case api.PrincipalTeam:
			if d, ok := hm.teams[dto.PrincipalID]; ok {
				dto.PrincipalName = d.name
				dto.PrincipalSubtitle = d.subtitle
			}
		case api.PrincipalRole:
			dto.PrincipalName = dto.PrincipalID
		}
		out = append(out, dto)
	}
	return out
}

func (h Handlers) hydrateRuleMatchGroups(ctx context.Context, a, b, c []api.RuleMatch) ([]ruleMatchDTO, []ruleMatchDTO, []ruleMatchDTO) {
	userIDs := make([]string, 0)
	teamIDs := make([]string, 0)
	collect := func(list []api.RuleMatch) {
		for _, m := range list {
			switch engine.NormalizePrincipalKind(m.PrincipalKind) {
			case api.PrincipalUser:
				if m.PrincipalID != "" {
					userIDs = append(userIDs, m.PrincipalID)
				}
			case api.PrincipalTeam:
				if m.PrincipalID != "" {
					teamIDs = append(teamIDs, m.PrincipalID)
				}
			}
		}
	}
	collect(a)
	collect(b)
	collect(c)
	hm := h.batchHydrate(ctx, userIDs, teamIDs, nil)
	convert := func(list []api.RuleMatch) []ruleMatchDTO {
		out := toRuleMatchDTOs(list)
		for i := range out {
			switch out[i].PrincipalKind {
			case api.PrincipalUser:
				if d, ok := hm.users[out[i].PrincipalID]; ok {
					out[i].PrincipalName = d.name
					out[i].PrincipalSubtitle = d.subtitle
				}
			case api.PrincipalTeam:
				if d, ok := hm.teams[out[i].PrincipalID]; ok {
					out[i].PrincipalName = d.name
					out[i].PrincipalSubtitle = d.subtitle
				}
			case api.PrincipalRole:
				out[i].PrincipalName = out[i].PrincipalID
			}
		}
		return out
	}
	return convert(a), convert(b), convert(c)
}
