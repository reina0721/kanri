package store_test

import (
	"context"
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
