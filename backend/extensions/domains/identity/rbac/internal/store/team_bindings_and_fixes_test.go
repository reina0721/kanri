package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type fakeRuntimeCfg struct {
	raw map[string]json.RawMessage
}

func (f fakeRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if f.raw == nil {
		return nil, 0, false, nil
	}
	v, ok := f.raw[ns]
	return []byte(v), 1, ok, nil
}

var _ runtimecfg.Reader = fakeRuntimeCfg{}

type fakeTeams struct {
	mu          sync.Mutex
	summaries   map[string]TeamSummary
	orgContexts map[string]AccountOrgContext
	descendants map[string][]string
	epoch       int64
}

func (f *fakeTeams) ResolveAccountTeams(_ context.Context, accountID string) ([]string, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	oc := f.orgContexts[accountID]
	direct := make([]string, 0, len(oc.DirectTeams))
	for _, dt := range oc.DirectTeams {
		direct = append(direct, dt.TeamID)
	}
	return direct, append([]string(nil), oc.EffectiveTeamIDs...), nil
}

func (f *fakeTeams) BatchTeamSummaries(_ context.Context, teamIDs []string) (map[string]TeamSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]TeamSummary, len(teamIDs))
	for _, id := range teamIDs {
		if s, ok := f.summaries[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func (f *fakeTeams) MembershipEpoch(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.epoch, nil
}

func (f *fakeTeams) ResolveAccountOrgContext(_ context.Context, accountID string) (AccountOrgContext, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orgContexts[accountID], nil
}

func (f *fakeTeams) ResolveDescendantTeamIDs(_ context.Context, rootTeamIDs []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, id := range rootTeamIDs {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
		for _, d := range f.descendants[id] {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out, nil
}

func (f *fakeTeams) ListTeamMemberAccountIDsByRoles(_ context.Context, teamID string, includeDescendants bool, memberRoles []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for accID, oc := range f.orgContexts {
		for _, dt := range oc.DirectTeams {
			matchTeam := dt.TeamID == teamID || (includeDescendants && slices.Contains(dt.AncestorTeamIDs, teamID))
			if !matchTeam {
				continue
			}
			if len(memberRoles) > 0 && !slices.Contains(memberRoles, dt.Role) {
				continue
			}
			if !slices.Contains(out, accID) {
				out = append(out, accID)
			}
		}
	}
	return out, nil
}

func (f *fakeTeams) ListSubordinateAccountIDs(_ context.Context, managerAccountID string, _ bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if oc, ok := f.orgContexts[managerAccountID]; ok {
		return append([]string(nil), oc.SubordinateIDs...), nil
	}
	return nil, nil
}

type subBroker struct {
	mu       sync.Mutex
	handlers map[string][]func(context.Context, []byte)
}

func (b *subBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	hs := append([]func(context.Context, []byte){}, b.handlers[channel]...)
	b.mu.Unlock()
	for _, fn := range hs {
		fn(ctx, payload)
	}
	return nil
}

func (b *subBroker) Subscribe(_ context.Context, channel string, fn func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	if b.handlers == nil {
		b.handlers = make(map[string][]func(context.Context, []byte))
	}
	b.handlers[channel] = append(b.handlers[channel], fn)
	b.mu.Unlock()
	return func() {}, nil
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestUpdateRolePersistenceAndRenameSyncFixes(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	dir := &memDirectory{
		accounts: map[string]AccountSummary{
			"acc-sa":  {AccountID: "acc-sa", UID: 1, Email: "sa@test", Roles: []string{SuperAdminRoleName, "user"}},
			"acc-bob": {AccountID: "acc-bob", UID: 2, Email: "bob@test", Roles: []string{"user"}},
		},
	}
	teams := &fakeTeams{
		summaries: map[string]TeamSummary{
			"team-eng": {TeamID: "team-eng", Name: "Engineering", Kind: "department"},
		},
		orgContexts: map[string]AccountOrgContext{
			"acc-bob": {
				DirectTeams:      []TeamMembershipEntry{{TeamID: "team-eng", TeamName: "Engineering", Role: "member"}},
				EffectiveTeamIDs: []string{"team-eng"},
			},
		},
	}
	if err := Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	now := int64(1_700_000_000_000)
	mgmt := Management{RBAC: &RBAC{Router: router, Handle: router.For(OwnerID), Grants: dir, Accounts: dir, Teams: teams}}

	created, err := mgmt.CreateRole(ctx, api.RoleRecord{
		RoleID: "role-ed-1", Name: "editor_v1", Category: "content", Color: "#112233", Description: "Initial desc", CreatorID: "acc-sa", CreatedAt: now, EditedAt: now,
	})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if err := mgmt.SetUserRoles(ctx, 2, []string{"editor_v1", "user"}, now); err != nil {
		t.Fatalf("SetUserRoles: %v", err)
	}
	if _, err := mgmt.CreateTeamRoleBinding(ctx, api.CreateTeamRoleBindingInput{
		TeamID: "team-eng", RoleIDOrName: created.RoleID, IncludeSubteams: true, ActorAccountID: "acc-sa", ActorIsSuperAdmin: true, Now: now,
	}); err != nil {
		t.Fatalf("CreateTeamRoleBinding: %v", err)
	}

	// Update category, color, description, AND name — verifies Fix #3 (ds-tag) and Fix #4 (rename mirror sync).
	newName := "editor_v2"
	newCat := "governance"
	newCol := "#445566"
	newDesc := "Updated desc"
	updated, err := mgmt.UpdateRole(ctx, api.UpdateRoleInput{
		RoleID: created.RoleID, Name: &newName, Category: &newCat, Color: &newCol, Description: &newDesc, ActorID: "acc-sa", ActorIsSuperAdmin: true, Now: now + 1000,
	})
	if err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	if updated.Name != newName || updated.Category != newCat || updated.Color != newCol || updated.Description != newDesc {
		t.Fatalf("UpdateRole failed to persist ds-tagged fields: %+v", updated)
	}
	bob, _, _ := dir.ByAccountID(ctx, "acc-bob")
	if !slices.Contains(bob.Roles, "editor_v2") || slices.Contains(bob.Roles, "editor_v1") {
		t.Fatalf("expected user_auths.roles mirror synced on rename, got %v", bob.Roles)
	}
	bindings, _, err := mgmt.ListTeamRoleBindings(ctx, api.TeamRoleBindingsQuery{TeamID: "team-eng", RoleID: created.RoleID, Page: 1, PageSize: 10})
	if err != nil || len(bindings) != 1 || bindings[0].RoleName != "editor_v2" {
		t.Fatalf("expected team binding roleName synced on rename, got %+v err=%v", bindings, err)
	}
}

func TestRoleHierarchyCycleDepthAndDeleteProtection(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	dir := &memDirectory{
		accounts: map[string]AccountSummary{
			"acc-sa": {AccountID: "acc-sa", UID: 1, Email: "sa@test", Roles: []string{SuperAdminRoleName}},
		},
	}
	if err := Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	cfg := fakeRuntimeCfg{raw: map[string]json.RawMessage{
		"security.rbac": json.RawMessage(`{"maxRoleInheritanceDepth":2}`),
	}}
	now := int64(1_700_000_000_000)
	mgmt := Management{RBAC: &RBAC{Router: router, Handle: router.For(OwnerID), Grants: dir, Accounts: dir, RuntimeCfg: cfg}}

	rBase, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-base", Name: "r_base", CreatorID: "acc-sa", CreatedAt: now, EditedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgmt.SetRolePermissions(ctx, rBase.RoleID, "acc-sa", []string{"admin.teams.read"}, now); err != nil {
		t.Fatal(err)
	}
	rMid, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-mid", Name: "r_mid", ParentRoleIDs: []string{rBase.RoleID}, CreatorID: "acc-sa", CreatedAt: now, EditedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	// Depth 2: rTop -> rMid -> rBase (allowed).
	rTop, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-top", Name: "r_top", ParentRoleIDs: []string{rMid.RoleID}, CreatorID: "acc-sa", CreatedAt: now, EditedAt: now})
	if err != nil {
		t.Fatalf("depth 2 should succeed: %v", err)
	}
	// Depth 3 exceeds maxRoleInheritanceDepth=2.
	if _, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-deep", Name: "r_too_deep", ParentRoleIDs: []string{rTop.RoleID}, CreatorID: "acc-sa", CreatedAt: now, EditedAt: now}); !errors.Is(err, api.ErrRoleDepth) {
		t.Fatalf("expected ErrRoleDepth, got %v", err)
	}
	// Cycle: rBase -> rTop creates rBase -> rTop -> rMid -> rBase.
	if _, err := mgmt.UpdateRole(ctx, api.UpdateRoleInput{RoleID: rBase.RoleID, ParentRoleIDs: []string{rTop.RoleID}, HasParentRoleIDs: true, ActorID: "acc-sa", ActorIsSuperAdmin: true, Now: now}); !errors.Is(err, api.ErrRoleCycle) {
		t.Fatalf("expected ErrRoleCycle, got %v", err)
	}
	// Cannot delete rBase while rMid inherits from it.
	if err := mgmt.DeleteRole(ctx, rBase.RoleID); !errors.Is(err, api.ErrRoleInherited) {
		t.Fatalf("expected ErrRoleInherited, got %v", err)
	}
}

func TestTeamRoleBindingsOrgSCPScopedRBACGuardAndExplain(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	nowTime := time.UnixMilli(1_700_000_000_000)
	now := nowTime.UnixMilli()

	dir := &memDirectory{
		accounts: map[string]AccountSummary{
			"acc-sa":     {AccountID: "acc-sa", UID: 1, Email: "sa@test", Roles: []string{SuperAdminRoleName}},
			"acc-mgr":    {AccountID: "acc-mgr", UID: 2, Email: "mgr@test", Roles: []string{"user"}},
			"acc-member": {AccountID: "acc-member", UID: 3, Email: "mem@test", Roles: []string{"user"}},
			"acc-sub":    {AccountID: "acc-sub", UID: 4, Email: "sub@test", Roles: []string{"user"}},
		},
	}
	teams := &fakeTeams{
		summaries: map[string]TeamSummary{
			"team-root": {TeamID: "team-root", Name: "HQ", Kind: "organization"},
			"team-eng":  {TeamID: "team-eng", Name: "Engineering", Kind: "department", ParentTeamID: "team-root", AncestorTeamIDs: []string{"team-root"}},
			"team-fe":   {TeamID: "team-fe", Name: "Frontend", Kind: "group", ParentTeamID: "team-eng", AncestorTeamIDs: []string{"team-root", "team-eng"}},
		},
		descendants: map[string][]string{
			"team-root": {"team-eng", "team-fe"},
			"team-eng":  {"team-fe"},
		},
		orgContexts: map[string]AccountOrgContext{
			"acc-mgr": {
				DirectTeams:      []TeamMembershipEntry{{TeamID: "team-eng", TeamName: "Engineering", Role: "owner", AncestorTeamIDs: []string{"team-root"}}},
				EffectiveTeamIDs: []string{"team-eng", "team-root"},
				ManagedTeamIDs:   []string{"team-eng", "team-fe"},
				OrgCeilings: []OrgCeilingEntry{
					{TeamID: "team-eng", TeamName: "Engineering", DeniedPermissions: []string{"admin.users.purge"}},
				},
				SubordinateIDs: []string{"acc-sub"},
			},
			"acc-member": {
				DirectTeams:      []TeamMembershipEntry{{TeamID: "team-fe", TeamName: "Frontend", Role: "member", AncestorTeamIDs: []string{"team-root", "team-eng"}}},
				EffectiveTeamIDs: []string{"team-fe", "team-eng", "team-root"},
			},
		},
	}
	if err := Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	cfg := fakeRuntimeCfg{raw: map[string]json.RawMessage{
		"security.rbac": json.RawMessage(`{
			"allowSuperAdminTeamBinding": false,
			"blockTeamManagerOnRoleBoundTeams": true,
			"enforceDelegationSuperset": true,
			"sodEnforcementMode": "block",
			"mutuallyExclusiveRolePairs": ["role_auditor:role_operator"]
		}`),
	}}
	broker := &subBroker{}
	rolesEval, err := NewRolesFull(router.For(OwnerID), dir, teams, cfg, fixedClock{now: nowTime}, nil, broker)
	if err != nil {
		t.Fatal(err)
	}
	rb := &RBAC{Router: router, Handle: router.For(OwnerID), Grants: dir, Accounts: dir, Teams: teams, RuntimeCfg: cfg, Clock: fixedClock{now: nowTime}, Cache: rolesEval}
	mgmt := Management{RBAC: rb}

	// 1. Create custom roles.
	rDeptAdmin, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-dept", Name: "dept_admin", CreatorID: "acc-sa", CreatedAt: now, EditedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgmt.SetRolePermissions(ctx, rDeptAdmin.RoleID, "acc-sa", []string{"admin.users.read", "admin.users.purge", "admin.teams.read"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-aud", Name: "role_auditor", CreatorID: "acc-sa", CreatedAt: now, EditedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-ops", Name: "role_operator", CreatorID: "acc-sa", CreatedAt: now, EditedAt: now}); err != nil {
		t.Fatal(err)
	}

	// 2. Super admin team binding is forbidden by default policy.
	if _, err := mgmt.CreateTeamRoleBinding(ctx, api.CreateTeamRoleBindingInput{
		TeamID: "team-eng", RoleIDOrName: SuperAdminRoleName, IncludeSubteams: true, ActorAccountID: "acc-sa", ActorIsSuperAdmin: true, Now: now,
	}); !errors.Is(err, api.ErrSuperAdminTeamBindingDeny) {
		t.Fatalf("expected ErrSuperAdminTeamBindingDeny, got %v", err)
	}

	// 3. Bind dept_admin to team-eng for owner/manager only, scoped to managed_teams.
	binding, err := mgmt.CreateTeamRoleBinding(ctx, api.CreateTeamRoleBindingInput{
		TeamID:            "team-eng",
		RoleIDOrName:      rDeptAdmin.RoleID,
		IncludeSubteams:   true,
		MemberRoles:       []string{"owner", "manager"},
		ScopeKind:         "managed_teams",
		ActorAccountID:    "acc-sa",
		ActorIsSuperAdmin: true,
		Now:               now,
	})
	if err != nil {
		t.Fatalf("CreateTeamRoleBinding: %v", err)
	}

	// 4. acc-mgr (owner of team-eng) inherits dept_admin -> has admin.users.read, but Org SCP denies admin.users.purge!
	okRead, err := rolesEval.LookupPermission(ctx, access.Principal{AccountID: "acc-mgr"}, "admin.users.read")
	if err != nil || !okRead {
		t.Fatalf("acc-mgr should inherit admin.users.read via team binding: ok=%v err=%v", okRead, err)
	}
	okPurge, err := rolesEval.LookupPermission(ctx, access.Principal{AccountID: "acc-mgr"}, "admin.users.purge")
	if err != nil || okPurge {
		t.Fatalf("acc-mgr admin.users.purge must be blocked by Org SCP ceiling: ok=%v err=%v", okPurge, err)
	}

	// 5. acc-member (member of child team-fe) does NOT match memberRoles=[owner,manager] -> denied!
	okMember, err := rolesEval.LookupPermission(ctx, access.Principal{AccountID: "acc-member"}, "admin.users.read")
	if err != nil || okMember {
		t.Fatalf("acc-member should NOT inherit owner/manager-only team binding: ok=%v err=%v", okMember, err)
	}

	// 6. Scoped RBAC resolution for acc-mgr returns non-global AllowedTeamIDs=[team-eng, team-fe].
	scope, err := rolesEval.ResolvePermissionScope(ctx, access.Principal{AccountID: "acc-mgr"}, "admin.users.read")
	if err != nil || scope.Global || !slices.Contains(scope.AllowedTeamIDs, "team-eng") || !slices.Contains(scope.AllowedTeamIDs, "team-fe") {
		t.Fatalf("unexpected scope for acc-mgr: %+v err=%v", scope, err)
	}

	// 7. Anti-escalation TeamGuard blocks non-admin team manager from mutating role-bound team-eng & child team-fe.
	allowed, code, err := rb.CheckTeamMutationAllowed(ctx, api.TeamMutationCheck{
		ActorAccountID: "acc-mgr", TeamID: "team-fe", IsAdminRoute: false,
	})
	if err != nil || allowed || code != "teams.role_bound_protected" {
		t.Fatalf("expected non-admin mutation on child of role-bound team to be blocked: allowed=%v code=%q err=%v", allowed, code, err)
	}

	// 8. ExplainAccountRBAC traces both team-inherited allow and Org SCP deny accurately.
	expPurge, err := mgmt.ExplainAccountRBAC(ctx, 2, "admin.users.purge", now)
	if err != nil {
		t.Fatalf("ExplainAccountRBAC: %v", err)
	}
	if expPurge.TargetAllowed == nil || *expPurge.TargetAllowed || len(expPurge.TargetDeniedBy) == 0 {
		t.Fatalf("expected TargetAllowed=false with TargetDeniedBy populated: %+v", expPurge)
	}
	if len(expPurge.InheritedTeamRoles) != 1 || expPurge.InheritedTeamRoles[0].BindingID != binding.BindingID {
		t.Fatalf("expected inherited team role binding in Explain: %+v", expPurge.InheritedTeamRoles)
	}

	// 9. AccountIDsWithPermission finds acc-mgr via team binding!
	holders, err := mgmt.AccountIDsWithPermission(ctx, "admin.users.read", 50)
	if err != nil || !slices.Contains(holders, "acc-mgr") {
		t.Fatalf("expected acc-mgr in AccountIDsWithPermission, got %v err=%v", holders, err)
	}

	// 10. SoD block mode rejects mutually exclusive role pair assignment.
	if err := mgmt.SetUserRolesGuarded(ctx, api.SetUserRolesGuardedInput{
		ActorAccountID: "acc-sa", ActorUID: 1, ActorIsSuperAdmin: true, TargetUID: 3,
		Roles: []string{"role_auditor", "role_operator"}, Now: now,
	}); !errors.Is(err, api.ErrSoDConflict) {
		t.Fatalf("expected ErrSoDConflict in block mode, got %v", err)
	}

	// 11. Expired grant cleanup sweeps expired user assignments and team bindings.
	past := now - 10_000
	if _, err := mgmt.CreateTeamRoleBinding(ctx, api.CreateTeamRoleBindingInput{
		TeamID: "team-fe", RoleIDOrName: "role_auditor", ExpiresAt: &past, ActorAccountID: "acc-sa", ActorIsSuperAdmin: true, Now: now,
	}); err != nil {
		t.Fatalf("create expired team binding: %v", err)
	}
	remUsers, remTeams, err := rb.SweepExpiredGrants(ctx, now)
	if err != nil || remUsers != 0 || remTeams != 1 {
		t.Fatalf("expected SweepExpiredGrants to remove 1 team binding, got users=%d teams=%d err=%v", remUsers, remTeams, err)
	}

	// 12. CountTeamBindings & PurgeTeamBindings clean up team bindings on team delete.
	cnt, err := rb.CountTeamBindings(ctx, "team-eng")
	if err != nil || cnt != 1 {
		t.Fatalf("expected CountTeamBindings=1, got %d err=%v", cnt, err)
	}
	if err := rb.PurgeTeamBindings(ctx, "team-eng"); err != nil {
		t.Fatalf("PurgeTeamBindings: %v", err)
	}
	cntAfter, _ := rb.CountTeamBindings(ctx, "team-eng")
	if cntAfter != 0 {
		t.Fatalf("expected 0 bindings after purge, got %d", cntAfter)
	}
}

func TestRoleUserCountAndAssignmentsReconcileWithAccountBaselineRoles(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	nowTime := time.UnixMilli(1_700_000_000_000)
	now := nowTime.UnixMilli()

	if err := Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	// Bootstrapped super_admin (UID 1) + registered user (UID 2) only exist in user_auths.roles;
	// UID 3 has an explicit rbac_role_assignments row for "user" AND an expired row for "temp_role".
	dir := &memDirectory{
		accounts: map[string]AccountSummary{
			"acc-boot-sa": {AccountID: "acc-boot-sa", UID: 1, Email: "xiaolin@iqwq.com", Roles: []string{SuperAdminRoleName, DefaultUserRoleName}, CreatedAt: now - 5000},
			"acc-reg":     {AccountID: "acc-reg", UID: 2, Email: "allen@example.com", Roles: []string{DefaultUserRoleName}, CreatedAt: now - 3000},
			"acc-exp":     {AccountID: "acc-exp", UID: 3, Email: "exp@example.com", Roles: []string{DefaultUserRoleName, "temp_role"}, CreatedAt: now - 2000},
		},
	}
	rb := &RBAC{Router: router, Handle: router.For(OwnerID), Grants: dir, Accounts: dir, Clock: fixedClock{now: nowTime}}
	mgmt := Management{RBAC: rb}

	tempRole, err := mgmt.CreateRole(ctx, api.RoleRecord{RoleID: "r-temp", Name: "temp_role", CreatorID: "acc-boot-sa", CreatedAt: now, EditedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	past := now - 1000
	if err := st.Collection(rbacAssignments).Insert(ctx, roleAssignmentDoc{
		AccountID: "acc-exp", RoleUUID: tempRole.RoleID, RoleName: tempRole.Name, ScopeKind: "global", ExpiresAt: &past, UpdatedAt: now - 1500,
	}); err != nil {
		t.Fatal(err)
	}
	// Duplicate explicit assignment for acc-reg on DefaultUserRoleName should NOT double count.
	roles, _, err := mgmt.ListRoles(ctx, api.SearchQuery{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]api.RoleRecord, len(roles))
	for _, r := range roles {
		byName[r.Name] = r
	}
	if err := st.Collection(rbacAssignments).Insert(ctx, roleAssignmentDoc{
		AccountID: "acc-reg", RoleUUID: byName[DefaultUserRoleName].RoleID, RoleName: DefaultUserRoleName, ScopeKind: "global", UpdatedAt: now - 500,
	}); err != nil {
		t.Fatal(err)
	}

	roles, _, err = mgmt.ListRoles(ctx, api.SearchQuery{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	byName = make(map[string]api.RoleRecord, len(roles))
	for _, r := range roles {
		byName[r.Name] = r
	}
	if byName[SuperAdminRoleName].AssignedUserCount != 1 {
		t.Fatalf("expected super_admin AssignedUserCount=1, got %d", byName[SuperAdminRoleName].AssignedUserCount)
	}
	if byName[DefaultUserRoleName].AssignedUserCount != 3 {
		t.Fatalf("expected user AssignedUserCount=3 (deduped), got %d", byName[DefaultUserRoleName].AssignedUserCount)
	}
	if byName["temp_role"].AssignedUserCount != 0 {
		t.Fatalf("expected expired temp_role AssignedUserCount=0, got %d", byName["temp_role"].AssignedUserCount)
	}

	// Reverse-lookup for super_admin must include bootstrapped xiaolin!
	saAssign, err := mgmt.ListRoleAssignments(ctx, byName[SuperAdminRoleName].RoleID, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if saAssign.UsersTotal != 1 || len(saAssign.Users) != 1 || saAssign.Users[0].AccountID != "acc-boot-sa" {
		t.Fatalf("expected acc-boot-sa in super_admin ListRoleAssignments, got %+v", saAssign)
	}
	// Reverse-lookup for user must include all 3 active users without duplicates!
	uAssign, err := mgmt.ListRoleAssignments(ctx, byName[DefaultUserRoleName].RoleID, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if uAssign.UsersTotal != 3 || len(uAssign.Users) != 3 {
		t.Fatalf("expected 3 users in user ListRoleAssignments, got total=%d len=%d", uAssign.UsersTotal, len(uAssign.Users))
	}
}
