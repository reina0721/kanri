package engine

import (
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

func TestPrincipalNormalizationAndRoleMatching(t *testing.T) {
	if NormalizePrincipalKind("authenticated") != api.PrincipalAllUsers {
		t.Fatalf("expected legacy 'authenticated' to normalize to %q", api.PrincipalAllUsers)
	}
	if !ValidPrincipal("authenticated", "") {
		t.Fatalf("expected legacy 'authenticated' to validate")
	}
	if !ValidPrincipal(api.PrincipalRole, "compliance_auditor") {
		t.Fatalf("expected role principal to validate")
	}

	snap := SpaceSnapshot{
		SpaceID: "sp-1",
		Rules: []api.Rule{
			{
				RuleID:            "r-role",
				SpaceID:           "sp-1",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-1",
				PrincipalKind:     api.PrincipalRole,
				PrincipalID:       "compliance_auditor",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapHistoryView},
				InheritToChildren: true,
			},
			{
				RuleID:            "r-all",
				SpaceID:           "sp-1",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-1",
				PrincipalKind:     "authenticated",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse},
				InheritToChildren: true,
			},
		},
	}

	p := Principals{
		AccountID:            "u-1",
		EffectiveRoles:       map[string]struct{}{"compliance_auditor": {}},
		EnableRolePrincipals: true,
	}
	res := EvaluateNode(snap, p, "", nil, 1000, false)
	if !slices.Contains(res.Effective, api.CapHistoryView) || !slices.Contains(res.Effective, api.CapBrowse) {
		t.Fatalf("expected role + all_users capabilities, got %v", res.Effective)
	}

	p.EnableRolePrincipals = false
	resDisabled := EvaluateNode(snap, p, "", nil, 1000, false)
	if slices.Contains(resDisabled.Effective, api.CapHistoryView) {
		t.Fatalf("expected role rule ignored when EnableRolePrincipals=false, got %v", resDisabled.Effective)
	}
	if !slices.Contains(resDisabled.Effective, api.CapBrowse) {
		t.Fatalf("expected legacy authenticated/all_users rule to still grant browse, got %v", resDisabled.Effective)
	}
}

func TestTeamRoleScopeAndIncludeSubteams(t *testing.T) {
	snap := SpaceSnapshot{
		SpaceID: "sp-dept",
		Rules: []api.Rule{
			{
				RuleID:            "r-hq-direct-only",
				SpaceID:           "sp-dept",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-dept",
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "hq",
				IncludeSubteams:   false,
				TeamRoleScope:     api.TeamRoleScopeAny,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview},
				InheritToChildren: true,
			},
			{
				RuleID:            "r-eng-mgrs",
				SpaceID:           "sp-dept",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-dept",
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "eng",
				IncludeSubteams:   true,
				TeamRoleScope:     api.TeamRoleScopeManagerAndAbove,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapEdit},
				InheritToChildren: true,
			},
			{
				RuleID:            "r-eng-owner-only",
				SpaceID:           "sp-dept",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-dept",
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "eng",
				IncludeSubteams:   false,
				TeamRoleScope:     api.TeamRoleScopeOwnerOnly,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapManageACL},
				InheritToChildren: true,
			},
		},
	}

	// Sub-team member of "eng-backend" (child of "eng" -> "hq")
	subMember := Principals{
		AccountID:          "u-sub",
		DirectTeamRoles:    map[string]string{"eng-backend": "owner"},
		EffectiveTeamRoles: map[string]string{"eng-backend": "owner", "eng": "member", "hq": "member"},
	}
	resSub := EvaluateNode(snap, subMember, "", nil, 1000, false)
	if len(resSub.Effective) != 0 {
		t.Fatalf("sub-team owner must NOT match hq(includeSubteams=false) or eng(manager_and_above/owner_only), got %v", resSub.Effective)
	}

	// Direct manager of "eng"
	engMgr := Principals{
		AccountID:          "u-mgr",
		DirectTeamRoles:    map[string]string{"eng": "manager"},
		EffectiveTeamRoles: map[string]string{"eng": "manager", "hq": "member"},
	}
	resMgr := EvaluateNode(snap, engMgr, "", nil, 1000, false)
	if !slices.Contains(resMgr.Effective, api.CapEdit) || slices.Contains(resMgr.Effective, api.CapManageACL) {
		t.Fatalf("eng manager should get edit only (not owner_only manage_acl), got %v", resMgr.Effective)
	}

	// Direct owner of "eng"
	engOwner := Principals{
		AccountID:          "u-owner",
		DirectTeamRoles:    map[string]string{"eng": "owner"},
		EffectiveTeamRoles: map[string]string{"eng": "owner", "hq": "member"},
	}
	resOwner := EvaluateNode(snap, engOwner, "", nil, 1000, false)
	if !slices.Contains(resOwner.Effective, api.CapEdit) || !slices.Contains(resOwner.Effective, api.CapManageACL) {
		t.Fatalf("eng owner should get edit + manage_acl, got %v", resOwner.Effective)
	}
}

