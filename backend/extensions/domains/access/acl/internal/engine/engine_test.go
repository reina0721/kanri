package engine

import (
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

func TestEvaluateExplicitDenyBreakInheritanceAndTraverse(t *testing.T) {
	now := int64(1_700_000_000_000)
	past := now - 1000
	future := now + 60_000

	snap := SpaceSnapshot{
		SpaceID: "space-1",
		BreakInheritance: map[string]bool{
			"folder-hr-secret": true,
		},
		Rules: []api.Rule{
			// Company-wide reader on space root.
			{
				RuleID:            "r-root-all",
				SpaceID:           "space-1",
				TargetKind:        api.TargetSpace,
				TargetID:          "space-1",
				PrincipalKind:     api.PrincipalAllUsers,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapDownload},
				InheritToChildren: true,
			},
			// Intern team is explicitly denied download everywhere.
			{
				RuleID:            "r-intern-nodl",
				SpaceID:           "space-1",
				TargetKind:        api.TargetSpace,
				TargetID:          "space-1",
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "team-intern",
				Effect:            api.EffectDeny,
				Capabilities:      []string{api.CapDownload},
				InheritToChildren: true,
			},
			// Engineering can upload new files in /eng-drop without editing or deleting old files.
			{
				RuleID:            "r-eng-append",
				SpaceID:           "space-1",
				TargetKind:        api.TargetNode,
				TargetID:          "folder-eng-drop",
				TargetAncestorIDs: []string{},
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "team-eng",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapCreate},
				InheritToChildren: true,
			},
			// /hr-secret breaks inheritance: ONLY team-hr can see & edit it.
			{
				RuleID:            "r-hr-only",
				SpaceID:           "space-1",
				TargetKind:        api.TargetNode,
				TargetID:          "folder-hr-secret",
				TargetAncestorIDs: []string{},
				PrincipalKind:     api.PrincipalTeam,
				PrincipalID:       "team-hr",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapEdit},
				InheritToChildren: true,
			},
			// Single file /hr-secret/sub/onboarding.pdf is shared online-view-only to Alice!
			{
				RuleID:            "r-alice-deep-file",
				SpaceID:           "space-1",
				TargetKind:        api.TargetNode,
				TargetID:          "file-onboarding",
				TargetAncestorIDs: []string{"folder-hr-secret", "folder-hr-sub"},
				PrincipalKind:     api.PrincipalUser,
				PrincipalID:       "acct-alice",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview},
				InheritToChildren: false,
				ExpiresAt:         &future,
			},
			// Expired edit grant for Alice must be ignored.
			{
				RuleID:            "r-alice-expired",
				SpaceID:           "space-1",
				TargetKind:        api.TargetNode,
				TargetID:          "file-onboarding",
				TargetAncestorIDs: []string{"folder-hr-secret", "folder-hr-sub"},
				PrincipalKind:     api.PrincipalUser,
				PrincipalID:       "acct-alice",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapEdit},
				ExpiresAt:         &past,
			},
		},
	}

	// 1. Alice (in team-eng and team-intern): on /eng-drop can browse, preview, create, NOT download/edit/delete!
	alice := NewPrincipals("acct-alice", []string{"team-eng", "team-intern"})
	evDrop := EvaluateNode(snap, alice, "folder-eng-drop", nil, now, false)
	if !slices.Contains(evDrop.Effective, api.CapBrowse) ||
		!slices.Contains(evDrop.Effective, api.CapPreview) ||
		!slices.Contains(evDrop.Effective, api.CapCreate) {
		t.Fatalf("expected browse+preview+create on eng-drop, got %v", evDrop.Effective)
	}
	if slices.Contains(evDrop.Effective, api.CapDownload) || slices.Contains(evDrop.Effective, api.CapEdit) || slices.Contains(evDrop.Effective, api.CapDelete) {
		t.Fatalf("intern must NOT have download/edit/delete, got %v", evDrop.Effective)
	}

	// 2. Break inheritance on /hr-secret hides it from Bob (eng only), zero capabilities & not traverseOnly!
	bob := NewPrincipals("acct-bob", []string{"team-eng"})
	bobTraverse := ComputeTraverseAncestors(snap, bob, now)
	bobSecret := EvaluateWithTraverse(snap, bob, "folder-hr-secret", nil, bobTraverse, now, false)
	if len(bobSecret.Capabilities) != 0 || bobSecret.TraverseOnly {
		t.Fatalf("bob must not see hr-secret at all, got %+v", bobSecret)
	}

	// 3. Alice has deep grant on /hr-secret/sub/onboarding.pdf -> hr-secret & hr-sub are traverseOnly!
	//    Sibling /hr-secret/payroll.xlsx stays 100% invisible!
	aliceTraverse := ComputeTraverseAncestors(snap, alice, now)
	aliceHR := EvaluateWithTraverse(snap, alice, "folder-hr-secret", nil, aliceTraverse, now, false)
	if len(aliceHR.Capabilities) != 0 || !aliceHR.TraverseOnly {
		t.Fatalf("expected traverseOnly on hr-secret for alice, got %+v", aliceHR)
	}
	aliceSibling := EvaluateWithTraverse(snap, alice, "file-payroll", []string{"folder-hr-secret"}, aliceTraverse, now, false)
	if len(aliceSibling.Capabilities) != 0 || aliceSibling.TraverseOnly {
		t.Fatalf("sibling payroll must remain invisible to alice, got %+v", aliceSibling)
	}

	// 4. Alice on file-onboarding has browse+preview ONLY (expired edit ignored; root deny blocked by break inheritance too).
	aliceDoc := EvaluateNode(snap, alice, "file-onboarding", []string{"folder-hr-secret", "folder-hr-sub"}, now, false)
	if !slices.Equal(aliceDoc.Effective, []string{api.CapBrowse, api.CapPreview}) {
		t.Fatalf("expected [browse preview] on onboarding doc, got %v", aliceDoc.Effective)
	}
	if aliceDoc.InheritanceBrokenAt != "folder-hr-secret" || len(aliceDoc.BlockedAncestorRules) == 0 {
		t.Fatalf("expected explain to report break inheritance barrier, got %+v", aliceDoc)
	}
}

