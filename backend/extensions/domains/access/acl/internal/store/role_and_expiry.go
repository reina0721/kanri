package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/engine"
)

func roleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 3
	case "manager", "admin":
		return 2
	case "member":
		return 1
	default:
		return 0
	}
}

func higherTeamRole(cur, next string) string {
	if roleRank(next) > roleRank(cur) {
		return next
	}
	if cur == "" {
		return next
	}
	return cur
}

func (s *Store) resolvePrincipalsForSpace(ctx context.Context, accountID, spaceID string) (engine.Principals, error) {
	pol := cfgpkg.Load(ctx, s.runtimeCfg)
	p := engine.Principals{
		AccountID:            accountID,
		TeamIDs:              make(map[string]struct{}),
		DirectTeamRoles:      make(map[string]string),
		EffectiveTeamRoles:   make(map[string]string),
		EffectiveRoles:       make(map[string]struct{}),
		EnableRolePrincipals: pol.EnableRolePrincipals,
		EnableOrgCeilings:    pol.EnableOrgCeilingsOnACL,
	}
	if accountID == "" {
		return p, nil
	}

	// 0. Check external guest isolation ceiling before resolving team/all-users grants.
	if s.guestScope != nil {
		isGuest, allowedSpaces, gErr := s.guestScope.ResolveGuestScope(ctx, accountID)
		if gErr != nil {
			return engine.Principals{}, gErr
		}
		if isGuest {
			p.IsExternalGuest = true
			p.AllowedSpaceIDs = make(map[string]struct{}, len(allowedSpaces))
			for _, sid := range allowedSpaces {
				if sid != "" {
					p.AllowedSpaceIDs[sid] = struct{}{}
				}
			}
		}
	}

	// 1. Resolve org memberships, direct vs ancestor team roles, and Org SCP Ceilings.
	if s.teams != nil {
		if orgReader, ok := s.teams.(teamsOrgContextReader); ok {
			orgCtx, err := orgReader.ResolveAccountOrgContext(ctx, accountID)
			if err != nil {
				return engine.Principals{}, err
			}
			for _, id := range orgCtx.EffectiveTeamIDs {
				if id != "" {
					p.TeamIDs[id] = struct{}{}
				}
			}
			for _, dt := range orgCtx.DirectTeams {
				if dt.TeamID == "" {
					continue
				}
				r := strings.ToLower(strings.TrimSpace(dt.Role))
				if r == "" {
					r = "member"
				}
				p.TeamIDs[dt.TeamID] = struct{}{}
				p.DirectTeamRoles[dt.TeamID] = higherTeamRole(p.DirectTeamRoles[dt.TeamID], r)
				p.EffectiveTeamRoles[dt.TeamID] = higherTeamRole(p.EffectiveTeamRoles[dt.TeamID], r)
				// Membership in a child team matches ancestor-team rules with includeSubteams=true.
				// Under default "preserve_member_role", the member's rank in their subteam is preserved
				// (matching L2 RBAC TeamRoleBinding semantics so targeting a parent department with
				// includeSubteams=true + owner_only matches sub-department owners while includeSubteams=false
				// strictly matches direct owners only). Under "flatten_to_member", subteam rank is flattened
				// to "member" on ancestor teams.
				ancRole := r
				if pol.SubteamRoleInheritanceMode == cfgpkg.SubteamRoleFlattenToMember {
					ancRole = "member"
				}
				for _, ancID := range dt.AncestorTeamIDs {
					if ancID != "" {
						p.TeamIDs[ancID] = struct{}{}
						p.EffectiveTeamRoles[ancID] = higherTeamRole(p.EffectiveTeamRoles[ancID], ancRole)
					}
				}
			}
			for _, ceil := range orgCtx.OrgCeilings {
				if len(ceil.DeniedPermissions) > 0 {
					p.OrgCeilings = append(p.OrgCeilings, engine.OrgCeiling{
						TeamID:            ceil.TeamID,
						TeamName:          ceil.TeamName,
						DeniedPermissions: slices.Clone(ceil.DeniedPermissions),
					})
				}
			}
		} else {
			direct, eff, err := s.teams.ResolveAccountTeams(ctx, accountID)
			if err != nil {
				return engine.Principals{}, err
			}
			for _, id := range direct {
				if id != "" {
					p.TeamIDs[id] = struct{}{}
					p.DirectTeamRoles[id] = "member"
					p.EffectiveTeamRoles[id] = "member"
				}
			}
			for _, id := range eff {
				if id != "" {
					p.TeamIDs[id] = struct{}{}
					p.EffectiveTeamRoles[id] = higherTeamRole(p.EffectiveTeamRoles[id], "member")
				}
			}
		}
	}

	// 2. Resolve effective RBAC role names for PrincipalRole ("role") matching.
	if pol.EnableRolePrincipals && s.rbacRoles != nil {
		var roles []string
		var err error
		if cached, ok := s.rbacRoles.(rbacCachedUserRoles); ok {
			roles, err = cached.EffectiveRolesCached(ctx, accountID)
		} else {
			roles, err = s.rbacRoles.RoleNamesByAccount(ctx, accountID)
		}
		if err != nil {
			return engine.Principals{}, err
		}
		for _, rn := range roles {
			if rn != "" {
				p.EffectiveRoles[rn] = struct{}{}
			}
		}
	}

	// 3. Owning & co-owning department steward (and ancestor department steward) implicit governance continuity.
	if pol.OwnerTeamManagerImplicitManage && spaceID != "" && s.spaceLookup != nil && s.teams != nil {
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
		if len(stewardTeamIDs) > 0 {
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
					if ref.LeadAccountID == accountID || slices.Contains(ref.OwnerAccountIDs, accountID) {
						p.OwnerTeamImplicitManage = true
						p.OwnerTeamImplicitFullManager = pol.OwnerTeamImplicitCapabilitiesMode == cfgpkg.ImplicitCapsFullManager
						break
					}
				}
				if p.OwnerTeamImplicitManage {
					break
				}
			}
		}
	}

	return p, nil
}

