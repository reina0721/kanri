package store

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type emptyACLEval struct{}

func (emptyACLEval) Evaluate(context.Context, ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: []string{"browse", "manage_acl"}}, nil
}
func (emptyACLEval) EvaluateBatch(context.Context, string, string, bool, []ACLNodeTarget) (map[string]ACLDecision, error) {
	return map[string]ACLDecision{}, nil
}
func (emptyACLEval) AccessibleSpaceIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}
func (emptyACLEval) SpaceACLEpoch(context.Context, string) (int64, error) { return 1, nil }

type recordingDeptLifecycle struct {
	ownerCalls int
	deptCalls  []struct {
		spaceID, ownerTeamID, memberPreset string
	}
}

func (r *recordingDeptLifecycle) InitSpaceOwner(context.Context, string, string, int64) error {
	r.ownerCalls++
	return nil
}
func (r *recordingDeptLifecycle) InitDepartmentSpaceRules(_ context.Context, spaceID, ownerTeamID, memberPreset, _ string, _ int64) error {
	r.deptCalls = append(r.deptCalls, struct{ spaceID, ownerTeamID, memberPreset string }{spaceID, ownerTeamID, memberPreset})
	return nil
}
func (r *recordingDeptLifecycle) SyncNodeAncestors(context.Context, string, map[string][]string, int64) error {
	return nil
}
func (r *recordingDeptLifecycle) PurgeNodeRules(context.Context, string, []string, int64) error {
	return nil
}
func (r *recordingDeptLifecycle) PurgeSpaceRules(context.Context, string) error { return nil }

type orgTeamsStub struct {
	managed map[string][]string
}

func (o orgTeamsStub) BatchTeamSummaries(context.Context, []string) (map[string]TeamSummary, error) {
	return map[string]TeamSummary{}, nil
}
func (o orgTeamsStub) ResolveAccountOrgContext(_ context.Context, accountID string) (AccountOrgContext, error) {
	return AccountOrgContext{ManagedTeamIDs: o.managed[accountID]}, nil
}

func TestListSpacesIncludesImplicitManagedDepartmentSpacesAndSeedsDeptACL(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	if err := Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	lc := &recordingDeptLifecycle{}
	st := New(router, nil, nil, emptyACLEval{}, lc, nil, nil)
	st.SetExtensions(Extensions{
		Teams: orgTeamsStub{
			managed: map[string][]string{
				"acc-allen": {"t-audit"},
			},
		},
	})

	// Create 2 spaces: one owned by t-audit, one owned by t-biz-1.
	spAudit, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:                  "audit-space",
		Name:                  "监督部空间",
		OwnerTeamID:           "t-audit",
		OwnerTeamMemberPreset: "editor",
		BypassUserQuota:       true,
		Actor:                 api.Actor{AccountID: "acc-sa", SuperAdmin: true},
		Now:                   1000,
	})
	if err != nil {
		t.Fatalf("create audit space: %v", err)
	}
	if _, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:            "biz-1-space",
		Name:            "业务1部空间",
		OwnerTeamID:     "t-biz-1",
		BypassUserQuota: true,
		Actor:           api.Actor{AccountID: "acc-sa", SuperAdmin: true},
		Now:             1001,
	}); err != nil {
		t.Fatalf("create biz space: %v", err)
	}

	// Verify InitDepartmentSpaceRules was called for both department-owned spaces.
	if len(lc.deptCalls) != 2 || lc.deptCalls[0].ownerTeamID != "t-audit" || lc.deptCalls[0].memberPreset != "editor" {
		t.Fatalf("unexpected InitDepartmentSpaceRules calls: %+v", lc.deptCalls)
	}

	// Even though AccessibleSpaceIDs returns empty, Allen (owner of t-audit) MUST see audit-space and NOT biz-1-space!
	list, total, err := st.ListSpaces(ctx, api.Actor{AccountID: "acc-allen", SuperAdmin: false}, false, 1, 20)
	if err != nil {
		t.Fatalf("ListSpaces: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].SpaceID != spAudit.SpaceID {
		t.Fatalf("expected Allen to see only audit-space via implicit owner team visibility, got total=%d list=%+v", total, list)
	}
	// Regular member with no managed teams and no ACL rules sees 0 spaces.
	emptyList, emptyTotal, err := st.ListSpaces(ctx, api.Actor{AccountID: "acc-other", SuperAdmin: false}, false, 1, 20)
	if err != nil || emptyTotal != 0 || len(emptyList) != 0 {
		t.Fatalf("expected 0 spaces for unrelated user, got total=%d list=%v err=%v", emptyTotal, emptyList, err)
	}
	// ListTree on root MUST also succeed (no 404) for Allen via unified implicit stewardship!
	if _, _, err := st.ListTree(ctx, spAudit.SpaceID, "", "", api.Actor{AccountID: "acc-allen", SuperAdmin: false}, 1, 20); err != nil {
		t.Fatalf("expected ListTree root to succeed via implicit stewardship, got err=%v", err)
	}
	_ = slices.Contains([]string{}, "")
}

