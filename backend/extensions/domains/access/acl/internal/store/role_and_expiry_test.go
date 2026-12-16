package store_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/store"
)

type stubThreePlaneRoles struct {
	roles map[string][]string
	epoch int64
}

func (s stubThreePlaneRoles) RoleNamesByAccount(_ context.Context, accountID string) ([]string, error) {
	return s.roles[accountID], nil
}
func (s stubThreePlaneRoles) EffectiveRolesCached(_ context.Context, accountID string) ([]string, error) {
	return s.roles[accountID], nil
}
func (s stubThreePlaneRoles) RoleAssignmentEpoch(_ context.Context) (int64, error) {
	return s.epoch, nil
}

type stubThreePlaneTeams struct {
	ctxByAcc map[string]store.AccountOrgContext
	owners   map[string][]store.TeamOwnerRef
}

func (s stubThreePlaneTeams) ResolveAccountTeams(_ context.Context, accountID string) ([]string, []string, error) {
	c := s.ctxByAcc[accountID]
	return nil, c.EffectiveTeamIDs, nil
}
func (s stubThreePlaneTeams) BatchTeamSummaries(_ context.Context, _ []string) (map[string]store.TeamSummary, error) {
	return map[string]store.TeamSummary{}, nil
}
func (s stubThreePlaneTeams) MembershipEpoch(_ context.Context) (int64, error) { return 7, nil }
func (s stubThreePlaneTeams) ResolveAccountOrgContext(_ context.Context, accountID string) (store.AccountOrgContext, error) {
	return s.ctxByAcc[accountID], nil
}
func (s stubThreePlaneTeams) ResolveTeamOwners(_ context.Context, teamID string, _ bool) ([]store.TeamOwnerRef, error) {
	return s.owners[teamID], nil
}

type stubSpaceMetaLookup struct {
	meta map[string]store.SpaceMeta
}

func (s stubSpaceMetaLookup) LookupSpaceMeta(_ context.Context, spaceID string) (store.SpaceMeta, error) {
	m, ok := s.meta[spaceID]
	if !ok {
		return store.SpaceMeta{Exists: false}, nil
	}
	return m, nil
}

func TestRoleLifecycleExpiryAndThreePlaneEvaluation(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatalf("prepare descriptor: %v", err)
	}

	roles := stubThreePlaneRoles{
		roles: map[string][]string{"u-auditor": {"compliance_auditor"}},
		epoch: 11,
	}
	teams := stubThreePlaneTeams{
		ctxByAcc: map[string]store.AccountOrgContext{
			"u-auditor": {
				OrgCeilings: []store.OrgCeilingEntry{
					{TeamID: "t-ext", TeamName: "External Audit", DeniedPermissions: []string{"acl:download"}},
				},
			},
			"u-vp": {},
		},
		owners: map[string][]store.TeamOwnerRef{
			"t-eng": {{TeamID: "t-hq", TeamName: "HQ", LeadAccountID: "u-vp", OwnerAccountIDs: []string{"u-vp"}}},
		},
	}
	spaceLookup := stubSpaceMetaLookup{
		meta: map[string]store.SpaceMeta{
			"sp-1": {Exists: true, SpaceID: "sp-1", Name: "Eng Space", OwnerAccountID: "u-owner", OwnerTeamID: "t-eng"},
		},
	}

	st, err := store.NewFull(router.For(store.OwnerID), teams, roles, nil, spaceLookup, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	past := int64(500)
	_, err = st.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID:           "sp-1",
			TargetKind:        api.TargetSpace,
			TargetID:          "sp-1",
			PrincipalKind:     api.PrincipalRole,
			PrincipalID:       "compliance_auditor",
			Effect:            api.EffectAllow,
			Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapDownload},
			InheritToChildren: true,
			ActorID:           "u-owner",
			Now:               1000,
		},
		{
			SpaceID:           "sp-1",
			TargetKind:        api.TargetSpace,
			TargetID:          "sp-1",
			PrincipalKind:     api.PrincipalUser,
			PrincipalID:       "u-temp",
			Effect:            api.EffectAllow,
			Capabilities:      []string{api.CapBrowse},
			InheritToChildren: true,
			ExpiresAt:         &past,
			ActorID:           "u-owner",
			Now:               1000,
		},
	})
	if err != nil {
		t.Fatalf("create rules: %v", err)
	}

	// 1. Role principal + Org SCP Ceiling strips download
	exp, err := st.Explain(ctx, api.EvaluateInput{SpaceID: "sp-1", AccountID: "u-auditor"})
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if !slices.Contains(exp.Effective, api.CapPreview) || slices.Contains(exp.Effective, api.CapDownload) {
		t.Fatalf("expected preview without download due to ceiling, got %+v", exp)
	}
	if len(exp.BlockedByOrgCeilings) != 1 || exp.BlockedByOrgCeilings[0].TeamID != "t-ext" {
		t.Fatalf("expected org ceiling trace, got %+v", exp.BlockedByOrgCeilings)
	}

	// 2. Ancestor department owner gets implicit manage_acl on department-owned space
	expVP, err := st.Explain(ctx, api.EvaluateInput{SpaceID: "sp-1", AccountID: "u-vp"})
	if err != nil {
		t.Fatalf("explain vp: %v", err)
	}
	if !expVP.OwnerTeamImplicitManage || !slices.Contains(expVP.Effective, api.CapManageACL) {
		t.Fatalf("expected VP implicit manage on department space, got %+v", expVP)
	}

	// 3. Role rename rewrites ACL rules & Role delete purges them
	renamed, err := st.RenameRoleInRules(ctx, "compliance_auditor", "legal_auditor", 2000)
	if err != nil || renamed != 1 {
		t.Fatalf("expected 1 renamed rule, got %d err=%v", renamed, err)
	}
	cnt, err := st.CountRulesForRole(ctx, "legal_auditor")
	if err != nil || cnt != 1 {
		t.Fatalf("expected 1 rule for legal_auditor, got %d err=%v", cnt, err)
	}
	purged, err := st.PurgeRulesForRole(ctx, "legal_auditor", 3000)
	if err != nil || purged != 1 {
		t.Fatalf("expected 1 purged rule, got %d err=%v", purged, err)
	}

	// 4. Expired rule sweeper removes past rule
	swept, err := st.PurgeExpiredRules(ctx, 1000)
	if err != nil || swept != 1 {
		t.Fatalf("expected 1 swept expired rule, got %d err=%v", swept, err)
	}
}