func TestExternalGuestIsolationBlocksAllUsersAndClampsSpaces(t *testing.T) {
	now := int64(2000)
	snapAllowed := SpaceSnapshot{
		SpaceID: "sp-partner",
		Rules: []api.Rule{
			{
				RuleID:            "r-all",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-partner",
				PrincipalKind:     api.PrincipalAllUsers,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapDownload},
				InheritToChildren: true,
			},
			{
				RuleID:            "r-guest-user",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-partner",
				PrincipalKind:     api.PrincipalUser,
				PrincipalID:       "acct-guest-1",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview},
				InheritToChildren: true,
			},
		},
	}
	snapInternal := SpaceSnapshot{
		SpaceID: "sp-internal",
		Rules: []api.Rule{
			{
				RuleID:            "r-all-internal",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-internal",
				PrincipalKind:     api.PrincipalAllUsers,
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview, api.CapEdit},
				InheritToChildren: true,
			},
			{
				RuleID:            "r-guest-stale",
				TargetKind:        api.TargetSpace,
				TargetID:          "sp-internal",
				PrincipalKind:     api.PrincipalUser,
				PrincipalID:       "acct-guest-1",
				Effect:            api.EffectAllow,
				Capabilities:      []string{api.CapBrowse, api.CapPreview},
				InheritToChildren: true,
			},
		},
	}

	guest := NewPrincipals("acct-guest-1", nil)
	guest.IsExternalGuest = true
	guest.AllowedSpaceIDs = map[string]struct{}{"sp-partner": {}}

	// In allowed space: matches explicit user rule [browse preview], NEVER inherits all_users [download]!
	evPartner := EvaluateNode(snapAllowed, guest, "", nil, now, false)
	if !slices.Equal(evPartner.Effective, []string{api.CapBrowse, api.CapPreview}) {
		t.Fatalf("guest in allowed space must only get explicit user grant [browse preview], got %v", evPartner.Effective)
	}

	// In disallowed internal space: receives ZERO capabilities even if a stale user rule or all_users rule exists!
	evInternal := EvaluateNode(snapInternal, guest, "", nil, now, false)
	if len(evInternal.Effective) != 0 {
		t.Fatalf("guest outside AllowedSpaceIDs must receive zero capabilities, got %v", evInternal.Effective)
	}
}