type govTestACL struct {
	summaries map[string]SpaceGovernanceSummary
	initCalls []SpaceGovernanceInitInput
	syncCalls []struct {
		spaceID, mode string
		oldIDs, newIDs []string
	}
}

func (g *govTestACL) Evaluate(context.Context, ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: []string{"browse", "manage_acl"}}, nil
}
func (g *govTestACL) EvaluateBatch(context.Context, string, string, bool, []ACLNodeTarget) (map[string]ACLDecision, error) {
	return map[string]ACLDecision{}, nil
}
func (g *govTestACL) AccessibleSpaceIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}
func (g *govTestACL) SpaceACLEpoch(context.Context, string) (int64, error) { return 1, nil }
func (g *govTestACL) BatchSpaceGovernanceSummary(_ context.Context, ids []string) (map[string]SpaceGovernanceSummary, error) {
	out := make(map[string]SpaceGovernanceSummary, len(ids))
	for _, id := range ids {
		if v, ok := g.summaries[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}
func (g *govTestACL) InitSpaceOwner(context.Context, string, string, int64) error { return nil }
func (g *govTestACL) InitSpaceGovernanceRules(_ context.Context, in SpaceGovernanceInitInput) error {
	g.initCalls = append(g.initCalls, in)
	return nil
}
func (g *govTestACL) SyncSpaceStewardRules(_ context.Context, spaceID string, oldIDs, newIDs []string, _, mode, _ string, _ int64) error {
	g.syncCalls = append(g.syncCalls, struct {
		spaceID, mode  string
		oldIDs, newIDs []string
	}{spaceID, mode, oldIDs, newIDs})
	return nil
}
func (g *govTestACL) SyncNodeAncestors(context.Context, string, map[string][]string, int64) error { return nil }
func (g *govTestACL) PurgeNodeRules(context.Context, string, []string, int64) error               { return nil }
func (g *govTestACL) PurgeSpaceRules(context.Context, string) error                               { return nil }

type govTestTeams struct {
	teams       map[string]TeamSummary
	ownerCounts map[string]int64
}

func (t govTestTeams) BatchTeamSummaries(_ context.Context, ids []string) (map[string]TeamSummary, error) {
	out := make(map[string]TeamSummary, len(ids))
	for _, id := range ids {
		if v, ok := t.teams[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}
func (t govTestTeams) BatchTeamOwnerCounts(_ context.Context, ids []string) (map[string]int64, error) {
	out := make(map[string]int64, len(ids))
	for _, id := range ids {
		out[id] = t.ownerCounts[id]
	}
	return out, nil
}
func (t govTestTeams) ValidateTeamsExist(_ context.Context, ids []string) ([]string, error) {
	for _, id := range ids {
		if _, ok := t.teams[id]; !ok {
			return nil, api.ErrNotFound
		}
	}
	return ids, nil
}

type govTestAccounts struct {
	statuses map[string]shareAccountStatus
}

func (a govTestAccounts) BatchStatusByAccountIDs(_ context.Context, ids []string) (map[string]shareAccountStatus, error) {
	out := make(map[string]shareAccountStatus, len(ids))
	for _, id := range ids {
		if v, ok := a.statuses[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func TestCoGovernedPublicCreationHealthTeamCleanupAndScopedTransfer(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	if err := Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	acl := &govTestACL{summaries: map[string]SpaceGovernanceSummary{}}
	teams := govTestTeams{
		teams: map[string]TeamSummary{
			"t-hq":    {TeamID: "t-hq", Name: "HQ"},
			"t-audit": {TeamID: "t-audit", Name: "监督部", ParentTeamID: "t-hq", AncestorTeamIDs: []string{"t-hq"}},
			"t-plan":  {TeamID: "t-plan", Name: "策划部", ParentTeamID: "t-hq", AncestorTeamIDs: []string{"t-hq"}},
			"t-biz":   {TeamID: "t-biz", Name: "业务部", ParentTeamID: "t-hq", AncestorTeamIDs: []string{"t-hq"}},
		},
		ownerCounts: map[string]int64{
			"t-hq":    1,
			"t-audit": 1,
			"t-plan":  0,
			"t-biz":   1,
		},
	}
	accs := govTestAccounts{
		statuses: map[string]shareAccountStatus{
			"u-sa":     {AccountID: "u-sa", LifecycleState: "active", RestrictionState: "active"},
			"u-rin":    {AccountID: "u-rin", LifecycleState: "active", RestrictionState: "banned"},
			"u-bob":    {AccountID: "u-bob", LifecycleState: "active", RestrictionState: "active"},
			"u-banned": {AccountID: "u-banned", LifecycleState: "active", RestrictionState: "banned"},
		},
	}
	st := New(router, nil, nil, acl, acl, nil, nil)
	st.SetExtensions(Extensions{
		Teams:         teams,
		ShareAccounts: accs,
	})

	// 1. Reject non-existent team ID on CreateSpace.
	if _, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:            "bad-team",
		Name:            "Bad Team",
		OwnerTeamID:     "t-nonexistent",
		BypassUserQuota: true,
		Actor:           api.Actor{AccountID: "u-sa", SuperAdmin: true},
		Now:             1000,
	}); err != api.ErrInvalidTeam {
		t.Fatalf("expected ErrInvalidTeam, got %v", err)
	}

	// 2. Create cross-department co-governed public space (t-audit + t-plan, open to all_users viewer + t-biz reader).
	spJoint, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:               "joint-public",
		Name:               "监督策划公开库",
		OwnerTeamID:        "t-audit",
		CoOwnerTeamIDs:     []string{"t-plan"},
		PublicAccessPreset: "viewer",
		SharedTeamGrants:   []api.InitialTeamGrant{{TeamID: "t-biz", PresetKey: "reader"}},
		BypassUserQuota:    true,
		Actor:              api.Actor{AccountID: "u-sa", SuperAdmin: true},
		Now:                1001,
	})
	if err != nil {
		t.Fatalf("create joint space: %v", err)
	}
	if len(acl.initCalls) != 1 || acl.initCalls[0].PublicAccessPreset != "viewer" || len(acl.initCalls[0].StewardTeamIDs) != 2 {
		t.Fatalf("unexpected InitSpaceGovernanceRules calls: %+v", acl.initCalls)
	}

	// 3. Create independent space owned by banned u-rin with ONLY all_users viewer -> must be classified as orphan!
	spOrphan, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:            "tech-orphan",
		Name:            "技术部无主库",
		BypassUserQuota: true,
		Actor:           api.Actor{AccountID: "u-rin", SuperAdmin: true},
		Now:             1002,
	})
	if err != nil {
		t.Fatalf("create orphan space: %v", err)
	}
	acl.summaries[spJoint.SpaceID] = SpaceGovernanceSummary{
		ManagerTeamIDs:       []string{"t-audit", "t-plan"},
		TeamRuleTeamIDs:      []string{"t-audit", "t-plan", "t-biz"},
		AllUsersPreset:       "viewer",
		AllUsersCapabilities: []string{"browse", "preview"},
		RuleCount:            4,
	}
	acl.summaries[spOrphan.SpaceID] = SpaceGovernanceSummary{
		AllUsersPreset:       "viewer",
		AllUsersCapabilities: []string{"browse", "preview"},
		RuleCount:            1,
	}

	// 4. AdminSpaceGovernanceSummary & AdminListSpacesByFilter health=orphan accurately detect spOrphan!
	stats, err := st.AdminSpaceGovernanceSummary(ctx)
	if err != nil {
		t.Fatalf("AdminSpaceGovernanceSummary: %v", err)
	}
	if stats.OrphanCount != 1 || stats.CoGoverned != 1 || stats.Independent != 1 || stats.PublicOpen != 2 {
		t.Fatalf("unexpected governance stats: %+v", stats)
	}
	orphans, total, err := st.AdminListSpacesByFilter(ctx, api.AdminSpaceFilter{Health: "orphan"}, 1, 20)
	if err != nil || total != 1 || len(orphans) != 1 || orphans[0].SpaceID != spOrphan.SpaceID {
		t.Fatalf("expected 1 orphan space, got total=%d items=%+v err=%v", total, orphans, err)
	}

	// 5. Reject TransferSpaceOwnership to banned account; accept active account.
	if _, _, err := st.TransferSpaceOwnership(ctx, spOrphan.SpaceID, "u-banned", "none", "u-sa", 2000); err != api.ErrTargetAccountInactive {
		t.Fatalf("expected ErrTargetAccountInactive for banned target, got %v", err)
	}

	// 6. Scoped transfer ("independent_only") skips department spaces and transfers only independent spaces.
	spDeptRin, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:            "rin-dept",
		Name:            "部门空间",
		OwnerTeamID:     "t-audit",
		BypassUserQuota: true,
		Actor:           api.Actor{AccountID: "u-rin", SuperAdmin: true},
		Now:             1003,
	})
	if err != nil {
		t.Fatalf("create dept space: %v", err)
	}
	trSp, _, trIDs, err := st.TransferAccountOwnedAssetsWithScope(ctx, "u-rin", "u-bob", "none", "independent_only", false, "u-sa", 2001)
	if err != nil || trSp != 1 || !slices.Equal(trIDs, []string{spOrphan.SpaceID}) {
		t.Fatalf("expected only spOrphan transferred under independent_only, got count=%d ids=%v err=%v", trSp, trIDs, err)
	}
	// Verify department space ownerAccountId remained u-rin (untouched).
	deptDoc, err := st.loadActiveSpace(ctx, spDeptRin.SpaceID)
	if err != nil || deptDoc.OwnerAccountID != "u-rin" {
		t.Fatalf("expected dept space ownerAccountId preserved, got %q err=%v", deptDoc.OwnerAccountID, err)
	}

	// 7. HandleTeamDeleted escalates ownerTeamId to parentTeamId ("t-hq") and removes deleted team from coOwnerTeamIds.
	if err := HandleTeamDeleted(ctx, router.For(OwnerID), nil, "t-audit", "t-hq", 3000); err != nil {
		t.Fatalf("HandleTeamDeleted t-audit: %v", err)
	}
	if err := HandleTeamDeleted(ctx, router.For(OwnerID), nil, "t-plan", "t-hq", 3001); err != nil {
		t.Fatalf("HandleTeamDeleted t-plan: %v", err)
	}
	st.PurgeCaches()
	jointAfter, err := st.loadActiveSpace(ctx, spJoint.SpaceID)
	if err != nil {
		t.Fatalf("reload spJoint: %v", err)
	}
	if jointAfter.OwnerTeamID != "t-hq" || len(jointAfter.CoOwnerTeamIDs) != 0 {
		t.Fatalf("expected spJoint escalated to t-hq with empty coOwnerTeamIds, got owner=%q co=%v", jointAfter.OwnerTeamID, jointAfter.CoOwnerTeamIDs)
	}
}