type stubRuntimeCfg struct {
	raw map[string]json.RawMessage
}

func (s *stubRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := s.raw[ns]
	return []byte(v), 1, ok, nil
}

func TestSubteamRoleInheritanceViewerPresetAndDeptAutoProvision(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatalf("prepare descriptor: %v", err)
	}

	teams := stubThreePlaneTeams{
		ctxByAcc: map[string]store.AccountOrgContext{
			"u-allen": {
				DirectTeams: []store.TeamMembershipEntry{
					{TeamID: "t-audit", TeamName: "Audit", Role: "owner", AncestorTeamIDs: []string{"t-func", "t-root"}},
					{TeamID: "t-tech", TeamName: "Tech", Role: "member", AncestorTeamIDs: []string{"t-func", "t-root"}},
				},
				EffectiveTeamIDs: []string{"t-audit", "t-tech", "t-func", "t-root"},
			},
			"u-sales": {
				DirectTeams: []store.TeamMembershipEntry{
					{TeamID: "t-biz-1", TeamName: "Biz-1", Role: "member", AncestorTeamIDs: []string{"t-biz", "t-root"}},
				},
				EffectiveTeamIDs: []string{"t-biz-1", "t-biz", "t-root"},
			},
		},
	}
	rcfg := &stubRuntimeCfg{raw: map[string]json.RawMessage{}}

	st, err := store.NewFull(router.For(store.OwnerID), teams, nil, rcfg, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	// Simulate "公司管理制度" (sp-policy):
	// Rule 1: t-func (includeSubteams=true, owner_only) -> manager (all 12 caps)
	// Rule 2: all_users -> viewer (pure Allow: browse + preview, NO deny download!)
	includeSub := true
	_, err = st.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID:           "sp-policy",
			TargetKind:        api.TargetSpace,
			TargetID:          "sp-policy",
			PrincipalKind:     api.PrincipalTeam,
			PrincipalID:       "t-func",
			IncludeSubteams:   &includeSub,
			TeamRoleScope:     api.TeamRoleScopeOwnerOnly,
			Effect:            api.EffectAllow,
			Capabilities:      api.AllCapabilities(),
			PresetKey:         "manager",
			InheritToChildren: true,
			ActorID:           "u-sa",
			Now:               1000,
		},
		{
			SpaceID:           "sp-policy",
			TargetKind:        api.TargetSpace,
			TargetID:          "sp-policy",
			PrincipalKind:     api.PrincipalAllUsers,
			Effect:            api.EffectAllow,
			Capabilities:      []string{api.CapBrowse, api.CapPreview},
			PresetKey:         "viewer",
			InheritToChildren: true,
			ActorID:           "u-sa",
			Now:               1000,
		},
	})
	if err != nil {
		t.Fatalf("create policy rules: %v", err)
	}

	// 1. Default preserve_member_role: Allen (owner of child t-audit) matches t-func owner_only AND keeps download!
	decAllen, err := st.Evaluate(ctx, api.EvaluateInput{SpaceID: "sp-policy", AccountID: "u-allen"})
	if err != nil {
		t.Fatalf("eval allen: %v", err)
	}
	if !slices.Contains(decAllen.Capabilities, api.CapManageACL) || !slices.Contains(decAllen.Capabilities, api.CapDownload) {
		t.Fatalf("expected Allen to get full manager + download, got %v", decAllen.Capabilities)
	}

	// 2. Regular sales member gets ONLY browse + preview (zero write/download/delete).
	decSales, err := st.Evaluate(ctx, api.EvaluateInput{SpaceID: "sp-policy", AccountID: "u-sales"})
	if err != nil {
		t.Fatalf("eval sales: %v", err)
	}
	if !slices.Equal(decSales.Capabilities, []string{api.CapBrowse, api.CapPreview}) {
		t.Fatalf("expected sales to get only [browse preview], got %v", decSales.Capabilities)
	}

	// 3. Hot-toggle subteamRoleInheritanceMode to flatten_to_member: Allen no longer matches t-func owner_only.
	rcfg.raw["access.acl"] = json.RawMessage(`{"subteamRoleInheritanceMode":"flatten_to_member"}`)
	decAllenFlat, err := st.Evaluate(ctx, api.EvaluateInput{SpaceID: "sp-policy", AccountID: "u-allen"})
	if err != nil {
		t.Fatalf("eval allen flattened: %v", err)
	}
	if slices.Contains(decAllenFlat.Capabilities, api.CapManageACL) {
		t.Fatalf("expected Allen NOT to match parent owner_only under flatten_to_member, got %v", decAllenFlat.Capabilities)
	}

	// 4. Restore default and test includeSubteams=false does NOT match subteam owner.
	delete(rcfg.raw, "access.acl")
	directOnly := false
	_, err = st.CreateRules(ctx, []api.CreateRuleInput{{
		SpaceID:           "sp-direct",
		TargetKind:        api.TargetSpace,
		TargetID:          "sp-direct",
		PrincipalKind:     api.PrincipalTeam,
		PrincipalID:       "t-func",
		IncludeSubteams:   &directOnly,
		TeamRoleScope:     api.TeamRoleScopeOwnerOnly,
		Effect:            api.EffectAllow,
		Capabilities:      api.AllCapabilities(),
		InheritToChildren: true,
		ActorID:           "u-sa",
		Now:               1000,
	}})
	if err != nil {
		t.Fatalf("create direct rule: %v", err)
	}
	decDirect, err := st.Evaluate(ctx, api.EvaluateInput{SpaceID: "sp-direct", AccountID: "u-allen"})
	if err != nil {
		t.Fatalf("eval direct: %v", err)
	}
	if len(decDirect.Capabilities) != 0 {
		t.Fatalf("expected includeSubteams=false NOT to match subteam owner, got %v", decDirect.Capabilities)
	}

	// 5. InitDepartmentSpaceRules seeds owner(manager) + member(editor) and respects "none" skip.
	if err := st.InitDepartmentSpaceRules(ctx, "sp-tech", "t-tech", "", "u-sa", 2000); err != nil {
		t.Fatalf("InitDepartmentSpaceRules: %v", err)
	}
	rules, _, err := st.ListTargetRules(ctx, "sp-tech", api.TargetSpace, "sp-tech")
	if err != nil || len(rules) != 2 {
		t.Fatalf("expected 2 auto-provisioned rules on sp-tech, got %d err=%v", len(rules), err)
	}
	// Allen (member of t-tech) gets editor capabilities (browse/edit, no delete/manage_acl).
	decAllenTech, err := st.Evaluate(ctx, api.EvaluateInput{SpaceID: "sp-tech", AccountID: "u-allen"})
	if err != nil {
		t.Fatalf("eval allen on sp-tech: %v", err)
	}
	if !slices.Contains(decAllenTech.Capabilities, api.CapEdit) || slices.Contains(decAllenTech.Capabilities, api.CapManageACL) {
		t.Fatalf("expected Allen member of t-tech to get editor without manage_acl, got %v", decAllenTech.Capabilities)
	}

	// Explicit "none" skips only the regular member rule while preserving department-owner governance.
	if err := st.InitDepartmentSpaceRules(ctx, "sp-skip", "t-tech", "none", "u-sa", 2000); err != nil {
		t.Fatalf("InitDepartmentSpaceRules none: %v", err)
	}
	skipRules, _, err := st.ListTargetRules(ctx, "sp-skip", api.TargetSpace, "sp-skip")
	if err != nil || len(skipRules) != 1 || skipRules[0].TeamRoleScope != api.TeamRoleScopeOwnerOnly {
		t.Fatalf("expected only 1 owner_only rule when member preset=none, got %+v err=%v", skipRules, err)
	}
}

