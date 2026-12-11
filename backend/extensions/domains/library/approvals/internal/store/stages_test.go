package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
)

type stubManagersACL struct {
	caps     map[string][]string
	managers map[string][]string
}

func (a stubManagersACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
}

func (a stubManagersACL) ListSpaceManagers(_ context.Context, spaceID string) ([]string, error) {
	return a.managers[spaceID], nil
}

type stubTeams struct {
	managers map[string][]string
}

func (t stubTeams) ResolveAccountTeams(_ context.Context, _ string) ([]string, []string, error) {
	return nil, nil, nil
}
func (t stubTeams) BatchTeamSummaries(_ context.Context, _ []string) (map[string]TeamSummary, error) {
	return nil, nil
}
func (t stubTeams) MembershipEpoch(_ context.Context) (int64, error) { return 1, nil }
func (t stubTeams) ResolveAccountManagers(_ context.Context, accountID string) ([]string, error) {
	return t.managers[accountID], nil
}

type captureNotify struct {
	mu    sync.Mutex
	items []NotifyInput
}

func (n *captureNotify) Dispatch(_ context.Context, in NotifyInput) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, in)
	return nil
}

func TestApprovalsMultiStageDelegationAndEscalation(t *testing.T) {
	db := memstore.New("approvals-stages")
	vw := &stubApprovalVersionWriter{}
	notify := &captureNotify{}
	acl := stubManagersACL{
		caps: map[string][]string{
			"author":    {capBrowse, capEdit},
			"peer1":     {capBrowse},
			"peer2":     {capBrowse},
			"delegate1": {capBrowse},
			"legal1":    {capBrowse},
			"admin1":    {capBrowse, capManageACL},
			"boss1":     {capBrowse},
			"outsider":  {},
		},
		managers: map[string][]string{
			"sp1": {"admin1"},
		},
	}
	teams := stubTeams{
		managers: map[string][]string{
			"legal1": {"boss1"},
		},
	}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Teams:         teams,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
		Notifications: notify,
		RuntimeCfg:    rawCfgJSON(`{"enabled":true,"enforceDesignatedReviewers":true,"allowStageDelegation":false,"maxStages":5,"defaultStageSlaHours":24,"escalationTargetMode":"team_manager"}`),
	})

	now := int64(1_700_000_000_000)
	text := "# Multi-stage SOP\n"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:    "sp1",
		NodeID:     "n1",
		InlineText: &text,
		Title:      "SOP Update",
		Stages: []api.StageSpec{
			{Name: "Peer Review", ReviewerAccountIDs: []string{"peer1", "peer2"}, RequiredApprovals: 2, SLAHours: 12},
			{Name: "Legal Sign-off", ReviewerAccountIDs: []string{"legal1"}, RequiredApprovals: 1, SLAHours: 6},
		},
		Actor: api.Actor{AccountID: "author"},
		Now:   now,
	})
	if err != nil {
		t.Fatalf("Submit multi-stage: %v", err)
	}
	if len(req.Stages) != 2 || req.CurrentStageIndex != 0 || req.Stages[0].Status != api.StageActive || req.Stages[1].Status != api.StagePending {
		t.Fatalf("unexpected initial stages: %+v", req.Stages)
	}

	// Stage 1 reviewer cannot approve while Stage 0 is active.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "legal1"}, Now: now + 1000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("premature stage 1 approve = %v, want ErrForbidden", err)
	}

	// Personal queue shows request for peer1 & peer2, NOT legal1.
	qPeer1, total1, err := st.ListMyApprovals(t.Context(), api.MyRolePendingReview, "", api.Actor{AccountID: "peer1"}, 1, 20)
	if err != nil || total1 != 1 || len(qPeer1) != 1 {
		t.Fatalf("ListMyApprovals(peer1) = %d/%d, err=%v", len(qPeer1), total1, err)
	}
	qLegal, totalL, err := st.ListMyApprovals(t.Context(), api.MyRolePendingReview, "", api.Actor{AccountID: "legal1"}, 1, 20)
	if err != nil || totalL != 0 || len(qLegal) != 0 {
		t.Fatalf("ListMyApprovals(legal1 before stage 1) = %d/%d, err=%v", len(qLegal), totalL, err)
	}

	// Delegation checks: cannot delegate to submitter (self-approval) or outsider (no space access).
	if _, err := st.Delegate(t.Context(), api.DelegateInput{
		SpaceID: "sp1", RequestID: req.RequestID, ToAccountID: "author", Actor: api.Actor{AccountID: "peer2"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrSelfApproval) {
		t.Fatalf("delegate to submitter = %v, want ErrSelfApproval", err)
	}
	if _, err := st.Delegate(t.Context(), api.DelegateInput{
		SpaceID: "sp1", RequestID: req.RequestID, ToAccountID: "outsider", Actor: api.Actor{AccountID: "peer2"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("delegate to outsider = %v, want ErrForbidden", err)
	}

	// peer2 delegates their review slot to delegate1.
	delegated, err := st.Delegate(t.Context(), api.DelegateInput{
		SpaceID: "sp1", RequestID: req.RequestID, ToAccountID: "delegate1", Reason: "OOO", Actor: api.Actor{AccountID: "peer2"}, Now: now + 2500,
	})
	if err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	if !slices.Contains(delegated.ReviewerAccountIDs, "delegate1") || slices.Contains(delegated.ReviewerAccountIDs, "peer2") {
		t.Fatalf("unexpected reviewers after delegation: %v", delegated.ReviewerAccountIDs)
	}

	// peer1 votes -> Stage 0 partial vote (still Stage 0), peer1 disappears from pending_my_review.
	step1, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "peer1 ok", Actor: api.Actor{AccountID: "peer1"}, Now: now + 3000,
	})
	if err != nil || step1.Status != api.StatusPending || step1.CurrentStageIndex != 0 {
		t.Fatalf("stage 0 vote 1 = %+v, err=%v", step1, err)
	}
	qPeer1After, _, _ := st.ListMyApprovals(t.Context(), api.MyRolePendingReview, "", api.Actor{AccountID: "peer1"}, 1, 20)
	if len(qPeer1After) != 0 {
		t.Fatalf("expected peer1 removed from pending_my_review after voting, got %d", len(qPeer1After))
	}

	// delegate1 votes -> Stage 0 completes and advances to Stage 1 (legal1), NOT published yet!
	adv, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "delegate1 ok", Actor: api.Actor{AccountID: "delegate1"}, Now: now + 4000,
	})
	if err != nil || adv.Status != api.StatusPending || adv.CurrentStageIndex != 1 || adv.Stages[0].Status != api.StageApproved || adv.Stages[1].Status != api.StageActive || vw.calls.Load() != 0 {
		t.Fatalf("stage advance = %+v, err=%v, commits=%d", adv, err, vw.calls.Load())
	}

	// Simulate Stage 1 SLA breach (6h+1s later) -> RunEscalationSweep escalates to team manager boss1!
	breachNow := now + 4000 + 7*3600*1000
	sweepRes, err := st.RunEscalationSweep(t.Context(), breachNow)
	if err != nil || sweepRes.EscalatedCount != 1 || sweepRes.ExpiredCount != 0 {
		t.Fatalf("RunEscalationSweep = %+v, err=%v", sweepRes, err)
	}
	afterEsc, err := st.Get(t.Context(), "sp1", req.RequestID, api.Actor{AccountID: "author"})
	if err != nil || afterEsc.EscalationCount != 1 || afterEsc.Stages[1].Status != api.StageEscalated || !slices.Contains(afterEsc.ReviewerAccountIDs, "boss1") {
		t.Fatalf("state after escalation = %+v, err=%v", afterEsc, err)
	}

	// Admin summary reflects 1 pending escalated & overdue item.
	summary, err := st.AdminSummary(t.Context(), breachNow)
	if err != nil || summary.PendingCount != 1 || summary.EscalatedPendingCount != 1 || summary.OverduePendingCount != 1 {
		t.Fatalf("AdminSummary = %+v, err=%v", summary, err)
	}

	// Escalated manager boss1 approves Stage 1 -> publishes official version!
	final, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "escalated sign-off", Actor: api.Actor{AccountID: "boss1"}, Now: breachNow + 1000,
	})
	if err != nil || final.Status != api.StatusApproved || final.Stages[1].Status != api.StageApproved || vw.calls.Load() != 1 {
		t.Fatalf("final approve by escalated boss1 = %+v, err=%v, commits=%d", final, err, vw.calls.Load())
	}

	// Verify overall expiry in RunEscalationSweep on a second request.
	reqExp, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp1", NodeID: "n1", InlineText: &text, ReviewerAccountIDs: []string{"peer1"},
		Actor: api.Actor{AccountID: "author"}, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	expSweep, err := st.RunEscalationSweep(t.Context(), reqExp.ExpiresAt+1000)
	if err != nil || expSweep.ExpiredCount != 1 {
		t.Fatalf("expiry sweep = %+v, err=%v", expSweep, err)
	}
	gotExp, err := st.Get(t.Context(), "sp1", reqExp.RequestID, api.Actor{AccountID: "author"})
	if err != nil || gotExp.Status != api.StatusExpired {
		t.Fatalf("expired request = %+v, err=%v", gotExp, err)
	}
}
