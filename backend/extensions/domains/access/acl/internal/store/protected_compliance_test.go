package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

func newTestACLStore(t *testing.T, clk fixedClock) *Store {
	t.Helper()
	ms := memstore.New("acl-test")
	for _, sc := range Schemas() {
		if err := ms.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatalf("EnsureSchema(%s): %v", sc.Collection, err)
		}
	}
	router := memstore.NewRouter(ms, nil)
	st, err := New(router.For(OwnerID), nil, nil, nil, clk)
	if err != nil {
		t.Fatalf("New store: %v", err)
	}
	return st
}

func boolPtr(v bool) *bool { return &v }

func TestListProtectedNodePoliciesFilteringAndPagination(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := newTestACLStore(t, fixedClock{t: now})
	ctx := t.Context()

	// Unprotected default node policy should be excluded from all protected queries.
	if _, err := st.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:       "sp-1",
		NodeID:        "node-plain",
		InheritParent: boolPtr(true),
		ActorID:       "admin-1",
		Now:           1000,
	}); err != nil {
		t.Fatalf("UpdateNodePolicy plain: %v", err)
	}

	// Step-up protected node in sp-1.
	if _, err := st.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:          "sp-1",
		NodeID:           "node-stepup",
		RequireStepUp2FA: boolPtr(true),
		ActorID:          "admin-1",
		Now:              2000,
	}); err != nil {
		t.Fatalf("UpdateNodePolicy stepup: %v", err)
	}

	// Approval + IP restricted node in sp-1.
	if _, err := st.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:          "sp-1",
		NodeID:           "node-approval-ip",
		ApprovalRequired: boolPtr(true),
		AllowedCIDRs:     []string{"10.0.0.0/8", "192.168.10.5"},
		HasAllowedCIDRs:  true,
		ActorID:          "admin-1",
		Now:              3000,
	}); err != nil {
		t.Fatalf("UpdateNodePolicy approval-ip: %v", err)
	}

	// Broken inheritance node in sp-2.
	if _, err := st.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:       "sp-2",
		NodeID:        "node-broken",
		InheritParent: boolPtr(false),
		ActorID:       "admin-2",
		Now:           4000,
	}); err != nil {
		t.Fatalf("UpdateNodePolicy broken: %v", err)
	}

	// Filter: all across all spaces -> 3 protected nodes (excludes node-plain), ordered by updatedAt DESC.
	allItems, total, err := st.ListProtectedNodePolicies(ctx, api.ProtectedNodePolicyFilter{
		Filter:   api.ProtectedFilterAll,
		Page:     1,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("ListProtectedNodePolicies all: %v", err)
	}
	if total != 3 || len(allItems) != 2 {
		t.Fatalf("expected total=3 len=2, got total=%d len=%d", total, len(allItems))
	}
	if allItems[0].NodeID != "node-broken" || allItems[1].NodeID != "node-approval-ip" {
		t.Fatalf("unexpected ordering on page 1: %+v", allItems)
	}

	page2, total2, err := st.ListProtectedNodePolicies(ctx, api.ProtectedNodePolicyFilter{
		Filter:   api.ProtectedFilterAll,
		Page:     2,
		PageSize: 2,
	})
	if err != nil || total2 != 3 || len(page2) != 1 || page2[0].NodeID != "node-stepup" {
		t.Fatalf("unexpected page 2: items=%+v total=%d err=%v", page2, total2, err)
	}

	// Space-scoped filter.
	sp1All, sp1Total, err := st.ListProtectedNodePolicies(ctx, api.ProtectedNodePolicyFilter{
		SpaceID: "sp-1",
		Filter:  "all",
	})
	if err != nil || sp1Total != 2 || len(sp1All) != 2 {
		t.Fatalf("expected 2 protected nodes in sp-1, got len=%d total=%d err=%v", len(sp1All), sp1Total, err)
	}

	// Specific filters.
	cases := []struct {
		filter   string
		wantNode string
	}{
		{api.ProtectedFilterStepUp, "node-stepup"},
		{api.ProtectedFilterApproval, "node-approval-ip"},
		{api.ProtectedFilterIPRestricted, "node-approval-ip"},
		{api.ProtectedFilterBrokenInheritance, "node-broken"},
	}
	for _, tc := range cases {
		items, cnt, err := st.ListProtectedNodePolicies(ctx, api.ProtectedNodePolicyFilter{Filter: tc.filter})
		if err != nil || cnt != 1 || len(items) != 1 || items[0].NodeID != tc.wantNode {
			t.Fatalf("filter=%s: expected [%s], got items=%+v total=%d err=%v", tc.filter, tc.wantNode, items, cnt, err)
		}
	}

	// Invalid filter must return ErrInvalidInput.
	if _, _, err := st.ListProtectedNodePolicies(ctx, api.ProtectedNodePolicyFilter{Filter: "unknown"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid filter, got %v", err)
	}
}

func TestCollectComplianceReviewSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	st := newTestACLStore(t, fixedClock{t: now})
	ctx := t.Context()

	if _, err := st.UpdateNodePolicy(ctx, api.UpdateNodePolicyInput{
		SpaceID:          "sp-1",
		NodeID:           "dir-secret",
		InheritParent:    boolPtr(false),
		RequireStepUp2FA: boolPtr(true),
		ApprovalRequired: boolPtr(true),
		AllowedCIDRs:     []string{"10.10.0.0/16"},
		HasAllowedCIDRs:  true,
		ActorID:          "admin-1",
		Now:              nowMs - 1000,
	}); err != nil {
		t.Fatalf("UpdateNodePolicy: %v", err)
	}

	in10Days := now.Add(10 * 24 * time.Hour).UnixMilli()
	expired := now.Add(-1 * time.Hour).UnixMilli()
	in60Days := now.Add(60 * 24 * time.Hour).UnixMilli()

	if _, err := st.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID:       "sp-1",
			TargetKind:    api.TargetSpace,
			TargetID:      "sp-1",
			PrincipalKind: api.PrincipalUser,
			PrincipalID:   "user-alice",
			Effect:        api.EffectAllow,
			Capabilities:  []string{api.CapBrowse, api.CapDownload},
			ExpiresAt:     &in10Days,
			ActorID:       "admin-1",
			Now:           nowMs - 500,
		},
		{
			SpaceID:       "sp-1",
			TargetKind:    api.TargetNode,
			TargetID:      "dir-secret",
			PrincipalKind: api.PrincipalTeam,
			PrincipalID:   "team-contractors",
			Effect:        api.EffectDeny,
			Capabilities:  []string{api.CapDownload},
			ExpiresAt:     &in60Days,
			ActorID:       "admin-1",
			Now:           nowMs - 400,
		},
		{
			SpaceID:       "sp-1",
			TargetKind:    api.TargetSpace,
			TargetID:      "sp-1",
			PrincipalKind: api.PrincipalUser,
			PrincipalID:   "user-expired",
			Effect:        api.EffectAllow,
			Capabilities:  []string{api.CapBrowse},
			ExpiresAt:     &expired,
			ActorID:       "admin-1",
			Now:           nowMs - 300,
		},
	}); err != nil {
		t.Fatalf("CreateRules sp-1: %v", err)
	}

	if _, err := st.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID:       "sp-2",
			TargetKind:    api.TargetSpace,
			TargetID:      "sp-2",
			PrincipalKind: api.PrincipalUser,
			PrincipalID:   "user-bob",
			Effect:        api.EffectAllow,
			Capabilities:  []string{api.CapBrowse},
			ActorID:       "admin-1",
			Now:           nowMs - 200,
		},
	}); err != nil {
		t.Fatalf("CreateRules sp-2: %v", err)
	}

	snap, err := st.CollectComplianceReview(ctx, compliance.Filter{})
	if err != nil {
		t.Fatalf("CollectComplianceReview all: %v", err)
	}
	if snap.Section != "permission_review" {
		t.Fatalf("expected section permission_review, got %q", snap.Section)
	}
	if snap.Summary["protectedDirectoriesCount"] != int64(1) {
		t.Fatalf("expected protectedDirectoriesCount=1, got %v", snap.Summary["protectedDirectoriesCount"])
	}
	if snap.Summary["directAclRulesCount"] != int64(2) {
		t.Fatalf("expected directAclRulesCount=2 (excluding expired), got %v", snap.Summary["directAclRulesCount"])
	}
	if snap.Summary["explicitDenyRulesCount"] != int64(1) {
		t.Fatalf("expected explicitDenyRulesCount=1, got %v", snap.Summary["explicitDenyRulesCount"])
	}
	if snap.Summary["expiringRules30dCount"] != int64(1) {
		t.Fatalf("expected expiringRules30dCount=1, got %v", snap.Summary["expiringRules30dCount"])
	}
	// Rows: 1 protected_node_policy + 1 expiring direct user rule (alice) + 1 deny rule (team-contractors) + 1 direct user rule (bob) = 4 rows.
	if len(snap.Rows) != 4 {
		t.Fatalf("expected 4 compliance review rows, got %d: %+v", len(snap.Rows), snap.Rows)
	}

	// Space filter scopes everything to sp-1.
	sp1Snap, err := st.CollectComplianceReview(ctx, compliance.Filter{SpaceID: "sp-1"})
	if err != nil {
		t.Fatalf("CollectComplianceReview sp-1: %v", err)
	}
	if sp1Snap.Summary["directAclRulesCount"] != int64(1) || len(sp1Snap.Rows) != 3 {
		t.Fatalf("expected sp-1 directAclRulesCount=1 rows=3, got summary=%v len=%d", sp1Snap.Summary, len(sp1Snap.Rows))
	}
}