func TestSpaceGovernanceInitSyncSummaryAndOrphanReport(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	rcfg := &stubRuntimeCfg{raw: map[string]json.RawMessage{}}
	st, err := store.NewFull(router.For(store.OwnerID), nil, nil, rcfg, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Atomic cross-department co-governed space + public viewer + extra shared team grant.
	if err := st.InitSpaceGovernanceRules(ctx, store.SpaceGovernanceInitInput{
		SpaceID:            "sp-joint",
		StewardTeamIDs:     []string{"t-audit", "t-plan"},
		MemberPreset:       "editor",
		PublicAccessPreset: "viewer",
		SharedTeamGrants: []store.InitialTeamGrant{
			{TeamID: "t-biz", PresetKey: "reader"},
		},
		ActorAccountID: "u-sa",
		Now:            1000,
	}); err != nil {
		t.Fatalf("InitSpaceGovernanceRules: %v", err)
	}
	sums, err := st.BatchSpaceGovernanceSummary(ctx, []string{"sp-joint"})
	if err != nil {
		t.Fatalf("BatchSpaceGovernanceSummary: %v", err)
	}
	sum := sums["sp-joint"]
	if sum.AllUsersPreset != "viewer" || !slices.Contains(sum.AllUsersCapabilities, api.CapBrowse) {
		t.Fatalf("expected all_users viewer summary, got %+v", sum)
	}
	if len(sum.ManagerTeamIDs) != 2 || !slices.Contains(sum.ManagerTeamIDs, "t-audit") || !slices.Contains(sum.ManagerTeamIDs, "t-plan") {
		t.Fatalf("expected both steward teams as managers, got %+v", sum.ManagerTeamIDs)
	}
	if !slices.Contains(sum.TeamRuleTeamIDs, "t-biz") {
		t.Fatalf("expected collaborator t-biz in TeamRuleTeamIDs, got %+v", sum.TeamRuleTeamIDs)
	}

	// 2. SyncSpaceStewardRules replace_old removes t-plan and seeds t-mkt.
	if err := st.SyncSpaceStewardRules(ctx, "sp-joint", []string{"t-audit", "t-plan"}, []string{"t-audit", "t-mkt"}, "editor", "replace_old", "u-sa", 2000); err != nil {
		t.Fatalf("SyncSpaceStewardRules: %v", err)
	}
	sums2, err := st.BatchSpaceGovernanceSummary(ctx, []string{"sp-joint"})
	if err != nil {
		t.Fatalf("BatchSpaceGovernanceSummary after sync: %v", err)
	}
	if slices.Contains(sums2["sp-joint"].ManagerTeamIDs, "t-plan") || !slices.Contains(sums2["sp-joint"].ManagerTeamIDs, "t-mkt") {
		t.Fatalf("expected t-plan replaced by t-mkt, got %+v", sums2["sp-joint"].ManagerTeamIDs)
	}

	// 3. RevokeDirectRulesForAccountWithReport detects newly unmanaged space when sole direct manager leaves.
	if err := st.InitSpaceOwner(ctx, "sp-solo", "u-rin", 3000); err != nil {
		t.Fatalf("InitSpaceOwner: %v", err)
	}
	if err := st.InitSpaceGovernanceRules(ctx, store.SpaceGovernanceInitInput{
		SpaceID:            "sp-solo",
		PublicAccessPreset: "viewer",
		ActorAccountID:     "u-rin",
		Now:                3001,
	}); err != nil {
		t.Fatalf("InitSpaceGovernanceRules solo public: %v", err)
	}
	revoked, unmanaged, err := st.RevokeDirectRulesForAccountWithReport(ctx, "u-rin", 4000)
	if err != nil {
		t.Fatalf("RevokeDirectRulesForAccountWithReport: %v", err)
	}
	if revoked != 1 || !slices.Equal(unmanaged, []string{"sp-solo"}) {
		t.Fatalf("expected revoked=1 unmanaged=[sp-solo], got revoked=%d unmanaged=%v", revoked, unmanaged)
	}
}