// CountOtherActiveSpaceManagers counts active space-level allow rules granting manage_acl
// other than excludeRuleID (used to prevent space lockout).
func (s *Store) CountOtherActiveSpaceManagers(ctx context.Context, spaceID, excludeRuleID string, nowMillis int64) (int, error) {
	snap, err := s.loadSpaceSnapshot(ctx, spaceID)
	if err != nil {
		return 0, err
	}
	return engine.CountOtherActiveSpaceManagers(snap, excludeRuleID, nowMillis), nil
}

func (s *Store) CountRulesForRole(ctx context.Context, roleName string) (int64, error) {
	roleName = strings.TrimSpace(roleName)
	if roleName == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colRules).Count(ctx, datastore.And(
		datastore.Eq("principalKind", api.PrincipalRole),
		datastore.Eq("principalId", roleName),
	))
}

func (s *Store) ListRulesForRole(ctx context.Context, roleName string) ([]api.Rule, error) {
	roleName = strings.TrimSpace(roleName)
	if roleName == "" {
		return []api.Rule{}, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[ruleDoc](
		ctx,
		st.Collection(colRules),
		datastore.And(
			datastore.Eq("principalKind", api.PrincipalRole),
			datastore.Eq("principalId", roleName),
		),
		datastore.WithSort(datastore.Desc("updatedAt")),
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

func (s *Store) RenameRoleInRules(ctx context.Context, oldName, newName string, now int64) (int64, error) {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == newName {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var updated int64
	var epochs map[string]int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		filter := datastore.And(
			datastore.Eq("principalKind", api.PrincipalRole),
			datastore.Eq("principalId", oldName),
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
		cnt, err := st.Collection(colRules).UpdateMany(
			txCtx,
			filter,
			datastore.NewUpdate().Set("principalId", newName).Set("updatedAt", now),
		)
		if err != nil {
			return err
		}
		updated = cnt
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
	return updated, nil
}

func (s *Store) PurgeRulesForRole(ctx context.Context, roleName string, _ int64) (int64, error) {
	roleName = strings.TrimSpace(roleName)
	if roleName == "" {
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
			datastore.Eq("principalKind", api.PrincipalRole),
			datastore.Eq("principalId", roleName),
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

// PurgeExpiredRules removes ACL rules whose expiresAt timestamp has elapsed and bumps
// every affected space's epoch to keep caches and sync clients consistent.
func (s *Store) PurgeExpiredRules(ctx context.Context, now int64) (int64, error) {
	if now <= 0 {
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
			datastore.Exists("expiresAt", true),
			datastore.Gt("expiresAt", int64(0)),
			datastore.Lte("expiresAt", now),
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

// InitialTeamGrant declares an optional collaborator team grant created atomically with a space.
type InitialTeamGrant = struct {
	TeamID          string
	PresetKey       string
	TeamRoleScope   string
	IncludeSubteams *bool
}

// SpaceGovernanceInitInput bundles orthogonal stewardship + initial audience rules seeded atomically on space creation.
type SpaceGovernanceInitInput = struct {
	SpaceID            string
	StewardTeamIDs     []string
	MemberPreset       string
	PublicAccessPreset string
	SharedTeamGrants   []InitialTeamGrant
	ActorAccountID     string
	Now                int64
}

// SpaceGovernanceSummary is a batch-computed read-only projection of space-level ACL governance & public access.
type SpaceGovernanceSummary = struct {
	DirectManagerUserIDs []string
	ManagerTeamIDs       []string
	ManagerRoleNames     []string
	TeamRuleTeamIDs      []string
	AllUsersPreset       string
	AllUsersCapabilities []string
	RuleCount            int
}

func (s *Store) resolvePresetCapabilities(ctx context.Context, st datastore.Store, presetKey string, now int64) (allowCaps []string, denyCaps []string, resolvedKey string) {
	key := strings.ToLower(strings.TrimSpace(presetKey))
	if key == "" || key == "none" {
		return nil, nil, ""
	}
	var pDoc presetDoc
	if found, err := st.Collection(colPresets).FindOne(ctx, datastore.Eq("key", key), &pDoc, datastore.WithOnePrimaryRead()); err == nil && found {
		return slices.Clone(pDoc.AllowCapabilities), slices.Clone(pDoc.DenyCapabilities), pDoc.Key
	}
	for _, bp := range engine.BuiltinPresets(now) {
		if bp.Key == key {
			return slices.Clone(bp.AllowCapabilities), slices.Clone(bp.DenyCapabilities), bp.Key
		}
	}
	return nil, nil, ""
}

// InitDepartmentSpaceRules idempotently seeds initial department-owner (manager) and optional
// department-member allow rules on a newly created department-owned space, controlled by
// access.acl runtime configuration and optional per-request memberPresetOverride ("none" skips
// only the regular-member rule while still preserving department-owner governance).
func (s *Store) InitDepartmentSpaceRules(ctx context.Context, spaceID, ownerTeamID, memberPresetOverride, actorAccountID string, now int64) error {
	return s.InitSpaceGovernanceRules(ctx, SpaceGovernanceInitInput{
		SpaceID:        spaceID,
		StewardTeamIDs: []string{ownerTeamID},
		MemberPreset:   memberPresetOverride,
		ActorAccountID: actorAccountID,
		Now:            now,
	})
}

// InitSpaceGovernanceRules atomically seeds steward team governance rules (for primary owning team
// and co-governing teams), optional company-wide public access (all_users), and optional collaborator
// department grants in a single transaction.
func (s *Store) InitSpaceGovernanceRules(ctx context.Context, in SpaceGovernanceInitInput) error {
	spaceID := strings.TrimSpace(in.SpaceID)
	if spaceID == "" {
		return nil
	}
	pol := cfgpkg.Load(ctx, s.runtimeCfg)
	stewards := make([]string, 0, len(in.StewardTeamIDs))
	for _, raw := range in.StewardTeamIDs {
		tid := strings.TrimSpace(raw)
		if tid != "" && !slices.Contains(stewards, tid) {
			stewards = append(stewards, tid)
		}
	}
	pubPreset := strings.ToLower(strings.TrimSpace(in.PublicAccessPreset))
	if pubPreset == "none" {
		pubPreset = ""
	}
	if len(stewards) == 0 && pubPreset == "" && len(in.SharedTeamGrants) == 0 {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}

	override := strings.ToLower(strings.TrimSpace(in.MemberPreset))
	seedStewardRules := len(stewards) > 0 && (pol.AutoProvisionDepartmentSpaceRules || (override != "" && override != "none"))
	memberPresetKey := override
	if memberPresetKey == "" {
		memberPresetKey = pol.DefaultDepartmentMemberPreset
	}
	if memberPresetKey == "none" {
		memberPresetKey = ""
	}
	var memberCaps []string
	var resolvedMemberPreset string
	if seedStewardRules && memberPresetKey != "" {
		memberCaps, _, resolvedMemberPreset = s.resolvePresetCapabilities(ctx, st, memberPresetKey, in.Now)
	}
	var pubAllowCaps, pubDenyCaps []string
	var resolvedPubPreset string
	if pubPreset != "" {
		pubAllowCaps, pubDenyCaps, resolvedPubPreset = s.resolvePresetCapabilities(ctx, st, pubPreset, in.Now)
	}

	includeSub := pol.TeamRuleDefaultIncludeSubteams
	var ep int64
	var insertedAny bool
	idSeq := int64(0)
	nextRuleID := func() (string, error) {
		idSeq++
		return engine.NewID(time.UnixMilli(in.Now + idSeq))
	}

	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		rulesCol := st.Collection(colRules)

		// Batch-load existing space-level allow rules in a single query to avoid loop FindOne RTTs.
		existingRules, err := datastore.FindAll[ruleDoc](
			txCtx,
			rulesCol,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("targetKind", api.TargetSpace),
				datastore.Eq("targetId", spaceID),
				datastore.Eq("effect", api.EffectAllow),
			),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		type existingRuleKey struct {
			principalKind string
			principalID   string
			teamRoleScope string
		}
		existingSet := make(map[existingRuleKey]struct{}, len(existingRules))
		for _, r := range existingRules {
			existingSet[existingRuleKey{
				principalKind: r.PrincipalKind,
				principalID:   r.PrincipalID,
				teamRoleScope: r.TeamRoleScope,
			}] = struct{}{}
		}

		toInsert := make([]ruleDoc, 0, len(stewards)*2+len(in.SharedTeamGrants)+2)

		// 1. Steward teams (primary owning department + co-governing cross-department teams).
		if seedStewardRules {
			for _, tid := range stewards {
				// 1a. Always seed department owner_only -> manager governance rule.
				ownerKey := existingRuleKey{
					principalKind: api.PrincipalTeam,
					principalID:   tid,
					teamRoleScope: api.TeamRoleScopeOwnerOnly,
				}
				if _, foundOwner := existingSet[ownerKey]; !foundOwner {
					rid, err := nextRuleID()
					if err != nil {
						return err
					}
					toInsert = append(toInsert, ruleDoc{
						RuleID:            rid,
						SpaceID:           spaceID,
						TargetKind:        api.TargetSpace,
						TargetID:          spaceID,
						TargetAncestorIDs: []string{},
						PrincipalKind:     api.PrincipalTeam,
						PrincipalID:       tid,
						IncludeSubteams:   &includeSub,
						TeamRoleScope:     api.TeamRoleScopeOwnerOnly,
						Effect:            api.EffectAllow,
						Capabilities:      api.AllCapabilities(),
						PresetKey:         "manager",
						InheritToChildren: true,
						Note:              "Owning department owners initial governance",
						CreatedBy:         in.ActorAccountID,
						CreatedAt:         in.Now,
						UpdatedAt:         in.Now,
					})
					existingSet[ownerKey] = struct{}{}
				}

				// 1b. Optional regular department members access rule.
				if len(memberCaps) > 0 {
					memberKey := existingRuleKey{
						principalKind: api.PrincipalTeam,
						principalID:   tid,
						teamRoleScope: api.TeamRoleScopeAny,
					}
					if _, foundMember := existingSet[memberKey]; !foundMember {
						rid, err := nextRuleID()
						if err != nil {
							return err
						}
						toInsert = append(toInsert, ruleDoc{
							RuleID:            rid,
							SpaceID:           spaceID,
							TargetKind:        api.TargetSpace,
							TargetID:          spaceID,
							TargetAncestorIDs: []string{},
							PrincipalKind:     api.PrincipalTeam,
							PrincipalID:       tid,
							IncludeSubteams:   &includeSub,
							TeamRoleScope:     api.TeamRoleScopeAny,
							Effect:            api.EffectAllow,
							Capabilities:      memberCaps,
							PresetKey:         resolvedMemberPreset,
							InheritToChildren: true,
							Note:              "Owning department members initial access",
							CreatedBy:         in.ActorAccountID,
							CreatedAt:         in.Now,
							UpdatedAt:         in.Now,
						})
						existingSet[memberKey] = struct{}{}
					}
				}
			}
		}

		// 2. Optional company-wide public access (all_users) projected directly to acl_rules.
		if len(pubAllowCaps) > 0 {
			pubKey := existingRuleKey{principalKind: api.PrincipalAllUsers}
			if _, foundPub := existingSet[pubKey]; !foundPub {
				rid, err := nextRuleID()
				if err != nil {
					return err
				}
				toInsert = append(toInsert, ruleDoc{
					RuleID:            rid,
					SpaceID:           spaceID,
					TargetKind:        api.TargetSpace,
					TargetID:          spaceID,
					TargetAncestorIDs: []string{},
					PrincipalKind:     api.PrincipalAllUsers,
					PrincipalID:       "",
					Effect:            api.EffectAllow,
					Capabilities:      pubAllowCaps,
					PresetKey:         resolvedPubPreset,
					InheritToChildren: true,
					Note:              "Company-wide public space access",
					CreatedBy:         in.ActorAccountID,
					CreatedAt:         in.Now,
					UpdatedAt:         in.Now,
				})
				existingSet[pubKey] = struct{}{}
				if len(pubDenyCaps) > 0 {
					denyID, err := nextRuleID()
					if err != nil {
						return err
					}
					toInsert = append(toInsert, ruleDoc{
						RuleID:            denyID,
						SpaceID:           spaceID,
						TargetKind:        api.TargetSpace,
						TargetID:          spaceID,
						TargetAncestorIDs: []string{},
						PrincipalKind:     api.PrincipalAllUsers,
						PrincipalID:       "",
						Effect:            api.EffectDeny,
						Capabilities:      pubDenyCaps,
						PresetKey:         resolvedPubPreset,
						InheritToChildren: true,
						Note:              "Company-wide public space access",
						CreatedBy:         in.ActorAccountID,
						CreatedAt:         in.Now,
						UpdatedAt:         in.Now,
					})
				}
			}
		}

		// 3. Optional extra collaborator department grants.
		for _, g := range in.SharedTeamGrants {
			tid := strings.TrimSpace(g.TeamID)
			if tid == "" {
				continue
			}
			allowCaps, _, resKey := s.resolvePresetCapabilities(ctx, st, g.PresetKey, in.Now)
			if len(allowCaps) == 0 {
				continue
			}
			scope, ok := engine.NormalizeTeamRoleScope(g.TeamRoleScope)
			if !ok {
				scope = api.TeamRoleScopeAny
			}
			inc := includeSub
			if g.IncludeSubteams != nil {
				inc = *g.IncludeSubteams
			}
			sharedKey := existingRuleKey{
				principalKind: api.PrincipalTeam,
				principalID:   tid,
				teamRoleScope: scope,
			}
			if _, foundShared := existingSet[sharedKey]; !foundShared {
				rid, err := nextRuleID()
				if err != nil {
					return err
				}
				toInsert = append(toInsert, ruleDoc{
					RuleID:            rid,
					SpaceID:           spaceID,
					TargetKind:        api.TargetSpace,
					TargetID:          spaceID,
					TargetAncestorIDs: []string{},
					PrincipalKind:     api.PrincipalTeam,
					PrincipalID:       tid,
					IncludeSubteams:   &inc,
					TeamRoleScope:     scope,
					Effect:            api.EffectAllow,
					Capabilities:      allowCaps,
					PresetKey:         resKey,
					InheritToChildren: true,
					Note:              "Collaborator department initial access",
					CreatedBy:         in.ActorAccountID,
					CreatedAt:         in.Now,
					UpdatedAt:         in.Now,
				})
				existingSet[sharedKey] = struct{}{}
			}
		}

		for _, doc := range toInsert {
			// rtt-guard:bounded bounded by steward and initial collaborator team grants per space create/sync
			if err := rulesCol.Insert(txCtx, doc); err != nil {
				return err
			}
			insertedAny = true
		}

		if insertedAny {
			var epErr error
			ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
			return epErr
		}
		return nil
	})
	if err != nil {
		return err
	}
	if insertedAny {
		s.invalidateSpace(ctx, spaceID, ep)
	}
	return nil
}

// SyncSpaceStewardRules reconciles space-level department ACL rules when a space's ownerTeamId
// or coOwnerTeamIds changes during UpdateSpace ("none" | "add_new" | "replace_old").
func (s *Store) SyncSpaceStewardRules(ctx context.Context, spaceID string, oldStewardTeamIDs, newStewardTeamIDs []string, memberPreset, syncMode, actorAccountID string, now int64) error {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil
	}
	pol := cfgpkg.Load(ctx, s.runtimeCfg)
	mode := strings.ToLower(strings.TrimSpace(syncMode))
	if mode == "" {
		mode = pol.AutoSyncDepartmentRulesOnOwnerTeamChange
	}
	if mode == cfgpkg.OwnerChangeSyncNone {
		return nil
	}

	oldSet := make(map[string]struct{}, len(oldStewardTeamIDs))
	for _, id := range oldStewardTeamIDs {
		if t := strings.TrimSpace(id); t != "" {
			oldSet[t] = struct{}{}
		}
	}
	newSet := make(map[string]struct{}, len(newStewardTeamIDs))
	added := make([]string, 0, len(newStewardTeamIDs))
	for _, id := range newStewardTeamIDs {
		t := strings.TrimSpace(id)
		if t == "" {
			continue
		}
		newSet[t] = struct{}{}
		if _, existed := oldSet[t]; !existed {
			added = append(added, t)
		}
	}
	removed := make([]string, 0, len(oldSet))
	for id := range oldSet {
		if _, kept := newSet[id]; !kept {
			removed = append(removed, id)
		}
	}

	if mode == cfgpkg.OwnerChangeSyncReplaceOld && len(removed) > 0 {
		st, err := s.store()
		if err != nil {
			return err
		}
		var ep int64
		var deleted int64
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			cnt, dErr := st.Collection(colRules).DeleteMany(
				txCtx,
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.Eq("targetKind", api.TargetSpace),
					datastore.Eq("targetId", spaceID),
					datastore.Eq("principalKind", api.PrincipalTeam),
					datastore.In("principalId", removed...),
				),
			)
			if dErr != nil {
				return dErr
			}
			deleted = cnt
			if deleted > 0 {
				var epErr error
				ep, epErr = s.bumpSpaceEpoch(txCtx, st, spaceID)
				return epErr
			}
			return nil
		})
		if err != nil {
			return err
		}
		if deleted > 0 {
			s.invalidateSpace(ctx, spaceID, ep)
		}
	}
	if len(added) > 0 {
		return s.InitSpaceGovernanceRules(ctx, SpaceGovernanceInitInput{
			SpaceID:        spaceID,
			StewardTeamIDs: added,
			MemberPreset:   memberPreset,
			ActorAccountID: actorAccountID,
			Now:            now,
		})
	}
	return nil
}

// BatchSpaceGovernanceSummary computes space-level ACL governance & public access projections
// across spaceIDs in a single datastore query (zero N+1).
func (s *Store) BatchSpaceGovernanceSummary(ctx context.Context, spaceIDs []string) (map[string]SpaceGovernanceSummary, error) {
	out := make(map[string]SpaceGovernanceSummary, len(spaceIDs))
	uniq := make([]string, 0, len(spaceIDs))
	for _, raw := range spaceIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return out, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	docs, err := datastore.FindAll[ruleDoc](
		ctx,
		st.Collection(colRules),
		datastore.And(
			datastore.In("spaceId", uniq...),
			datastore.Eq("targetKind", api.TargetSpace),
			datastore.Or(
				datastore.Exists("expiresAt", false),
				datastore.Eq("expiresAt", nil),
				datastore.Gt("expiresAt", now),
			),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		sum := out[d.SpaceID]
		sum.RuleCount++
		if d.Effect != api.EffectAllow {
			out[d.SpaceID] = sum
			continue
		}
		pk := engine.NormalizePrincipalKind(d.PrincipalKind)
		hasManage := slices.Contains(d.Capabilities, api.CapManageACL)
		switch pk {
		case api.PrincipalUser:
			if hasManage && d.PrincipalID != "" && !slices.Contains(sum.DirectManagerUserIDs, d.PrincipalID) {
				sum.DirectManagerUserIDs = append(sum.DirectManagerUserIDs, d.PrincipalID)
			}
		case api.PrincipalTeam:
			if d.PrincipalID != "" && !slices.Contains(sum.TeamRuleTeamIDs, d.PrincipalID) {
				sum.TeamRuleTeamIDs = append(sum.TeamRuleTeamIDs, d.PrincipalID)
			}
			if hasManage && d.PrincipalID != "" && !slices.Contains(sum.ManagerTeamIDs, d.PrincipalID) {
				sum.ManagerTeamIDs = append(sum.ManagerTeamIDs, d.PrincipalID)
			}
		case api.PrincipalRole:
			if hasManage && d.PrincipalID != "" && !slices.Contains(sum.ManagerRoleNames, d.PrincipalID) {
				sum.ManagerRoleNames = append(sum.ManagerRoleNames, d.PrincipalID)
			}
		case api.PrincipalAllUsers:
			if d.PresetKey != "" && sum.AllUsersPreset == "" {
				sum.AllUsersPreset = d.PresetKey
			}
			for _, cap := range d.Capabilities {
				if !slices.Contains(sum.AllUsersCapabilities, cap) {
					sum.AllUsersCapabilities = append(sum.AllUsersCapabilities, cap)
				}
			}
		}
		out[d.SpaceID] = sum
	}
	return out, nil
}

// RevokeDirectRulesForAccountWithReport deletes all direct user rules for accountID and reports
// any affected spaces that now lack active space-level manage_acl rules and active steward owners.
func (s *Store) RevokeDirectRulesForAccountWithReport(ctx context.Context, accountID string, now int64) (int64, []string, error) {
	st, err := s.store()
	if err != nil {
		return 0, nil, err
	}
	var deleted int64
	var affectedSpaceIDs []string
	var epochs map[string]int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		filter := datastore.And(
			datastore.Eq("principalKind", api.PrincipalUser),
			datastore.Eq("principalId", accountID),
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
		epochs = make(map[string]int64, len(spaces))
		cnt, err := st.Collection(colRules).DeleteMany(txCtx, filter)
		if err != nil {
			return err
		}
		deleted = cnt
		for spaceID := range spaces {
			affectedSpaceIDs = append(affectedSpaceIDs, spaceID)
			ep, err := s.bumpSpaceEpoch(txCtx, st, spaceID)
			if err != nil {
				return err
			}
			epochs[spaceID] = ep
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	for spaceID, ep := range epochs {
		s.invalidateSpace(ctx, spaceID, ep)
	}
	if len(affectedSpaceIDs) == 0 {
		return deleted, []string{}, nil
	}
	slices.Sort(affectedSpaceIDs)
	unmanaged := make([]string, 0)
	for _, sid := range affectedSpaceIDs {
		others, cErr := s.CountOtherActiveSpaceManagers(ctx, sid, "", now)
		if cErr == nil && others > 0 {
			continue
		}
		// Check whether an owning/co-owning department (or ancestor) still has active stewards.
		hasSteward := false
		if s.spaceLookup != nil && s.teams != nil {
			var stewardTeams []string
			if sl, ok := s.spaceLookup.(SpaceStewardLookup); ok {
				stewardTeams, _ = sl.LookupSpaceStewardTeamIDs(ctx, sid)
			} else if ml, ok := s.spaceLookup.(SpaceMetaLookup); ok {
				if meta, mErr := ml.LookupSpaceMeta(ctx, sid); mErr == nil && meta.Exists && meta.OwnerTeamID != "" {
					stewardTeams = []string{meta.OwnerTeamID}
				}
			}
			if ownerRes, ok2 := s.teams.(teamsOwnerResolver); ok2 {
				for _, tid := range stewardTeams {
					if refs, rErr := ownerRes.ResolveTeamOwners(ctx, tid, true); rErr == nil {
						for _, ref := range refs {
							if len(ref.OwnerAccountIDs) > 0 || ref.LeadAccountID != "" {
								hasSteward = true
								break
							}
						}
					}
					if hasSteward {
						break
					}
				}
			}
		}
		if !hasSteward {
			unmanaged = append(unmanaged, sid)
		}
	}
	return deleted, unmanaged, nil
}
