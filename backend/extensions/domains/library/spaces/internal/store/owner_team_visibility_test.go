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
	_ = slices.Contains([]string{}, "")
}
