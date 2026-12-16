package teams

import "testing"

func TestCheckMemberMutation_RankAndHierarchyMatrix(t *testing.T) {
	defPolicy := GovernancePolicy{
		AllowSelfService:                 true,
		InheritManagementToSubteams:      true,
		AncestorManagerCanManageSubteams: false,
		ProtectLastTeamOwner:             true,
	}

	cases := []struct {
		name       string
		in         MutationCheckInput
		wantAllow  bool
		wantReason string
	}{
		{
			name: "manager cannot promote member to owner",
			in: MutationCheckInput{
				ActorAccountID: "mgr", TargetAccountID: "emp",
				ActorDirectRole: "manager", TargetCurrentRole: "member", TargetNextRole: "owner",
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.rank_escalation_forbidden",
		},
		{
			name: "manager cannot self-promote to owner",
			in: MutationCheckInput{
				ActorAccountID: "mgr", TargetAccountID: "mgr",
				ActorDirectRole: "manager", TargetCurrentRole: "manager", TargetNextRole: "owner",
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.rank_escalation_forbidden",
		},
		{
			name: "manager cannot kick owner",
			in: MutationCheckInput{
				ActorAccountID: "mgr", TargetAccountID: "own",
				ActorDirectRole: "manager", TargetCurrentRole: "owner", IsRemoval: true, RemainingOwnerCount: 1,
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.rank_escalation_forbidden",
		},
		{
			name: "manager cannot kick peer manager",
			in: MutationCheckInput{
				ActorAccountID: "mgr1", TargetAccountID: "mgr2",
				ActorDirectRole: "manager", TargetCurrentRole: "manager", IsRemoval: true,
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.rank_escalation_forbidden",
		},
		{
			name: "manager can add and remove regular member",
			in: MutationCheckInput{
				ActorAccountID: "mgr", TargetAccountID: "emp",
				ActorDirectRole: "manager", TargetCurrentRole: "", TargetNextRole: "member",
				Policy: defPolicy,
			},
			wantAllow: true,
		},
		{
			name: "direct owner can promote member to manager",
			in: MutationCheckInput{
				ActorAccountID: "own", TargetAccountID: "emp",
				ActorDirectRole: "owner", TargetCurrentRole: "member", TargetNextRole: "manager",
				Policy: defPolicy,
			},
			wantAllow: true,
		},
		{
			name: "direct owner cannot remove peer owner",
			in: MutationCheckInput{
				ActorAccountID: "own1", TargetAccountID: "own2",
				ActorDirectRole: "owner", TargetCurrentRole: "owner", IsRemoval: true, RemainingOwnerCount: 1,
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.rank_escalation_forbidden",
		},
		{
			name: "ancestor owner can appoint sub-team owner",
			in: MutationCheckInput{
				ActorAccountID: "vp", TargetAccountID: "lead",
				ActorDirectRole: "", ActorAncestorRole: "owner", TargetCurrentRole: "manager", TargetNextRole: "owner",
				Policy: defPolicy,
			},
			wantAllow: true,
		},
		{
			name: "ancestor owner can remove sub-team owner when another owner remains",
			in: MutationCheckInput{
				ActorAccountID: "vp", TargetAccountID: "lead",
				ActorDirectRole: "", ActorAncestorRole: "owner", TargetCurrentRole: "owner", IsRemoval: true, RemainingOwnerCount: 1,
				Policy: defPolicy,
			},
			wantAllow: true,
		},
		{
			name: "ancestor owner blocked from removing last sub-team owner when protected",
			in: MutationCheckInput{
				ActorAccountID: "vp", TargetAccountID: "lead",
				ActorDirectRole: "", ActorAncestorRole: "owner", TargetCurrentRole: "owner", IsRemoval: true, RemainingOwnerCount: 0,
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.last_owner_protected",
		},
		{
			name: "ancestor manager blocked by default from managing subteam member",
			in: MutationCheckInput{
				ActorAccountID: "pmgr", TargetAccountID: "emp",
				ActorDirectRole: "", ActorAncestorRole: "manager", TargetCurrentRole: "", TargetNextRole: "member",
				Policy: defPolicy,
			},
			wantAllow: false, wantReason: "teams.forbidden",
		},
		{
			name: "ancestor manager allowed when policy permits",
			in: MutationCheckInput{
				ActorAccountID: "pmgr", TargetAccountID: "emp",
				ActorDirectRole: "", ActorAncestorRole: "manager", TargetCurrentRole: "", TargetNextRole: "member",
				Policy: GovernancePolicy{
					AllowSelfService:                 true,
					InheritManagementToSubteams:      true,
					AncestorManagerCanManageSubteams: true,
				},
			},
			wantAllow: true,
		},
		{
			name: "self-service disabled blocks even owner",
			in: MutationCheckInput{
				ActorAccountID: "own", TargetAccountID: "emp",
				ActorDirectRole: "owner", TargetNextRole: "member",
				Policy: GovernancePolicy{AllowSelfService: false},
			},
			wantAllow: false, wantReason: "teams.self_service_disabled",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := CheckMemberMutation(tc.in)
			if ok != tc.wantAllow || reason != tc.wantReason {
				t.Fatalf("got (%v, %q), want (%v, %q)", ok, reason, tc.wantAllow, tc.wantReason)
			}
		})
	}
}

func TestNormalizeDeniedPermissions(t *testing.T) {
	got, ok := NormalizeDeniedPermissions([]string{"admin.*", " spaces.create ", "admin.*"})
	if !ok || len(got) != 2 || got[0] != "admin.*" || got[1] != "spaces.create" {
		t.Fatalf("unexpected normalized denied perms: %v ok=%v", got, ok)
	}
	if _, ok := NormalizeDeniedPermissions([]string{"INVALID SPACE"}); ok {
		t.Fatal("expected invalid pattern to be rejected")
	}
}
