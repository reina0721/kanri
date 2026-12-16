package store

import (
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

func TestReportingLinesCycleDepthTransferAndCleanup(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	ts := &Store{handle: router.For(OwnerID)}

	org, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:                  "corp",
		Name:                  "HQ",
		Kind:                  api.KindOrganization,
		LeadAccountID:         "ceo",
		DeniedRBACPermissions: []string{"admin.secrets.*"},
		MaxDepth:              5,
		ActorID:               "admin",
		Now:                   1000,
	})
	if err != nil {
		t.Fatalf("CreateTeam org: %v", err)
	}
	dept, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:         "rnd",
		Name:         "R&D",
		Kind:         api.KindDepartment,
		ParentTeamID: org.TeamID,
		LeadAccountID: "vp",
		MaxDepth:     5,
		ActorID:      "admin",
		Now:          1001,
	})
	if err != nil {
		t.Fatalf("CreateTeam dept: %v", err)
	}
	sub, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:         "backend",
		Name:         "Backend",
		Kind:         api.KindGroup,
		ParentTeamID: dept.TeamID,
		MaxDepth:     2, // should fail (depth 3 > 2)
		ActorID:      "admin",
		Now:          1002,
	})
	if !errors.Is(err, api.ErrHierarchyDepth) {
		t.Fatalf("expected ErrHierarchyDepth, got %v (team=%+v)", err, sub)
	}
	sub, err = ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:         "backend",
		Name:         "Backend",
		Kind:         api.KindGroup,
		ParentTeamID: dept.TeamID,
		MaxDepth:     5,
		ActorID:      "admin",
		Now:          1003,
	})
	if err != nil {
		t.Fatalf("CreateTeam sub: %v", err)
	}
	_, _ = ts.UpsertMember(ctx, sub.TeamID, "alice", api.RoleMember, "admin", 1004)

	// Reporting chain: ceo <- vp <- lead <- alice
	if _, err := ts.SetReportingLine(ctx, "vp", "ceo", dept.TeamID, "admin", 5, 1010); err != nil {
		t.Fatalf("SetReportingLine vp: %v", err)
	}
	if _, err := ts.SetReportingLine(ctx, "lead", "vp", sub.TeamID, "admin", 5, 1011); err != nil {
		t.Fatalf("SetReportingLine lead: %v", err)
	}
	if _, err := ts.SetReportingLine(ctx, "alice", "lead", sub.TeamID, "admin", 5, 1012); err != nil {
		t.Fatalf("SetReportingLine alice: %v", err)
	}

	// Self-cycle and multi-hop cycle must be rejected.
	if _, err := ts.SetReportingLine(ctx, "alice", "alice", "", "admin", 5, 1013); !errors.Is(err, api.ErrReportingCycle) {
		t.Fatalf("expected self ErrReportingCycle, got %v", err)
	}
	if _, err := ts.SetReportingLine(ctx, "ceo", "alice", "", "admin", 5, 1014); !errors.Is(err, api.ErrReportingCycle) {
		t.Fatalf("expected transitive ErrReportingCycle, got %v", err)
	}
	// Exceeding max reporting depth must be rejected.
	if _, err := ts.SetReportingLine(ctx, "bob", "alice", "", "admin", 4, 1015); !errors.Is(err, api.ErrReportingDepth) {
		t.Fatalf("expected ErrReportingDepth, got %v", err)
	}

	// Supervisor checks and OrgContext resolution.
	isSup, err := ts.IsSupervisorOf(ctx, "ceo", "alice")
	if err != nil || !isSup {
		t.Fatalf("expected ceo to be supervisor of alice, got %v %v", isSup, err)
	}
	orgCtx, err := ts.ResolveAccountOrgContext(ctx, "alice")
	if err != nil {
		t.Fatalf("ResolveAccountOrgContext alice: %v", err)
	}
	if orgCtx.ManagerAccountID != "lead" || !slices.Equal(orgCtx.AncestorManagers, []string{"ceo", "vp", "lead"}) {
		t.Fatalf("unexpected reporting chain: %+v", orgCtx)
	}
	if len(orgCtx.OrgCeilings) != 1 || orgCtx.OrgCeilings[0].TeamID != org.TeamID {
		t.Fatalf("expected inherited HQ org ceiling, got %+v", orgCtx.OrgCeilings)
	}
	// ResolveTeamOwners nearest-first order: sub -> dept -> org.
	owners, err := ts.ResolveTeamOwners(ctx, sub.TeamID, true)
	if err != nil || len(owners) != 3 || owners[1].LeadAccountID != "vp" || owners[2].LeadAccountID != "ceo" {
		t.Fatalf("unexpected ResolveTeamOwners: %+v err=%v", owners, err)
	}

	// Transfer vp's direct reports (lead) to ceo and verify alice's ancestor chain updates.
	moved, err := ts.TransferDirectReports(ctx, "vp", "ceo", "admin", 5, 1020)
	if err != nil || moved != 1 {
		t.Fatalf("TransferDirectReports: moved=%d err=%v", moved, err)
	}
	aliceRL, err := ts.GetReportingLine(ctx, "alice")
	if err != nil || !slices.Equal(aliceRL.AncestorManagerIDs, []string{"ceo", "lead"}) {
		t.Fatalf("expected updated ancestor chain [ceo lead], got %+v err=%v", aliceRL, err)
	}

	// CleanupAccount for lead promotes alice to ceo and removes lead's record.
	if err := ts.CleanupAccount(ctx, "lead", 1030); err != nil {
		t.Fatalf("CleanupAccount lead: %v", err)
	}
	aliceAfter, err := ts.GetReportingLine(ctx, "alice")
	if err != nil || aliceAfter.ManagerAccountID != "ceo" || !slices.Equal(aliceAfter.AncestorManagerIDs, []string{"ceo"}) {
		t.Fatalf("expected alice promoted to ceo on manager cleanup, got %+v err=%v", aliceAfter, err)
	}
}

