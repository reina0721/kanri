package store

import (
	"context"
	"slices"
	"strings"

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
				// Membership in a child team inherits access from rules targeting ancestor teams
				// with includeSubteams=true; child-team role does NOT elevate rank on an ancestor team
				// (so a sub-team owner matches ancestor "any" rules, not ancestor "owner_only" rules).
				for _, ancID := range dt.AncestorTeamIDs {
					if ancID != "" {
						p.TeamIDs[ancID] = struct{}{}
						p.EffectiveTeamRoles[ancID] = higherTeamRole(p.EffectiveTeamRoles[ancID], "member")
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

	// 3. Owning department owner (and ancestor department owners) implicit governance on department spaces.
	if pol.OwnerTeamManagerImplicitManage && spaceID != "" && s.spaceLookup != nil && s.teams != nil {
		if ml, ok := s.spaceLookup.(SpaceMetaLookup); ok {
			if meta, mErr := ml.LookupSpaceMeta(ctx, spaceID); mErr == nil && meta.Exists && meta.OwnerTeamID != "" {
				if ownerRes, ok2 := s.teams.(teamsOwnerResolver); ok2 {
					if refs, rErr := ownerRes.ResolveTeamOwners(ctx, meta.OwnerTeamID, true); rErr == nil {
						for _, ref := range refs {
							if ref.LeadAccountID == accountID || slices.Contains(ref.OwnerAccountIDs, accountID) {
								p.OwnerTeamImplicitManage = true
								break
							}
						}
					}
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