func TestOrgSCPCeilingStripsACLCapabilitiesAndOwnerTeamImplicitManage(t *testing.T) {
	snap := SpaceSnapshot{
		SpaceID: "sp-sec",
		Rules: []api.Rule{
			{
				RuleID:            "r-all",
				SpaceID:           "sp-sec",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-sec",
				PrincipalKind:     api.PrincipalAllUsers,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapShare},
				InheritToChildren: true,
			},
		},
	}

	intern := Principals{
		AccountID:         "u-intern",
		EnableOrgCeilings: true,
		OrgCeilings: []OrgCeiling{
			{
				TeamID:            "team-interns",
				TeamName:          "Interns",
				DeniedPermissions: []string{"acl:download", "acl:share"},
			},
		},
	}
	res := EvaluateNode(snap, intern, "", nil, 1000, false)
	if slices.Contains(res.Effective, api.CapDownload) || slices.Contains(res.Effective, api.CapShare) {
		t.Fatalf("expected Org SCP Ceiling to strip download and share, got %v", res.Effective)
	}
	if !slices.Contains(res.Effective, api.CapBrowse) || !slices.Contains(res.Effective, api.CapPreview) {
		t.Fatalf("expected browse and preview to remain, got %v", res.Effective)
	}
	if len(res.BlockedByOrgCeilings) != 2 {
		t.Fatalf("expected 2 ceiling hits recorded in explain, got %+v", res.BlockedByOrgCeilings)
	}

	// SuperAdmin bypasses Org SCP Ceiling and sets SuperAdminOverride
	resSuper := EvaluateNode(snap, intern, "", nil, 1000, true)
	if !resSuper.SuperAdminOverride || !slices.Contains(resSuper.Effective, api.CapDownload) {
		t.Fatalf("expected SuperAdminOverride to grant all caps, got %+v", resSuper)
	}

	// Owner-team implicit governance grants browse, preview, history_view, manage_acl
	deptOwner := Principals{
		AccountID:               "u-dept-owner",
		OwnerTeamImplicitManage: true,
	}
	resDept := EvaluateNode(SpaceSnapshot{SpaceID: "sp-dept"}, deptOwner, "", nil, 1000, false)
	if !resDept.OwnerTeamImplicitManage || !slices.Contains(resDept.Effective, api.CapManageACL) {
		t.Fatalf("expected OwnerTeamImplicitManage to grant manage_acl, got %+v", resDept)
	}
}

func TestMutationGovernanceGuards(t *testing.T) {
	// Delegation superset
	if CheckDelegationSuperset([]string{api.CapBrowse, api.CapManageACL}, api.EffectAllow, []string{api.CapDownload}) {
		t.Fatalf("expected delegation superset violation when granting unheld download")
	}
	if !CheckDelegationSuperset([]string{api.CapBrowse, api.CapManageACL}, api.EffectDeny, []string{api.CapDownload}) {
		t.Fatalf("deny rules should not fail allow superset check")
	}

	// Last space manager anti-lockout
	snap := SpaceSnapshot{
		SpaceID: "sp-1",
		Rules: []api.Rule{
			{RuleID: "r-mgr", SpaceID: "sp-1", TargetKind: api.TargetSpace, TargetID: "sp-1", Effect: api.EffectAllow, Capabilities: []string{api.CapManageACL}},
		},
	}
	if CountOtherActiveSpaceManagers(snap, "r-mgr", 1000) != 0 {
		t.Fatalf("expected 0 other managers")
	}

	// Hierarchy guard
	if !IsHierarchyProtectedTarget("u-sub", "u-owner", map[string]struct{}{"u-boss": {}}, map[string]struct{}{"u-dept-head": {}}, api.PrincipalUser, "u-boss") {
		t.Fatalf("expected reporting manager to be hierarchy-protected")
	}
	if !IsHierarchyProtectedTarget("u-sub", "u-owner", nil, map[string]struct{}{"u-dept-head": {}}, api.PrincipalUser, "u-dept-head") {
		t.Fatalf("expected owning department leader to be hierarchy-protected")
	}
	if IsHierarchyProtectedTarget("u-sub", "u-owner", nil, nil, api.PrincipalUser, "u-peer") {
		t.Fatalf("expected peer not to be hierarchy-protected")
	}
}