func TestEnsureExternalMemberDoesNotWipePeers(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	ts := &Store{handle: router.For(OwnerID)}

	tid, err := ts.UpsertExternalTeam(ctx, api.ExternalTeamInput{
		ExternalID: "idp:eng",
		Source:     "oidc",
		Name:       "Engineering",
		Kind:       api.KindGroup,
		ActorID:    "alice",
		Now:        1000,
	})
	if err != nil {
		t.Fatalf("UpsertExternalTeam: %v", err)
	}
	if err := ts.EnsureExternalMember(ctx, tid, "alice", "alice", 1001); err != nil {
		t.Fatalf("EnsureExternalMember alice: %v", err)
	}
	if err := ts.EnsureExternalMember(ctx, tid, "bob", "bob", 1002); err != nil {
		t.Fatalf("EnsureExternalMember bob: %v", err)
	}
	members, total, err := ts.ListMembers(ctx, tid, 1, 20)
	if err != nil || total != 2 || len(members) != 2 {
		t.Fatalf("expected both alice and bob retained after sequential SSO logins, got total=%d members=%+v err=%v", total, members, err)
	}
}

func TestOffboardClearsLeadAndPromotesReportsAndDistinguishesOwnedVsManaged(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	ts := &Store{handle: router.For(OwnerID)}

	org, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug: "hq", Name: "HQ", Kind: api.KindOrganization, LeadAccountID: "ceo", ActorID: "admin", Now: 1000,
	})
	if err != nil {
		t.Fatalf("create hq: %v", err)
	}
	dept, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug: "tech", Name: "Tech", Kind: api.KindDepartment, ParentTeamID: org.TeamID, LeadAccountID: "rin", ActorID: "admin", Now: 1001,
	})
	if err != nil {
		t.Fatalf("create tech: %v", err)
	}
	if _, err := ts.UpsertMember(ctx, dept.TeamID, "mgr1", api.RoleManager, "admin", 1002); err != nil {
		t.Fatalf("add mgr1: %v", err)
	}
	if _, err := ts.UpsertMember(ctx, dept.TeamID, "dev1", api.RoleMember, "admin", 1003); err != nil {
		t.Fatalf("add dev1: %v", err)
	}
	if _, err := ts.SetReportingLine(ctx, "rin", "ceo", dept.TeamID, "admin", 8, 1004); err != nil {
		t.Fatalf("set rl rin: %v", err)
	}
	if _, err := ts.SetReportingLine(ctx, "dev1", "rin", dept.TeamID, "admin", 8, 1005); err != nil {
		t.Fatalf("set rl dev1: %v", err)
	}

	// Verify OwnedTeamIDs excludes manager-only accounts while ManagedTeamIDs includes them.
	mgrOwned, err := ts.ResolveAccountOwnedTeamIDs(ctx, "mgr1")
	if err != nil || len(mgrOwned) != 0 {
		t.Fatalf("expected manager-only account to have 0 owned teams, got %v err=%v", mgrOwned, err)
	}
	rinOwned, err := ts.ResolveAccountOwnedTeamIDs(ctx, "rin")
	if err != nil || !slices.Contains(rinOwned, dept.TeamID) {
		t.Fatalf("expected rin to own tech dept, got %v err=%v", rinOwned, err)
	}
	// ResolveTeamStewards with includeManagers=true includes mgr1, false excludes mgr1.
	ownersOnly, err := ts.ResolveTeamStewards(ctx, dept.TeamID, false, false)
	if err != nil || len(ownersOnly) != 1 || slices.Contains(ownersOnly[0].OwnerAccountIDs, "mgr1") || !slices.Contains(ownersOnly[0].OwnerAccountIDs, "rin") {
		t.Fatalf("unexpected ownersOnly: %+v err=%v", ownersOnly, err)
	}
	mgrsIncluded, err := ts.ResolveTeamStewards(ctx, dept.TeamID, false, true)
	if err != nil || len(mgrsIncluded) != 1 || !slices.Contains(mgrsIncluded[0].OwnerAccountIDs, "mgr1") {
		t.Fatalf("unexpected mgrsIncluded: %+v err=%v", mgrsIncluded, err)
	}
	// rin is sole owner of tech dept.
	soleCnt, err := ts.CountSoleOwnerTeams(ctx, "rin")
	if err != nil || soleCnt != 1 {
		t.Fatalf("expected rin soleOwnerTeamsCount=1, got %d err=%v", soleCnt, err)
	}
	// ListAllTeamSummaries returns both teams.
	allSums, err := ts.ListAllTeamSummaries(ctx)
	if err != nil || len(allSums) != 2 {
		t.Fatalf("expected 2 team summaries, got %+v err=%v", allSums, err)
	}

	// Offboard rin via RemoveAllMembershipsForAccount: clears leadAccountId and promotes dev1 to ceo.
	removed, err := ts.RemoveAllMembershipsForAccount(ctx, "rin", 2000)
	if err != nil || removed != 1 {
		t.Fatalf("RemoveAllMembershipsForAccount: removed=%d err=%v", removed, err)
	}
	deptAfter, err := ts.GetTeam(ctx, dept.TeamID)
	if err != nil || deptAfter.LeadAccountID != "" {
		t.Fatalf("expected tech leadAccountId cleared after offboard, got %q err=%v", deptAfter.LeadAccountID, err)
	}
	devRL, err := ts.GetReportingLine(ctx, "dev1")
	if err != nil || devRL.ManagerAccountID != "ceo" {
		t.Fatalf("expected dev1 promoted to ceo, got %+v err=%v", devRL, err)
	}
	ownersAfter, err := ts.ResolveTeamOwners(ctx, dept.TeamID, true)
	if err != nil || len(ownersAfter) != 2 || len(ownersAfter[0].OwnerAccountIDs) != 0 || !slices.Contains(ownersAfter[1].OwnerAccountIDs, "ceo") {
		t.Fatalf("expected tech to have 0 owners and ancestor hq to have ceo, got %+v err=%v", ownersAfter, err)
	}
}
