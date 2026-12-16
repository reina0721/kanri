package engine

import (
	"errors"
	"slices"
	"testing"
)

func TestMatchPermissionGlobAndImplications(t *testing.T) {
	if !MatchPermission("*", "anything.here") {
		t.Fatal("wildcard * should match")
	}
	if !MatchPermission("admin.teams.*", "admin.teams.write") {
		t.Fatal("glob admin.teams.* should match admin.teams.write")
	}
	if MatchPermission("admin.teams.*", "admin.users.read") {
		t.Fatal("glob admin.teams.* should not match admin.users.read")
	}
	if !MatchPermission("admin.rbac.read", "admin.rbac.roles.read") {
		t.Fatal("admin.rbac.read should imply admin.rbac.roles.read")
	}
	if MatchPermission("admin.rbac.read", "admin.rbac.roles.write") {
		t.Fatal("admin.rbac.read must not imply write")
	}
	if !MatchPermission("admin.rbac.write", "admin.rbac.users.write") {
		t.Fatal("admin.rbac.write should imply admin.rbac.users.write")
	}
}

func TestValidateRoleDAGCycleAndDepth(t *testing.T) {
	roles := []RoleDef{
		{RoleID: "r1", Name: "base"},
		{RoleID: "r2", Name: "mid", ParentRoleIDs: []string{"r1"}},
		{RoleID: "r3", Name: "top", ParentRoleIDs: []string{"r2"}},
	}
	if err := ValidateRoleDAG(roles, "r3", []string{"r2"}, 3); err != nil {
		t.Fatalf("valid chain failed: %v", err)
	}
	if err := ValidateRoleDAG(roles, "r1", []string{"r3"}, 5); !errors.Is(err, ErrRoleCycle) {
		t.Fatalf("expected ErrRoleCycle, got %v", err)
	}
	if err := ValidateRoleDAG(roles, "r3", []string{"r2"}, 1); !errors.Is(err, ErrRoleDepth) {
		t.Fatalf("expected ErrRoleDepth, got %v", err)
	}
}

func TestEvaluateTeamBindingsInheritanceSCPExpiryAndSoD(t *testing.T) {
	past := int64(500)
	future := int64(2000)

	roles := []RoleDef{
		{RoleID: "r-base", Name: "viewer", Permissions: []string{"admin.users.read"}},
		{RoleID: "r-auditor", Name: "security_auditor", Permissions: []string{"admin.audit.read"}, ParentRoleIDs: []string{"r-base"}},
		{RoleID: "r-ops", Name: "ops_admin", Permissions: []string{"admin.storage.write", "admin.secrets.read"}},
		{RoleID: "r-creator", Name: "space_creator", Permissions: []string{"spaces.create"}},
	}

	out := Evaluate(EvalInput{
		AccountID:           "alice",
		NowMillis:           1000,
		MaxInheritanceDepth: 5,
		Roles:               roles,
		DirectGrants: []DirectGrant{
			{RoleID: "r-ops", RoleName: "ops_admin", ScopeKind: ScopeGlobal},
			{RoleID: "r-creator", RoleName: "space_creator", ExpiresAt: &past}, // expired!
		},
		TeamBindings: []TeamBinding{
			{
				BindingID: "b1", TeamID: "dept-hq", TeamName: "HQ",
				RoleID: "r-auditor", RoleName: "security_auditor",
				IncludeSubteams: true, MemberRoles: []string{"owner", "manager"},
				ScopeKind: ScopeManagedTeams, ExpiresAt: &future,
			},
			{
				BindingID: "b2", TeamID: "dept-sub", TeamName: "SubTeam",
				RoleID: "r-creator", RoleName: "space_creator",
				IncludeSubteams: false, MemberRoles: []string{"owner"}, // alice is manager, should not match!
			},
		},
		DirectTeams: []DirectTeamMembership{
			{TeamID: "dept-sub", TeamName: "SubTeam", Role: "manager", AncestorTeamIDs: []string{"dept-hq"}},
		},
		OrgCeilings: []OrgCeiling{
			{TeamID: "dept-sub", TeamName: "SubTeam", DeniedPermissions: []string{"admin.secrets.*"}},
		},
		MutuallyExclusiveRolePairs: []string{"ops_admin:security_auditor"},
	})

	// alice should have ops_admin (direct), security_auditor (inherited via dept-hq because she's manager), and viewer (via Role DAG).
	for _, wantRole := range []string{"ops_admin", "security_auditor", "viewer"} {
		if !slices.Contains(out.EffectiveRoleNames, wantRole) {
			t.Fatalf("missing expected role %q in %v", wantRole, out.EffectiveRoleNames)
		}
	}
	if slices.Contains(out.EffectiveRoleNames, "space_creator") {
		t.Fatalf("expired/unmatched role space_creator should not be effective: %v", out.EffectiveRoleNames)
	}
	// admin.secrets.read must be blocked by SubTeam org ceiling!
	if slices.Contains(out.EffectivePerms, "admin.secrets.read") {
		t.Fatalf("admin.secrets.read should be blocked by OrgCeiling: %v", out.EffectivePerms)
	}
	if len(out.DeniedByOrgCeiling) != 1 || out.DeniedByOrgCeiling[0].Permission != "admin.secrets.read" {
		t.Fatalf("expected OrgCeiling deny provenance, got %+v", out.DeniedByOrgCeiling)
	}
	// Expired direct grant recorded for audit explain.
	if len(out.ExpiredGrants) != 1 || out.ExpiredGrants[0].RoleName != "space_creator" {
		t.Fatalf("expected 1 expired grant, got %+v", out.ExpiredGrants)
	}
	// SoD conflict detected between ops_admin and security_auditor!
	if len(out.SoDConflicts) != 1 {
		t.Fatalf("expected 1 SoD conflict, got %+v", out.SoDConflicts)
	}
	// admin.audit.read should carry ScopeManagedTeams provenance.
	if !slices.Contains(out.EffectivePerms, "admin.audit.read") || !slices.Contains(out.EffectivePerms, "admin.users.read") {
		t.Fatalf("missing inherited permissions: %v", out.EffectivePerms)
	}
}
