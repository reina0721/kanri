package http

import "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"

func toPermissionSourceDataList(in []api.PermissionSource) []PermissionSourceData {
	out := make([]PermissionSourceData, 0, len(in))
	for _, s := range in {
		out = append(out, PermissionSourceData{
			SourceKind:        s.SourceKind,
			RoleName:          s.RoleName,
			ViaRoleName:       s.ViaRoleName,
			TeamID:            s.TeamID,
			TeamName:          s.TeamName,
			ViaDirectTeamName: s.ViaDirectTeamName,
			MatchedMemberRole: s.MatchedMemberRole,
			BindingID:         s.BindingID,
			ScopeKind:         s.ScopeKind,
			ScopeTeamID:       s.ScopeTeamID,
			ExpiresAt:         formatOptionalMillis(s.ExpiresAt),
		})
	}
	return out
}

func toOrgCeilingDenyDataList(in []api.ExplainOrgCeilingDeny) []ExplainOrgCeilingDenyData {
	out := make([]ExplainOrgCeilingDenyData, 0, len(in))
	for _, d := range in {
		out = append(out, ExplainOrgCeilingDenyData{
			TeamID:     d.TeamID,
			TeamName:   d.TeamName,
			Pattern:    d.Pattern,
			Permission: d.Permission,
		})
	}
	return out
}

func toRBACExplainData(res api.RBACExplainResult) RBACExplainData {
	directRoles := make([]ExplainRoleGrantData, 0, len(res.DirectRoles))
	for _, dr := range res.DirectRoles {
		directRoles = append(directRoles, ExplainRoleGrantData{
			RoleID:      dr.RoleID,
			RoleName:    dr.RoleName,
			ScopeKind:   dr.ScopeKind,
			ScopeTeamID: dr.ScopeTeamID,
			ExpiresAt:   formatOptionalMillis(dr.ExpiresAt),
			Note:        dr.Note,
		})
	}
	teamRoles := make([]ExplainTeamRoleGrantData, 0, len(res.InheritedTeamRoles))
	for _, tr := range res.InheritedTeamRoles {
		teamRoles = append(teamRoles, ExplainTeamRoleGrantData{
			BindingID:         tr.BindingID,
			TeamID:            tr.TeamID,
			TeamName:          tr.TeamName,
			ViaDirectTeamID:   tr.ViaDirectTeamID,
			ViaDirectTeamName: tr.ViaDirectTeamName,
			Inherited:         tr.Inherited,
			MatchedMemberRole: tr.MatchedMemberRole,
			RoleID:            tr.RoleID,
			RoleName:          tr.RoleName,
			ScopeKind:         tr.ScopeKind,
			ScopeTeamID:       tr.ScopeTeamID,
			ExpiresAt:         formatOptionalMillis(tr.ExpiresAt),
			Note:              tr.Note,
		})
	}
	roleChain := make([]ExplainRoleInheritanceData, 0, len(res.InheritedRoleChain))
	for _, rc := range res.InheritedRoleChain {
		roleChain = append(roleChain, ExplainRoleInheritanceData{
			ChildRoleName:  rc.ChildRoleName,
			ParentRoleName: rc.ParentRoleName,
			ParentRoleID:   rc.ParentRoleID,
		})
	}
	effRoleNames := res.EffectiveRoleNames
	if effRoleNames == nil {
		effRoleNames = []string{}
	}
	effPerms := make([]ExplainEffectivePermissionData, 0, len(res.EffectivePermissions))
	for _, ep := range res.EffectivePermissions {
		effPerms = append(effPerms, ExplainEffectivePermissionData{
			Code:    ep.Code,
			Sources: toPermissionSourceDataList(ep.Sources),
		})
	}
	expired := make([]ExplainExpiredGrantData, 0, len(res.ExpiredGrants))
	for _, eg := range res.ExpiredGrants {
		expired = append(expired, ExplainExpiredGrantData{
			SourceKind: eg.SourceKind,
			RoleName:   eg.RoleName,
			TeamID:     eg.TeamID,
			TeamName:   eg.TeamName,
			BindingID:  eg.BindingID,
			ExpiresAt:  formatMillis(eg.ExpiresAt),
		})
	}
	sods := make([]ExplainSoDConflictData, 0, len(res.SoDConflicts))
	for _, sc := range res.SoDConflicts {
		sods = append(sods, ExplainSoDConflictData{
			RoleA: sc.RoleA,
			RoleB: sc.RoleB,
			Rule:  sc.Rule,
		})
	}
	return RBACExplainData{
		AccountID:            res.AccountID,
		UID:                  res.UID,
		Email:                res.Email,
		IsSuperAdmin:         res.IsSuperAdmin,
		TargetPermission:     res.TargetPermission,
		TargetAllowed:        res.TargetAllowed,
		TargetSources:        toPermissionSourceDataList(res.TargetSources),
		TargetDeniedBy:       toOrgCeilingDenyDataList(res.TargetDeniedBy),
		DirectRoles:          directRoles,
		InheritedTeamRoles:   teamRoles,
		InheritedRoleChain:   roleChain,
		EffectiveRoleNames:   effRoleNames,
		EffectivePermissions: effPerms,
		DeniedByOrgCeiling:   toOrgCeilingDenyDataList(res.DeniedByOrgCeiling),
		ExpiredGrants:        expired,
		SoDConflicts:         sods,
	}
}
