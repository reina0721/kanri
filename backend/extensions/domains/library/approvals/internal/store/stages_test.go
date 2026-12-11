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
		RuntimeCfg:    rawCfgJSON(`{"enabled":true,"enforceDesignatedReviewers":true,"allowStageDelegation":true,"maxStages":5,"defaultStageSlaHours":24,"escalationTargetMode":"team_manager"}`),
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

type richStubMeta struct {
	spaces     map[string]string
	nodes      map[string]NodeDetail
	batchCalls int
}

func (m *richStubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	if d, ok := m.nodes[spaceID+":"+nodeID]; ok {
		return d, nil
	}
	return NodeDetail{Exists: false}, nil
}

func (m *richStubMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	if nm, ok := m.spaces[spaceID]; ok {
		return SpaceBrief{Exists: true, SpaceID: spaceID, Name: nm}, nil
	}
	return SpaceBrief{Exists: false}, nil
}

func (m *richStubMeta) BatchNodeDetails(_ context.Context, spaceID string, nodeIDs []string) (map[string]NodeDetail, error) {
	m.batchCalls++
	out := make(map[string]NodeDetail, len(nodeIDs))
	for _, nid := range nodeIDs {
		if d, ok := m.nodes[spaceID+":"+nid]; ok {
			out[nid] = d
		}
	}
	return out, nil
}

type richStubBlobs struct {
	contents map[string]string
}

func (b *richStubBlobs) GetBlob(_ context.Context, sha string) (BlobInfo, bool, error) {
	c, ok := b.contents[sha]
	if !ok {
		return BlobInfo{}, false, nil
	}
	return BlobInfo{SHA256: sha, SizeBytes: int64(len(c)), MIMEType: "text/markdown"}, true, nil
}

func (b *richStubBlobs) PutBytes(_ context.Context, data []byte, mt, _ string, now int64) (BlobInfo, error) {
	if b.contents == nil {
		b.contents = map[string]string{}
	}
	sha := "sha-" + string(rune('a'+len(b.contents)))
	b.contents[sha] = string(data)
	return BlobInfo{SHA256: sha, SizeBytes: int64(len(data)), MIMEType: mt, CreatedAt: now}, nil
}

func (b *richStubBlobs) ReadBounded(_ context.Context, sha string, _ int64) ([]byte, BlobInfo, error) {
	c, ok := b.contents[sha]
	if !ok {
		return nil, BlobInfo{}, errors.New("missing blob")
	}
	return []byte(c), BlobInfo{SHA256: sha, SizeBytes: int64(len(c))}, nil
}

func TestApprovalsDelegationPolicyAndAdminOverride(t *testing.T) {
	db := memstore.New("approvals-delegate-policy")
	vw := &stubApprovalVersionWriter{}
	notify := &captureNotify{}
	acl := stubManagersACL{
		caps: map[string][]string{
			"author":    {capBrowse, capEdit},
			"rev1":      {capBrowse},
			"delegate1": {capBrowse},
			"manager1":  {capBrowse, capManageACL},
			"outsider":  {},
		},
	}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
		Notifications: notify,
		RuntimeCfg:    rawCfgJSON(`{"enabled":true,"allowStageDelegation":false}`),
	})

	now := int64(1_700_000_000_000)
	text := "policy test"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:            "sp1",
		NodeID:             "n1",
		InlineText:         &text,
		Title:              "Policy Doc",
		ReviewerAccountIDs: []string{"rev1"},
		Actor:              api.Actor{AccountID: "author"},
		Now:                now,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Negative control: user-facing Delegate MUST fail with ErrDelegationDisabled when allowStageDelegation=false.
	if _, err := st.Delegate(t.Context(), api.DelegateInput{
		SpaceID: "sp1", RequestID: req.RequestID, ToAccountID: "delegate1", Reason: "OOO",
		Actor: api.Actor{AccountID: "rev1"}, Now: now + 1000,
	}); !errors.Is(err, api.ErrDelegationDisabled) {
		t.Fatalf("user Delegate when disabled = %v, want ErrDelegationDisabled", err)
	}
	if _, err := st.Delegate(t.Context(), api.DelegateInput{
		SpaceID: "sp1", RequestID: req.RequestID, ToAccountID: "delegate1", Reason: "manager reassign",
		Actor: api.Actor{AccountID: "manager1"}, Now: now + 1500,
	}); !errors.Is(err, api.ErrDelegationDisabled) {
		t.Fatalf("space manager Delegate when disabled = %v, want ErrDelegationDisabled", err)
	}

	// Negative controls on AdminDelegate: self-approval and outsider still rejected.
	if _, err := st.AdminDelegate(t.Context(), api.DelegateInput{
		RequestID: req.RequestID, ToAccountID: "author", Reason: "self",
		Actor: api.Actor{AccountID: "sysadmin"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrSelfApproval) {
		t.Fatalf("AdminDelegate to submitter = %v, want ErrSelfApproval", err)
	}
	if _, err := st.AdminDelegate(t.Context(), api.DelegateInput{
		RequestID: req.RequestID, ToAccountID: "outsider", Reason: "no access",
		Actor: api.Actor{AccountID: "sysadmin"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("AdminDelegate to outsider = %v, want ErrForbidden", err)
	}

	// AdminDelegate bypasses allowStageDelegation=false, records delegation trail, and notifies delegate1.
	reassigned, err := st.AdminDelegate(t.Context(), api.DelegateInput{
		RequestID: req.RequestID, FromAccountID: "rev1", ToAccountID: "delegate1", Reason: "Admin SLA intervention",
		Actor: api.Actor{AccountID: "sysadmin"}, Now: now + 3000,
	})
	if err != nil {
		t.Fatalf("AdminDelegate failed: %v", err)
	}
	if !slices.Contains(reassigned.ReviewerAccountIDs, "delegate1") || slices.Contains(reassigned.ReviewerAccountIDs, "rev1") {
		t.Fatalf("unexpected reviewers after AdminDelegate: %v", reassigned.ReviewerAccountIDs)
	}
	if len(reassigned.Stages) != 1 || len(reassigned.Stages[0].Delegations) != 1 {
		t.Fatalf("expected 1 delegation record, got stages=%+v", reassigned.Stages)
	}
	dl := reassigned.Stages[0].Delegations[0]
	if dl.FromAccountID != "rev1" || dl.ToAccountID != "delegate1" || dl.DelegatedBy != "sysadmin" || dl.Reason != "Admin SLA intervention" {
		t.Fatalf("unexpected delegation record: %+v", dl)
	}

	var notifiedDelegate bool
	for _, n := range notify.items {
		if n.Kind == "approval.delegated" && n.RecipientAccountID == "delegate1" && n.ActorAccountID == "sysadmin" && n.ResourceID == req.RequestID {
			notifiedDelegate = true
		}
	}
	if !notifiedDelegate {
		t.Fatalf("expected approval.delegated notification to delegate1, got %+v", notify.items)
	}
}

func TestApprovalsRemindNotificationAndCooldown(t *testing.T) {
	db := memstore.New("approvals-remind")
	vw := &stubApprovalVersionWriter{}
	notify := &captureNotify{}
	acl := stubManagersACL{
		caps: map[string][]string{
			"author":   {capBrowse, capEdit},
			"rev1":     {capBrowse},
			"rev2":     {capBrowse},
			"manager1": {capBrowse, capManageACL},
			"outsider": {},
		},
	}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
		Notifications: notify,
		RuntimeCfg:    rawCfgJSON(`{"enabled":true,"remindCooldownMinutes":30}`),
	})

	now := int64(1_700_000_000_000)
	text := "urgent policy"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:            "sp1",
		NodeID:             "n1",
		InlineText:         &text,
		Title:              "Urgent SOP",
		ReviewerAccountIDs: []string{"rev1", "rev2"},
		RequiredApprovals:  2,
		Actor:              api.Actor{AccountID: "author"},
		Now:                now,
	})
	if err != nil {
		t.Fatal(err)
	}
	// rev1 votes so only rev2 remains pending on active stage.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "rev1"}, Now: now + 1000,
	}); err != nil {
		t.Fatal(err)
	}
	notify.mu.Lock()
	notify.items = nil
	notify.mu.Unlock()

	// Negative control: designated reviewer without manage_acl and outsider cannot remind.
	if _, err := st.Remind(t.Context(), api.RemindInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "rev2"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("reviewer Remind = %v, want ErrForbidden", err)
	}
	if _, err := st.Remind(t.Context(), api.RemindInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "outsider"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("outsider Remind = %v, want ErrForbidden", err)
	}

	// Submitter reminds: updates lastRemindedAt & remindCount, notifies ONLY pending rev2 (NOT rev1).
	t1 := now + 5000
	rem1, err := st.Remind(t.Context(), api.RemindInput{
		SpaceID: "sp1", RequestID: req.RequestID, Note: "Please review today",
		Actor: api.Actor{AccountID: "author"}, Now: t1,
	})
	if err != nil {
		t.Fatalf("submitter Remind failed: %v", err)
	}
	if rem1.LastRemindedAt != t1 || rem1.RemindCount != 1 {
		t.Fatalf("unexpected remind state: lastRemindedAt=%d remindCount=%d", rem1.LastRemindedAt, rem1.RemindCount)
	}
	if len(notify.items) != 1 || notify.items[0].Kind != "approval.reminded" || notify.items[0].RecipientAccountID != "rev2" || notify.items[0].Body != "Please review today" {
		t.Fatalf("expected 1 approval.reminded to rev2 only, got %+v", notify.items)
	}

	// Negative control: reminding again 10 minutes later (cooldown=30m) returns ErrRemindCooldown with retryAfterSeconds=1200.
	tWithin := t1 + 10*60*1000
	_, err = st.Remind(t.Context(), api.RemindInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "manager1"}, Now: tWithin,
	})
	if !errors.Is(err, api.ErrRemindCooldown) {
		t.Fatalf("Remind within cooldown = %v, want ErrRemindCooldown", err)
	}
	var coolErr api.RemindCooldownError
	if !errors.As(err, &coolErr) || coolErr.RetryAfterSeconds != 1200 {
		t.Fatalf("expected RetryAfterSeconds=1200, got %+v", coolErr)
	}
	// AdminRemind within cooldown is ALSO guarded by remindCooldownMinutes.
	if _, err := st.AdminRemind(t.Context(), api.RemindInput{
		RequestID: req.RequestID, Actor: api.Actor{AccountID: "sysadmin"}, Now: tWithin,
	}); !errors.Is(err, api.ErrRemindCooldown) {
		t.Fatalf("AdminRemind within cooldown = %v, want ErrRemindCooldown", err)
	}
	if len(notify.items) != 1 {
		t.Fatalf("cooldown violation must not dispatch notifications, got %d", len(notify.items))
	}

	// After 30 minutes cooldown expires, AdminRemind succeeds and increments remindCount to 2.
	t2 := t1 + 30*60*1000
	rem2, err := st.AdminRemind(t.Context(), api.RemindInput{
		RequestID: req.RequestID, Note: "Admin escalation nudge", Actor: api.Actor{AccountID: "sysadmin"}, Now: t2,
	})
	if err != nil {
		t.Fatalf("AdminRemind after cooldown failed: %v", err)
	}
	if rem2.LastRemindedAt != t2 || rem2.RemindCount != 2 {
		t.Fatalf("unexpected remind state after AdminRemind: lastRemindedAt=%d remindCount=%d", rem2.LastRemindedAt, rem2.RemindCount)
	}
	if len(notify.items) != 2 || notify.items[1].Kind != "approval.reminded" || notify.items[1].RecipientAccountID != "rev2" {
		t.Fatalf("expected second approval.reminded notification, got %+v", notify.items)
	}

	// Space manager can also remind after cooldown.
	t3 := t2 + 30*60*1000
	rem3, err := st.Remind(t.Context(), api.RemindInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "manager1"}, Now: t3,
	})
	if err != nil || rem3.RemindCount != 3 {
		t.Fatalf("manager Remind after cooldown = %+v, err=%v", rem3, err)
	}

	// Once approved, reminding returns ErrAlreadyDecided.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "rev2"}, Now: t3 + 1000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AdminRemind(t.Context(), api.RemindInput{
		RequestID: req.RequestID, Actor: api.Actor{AccountID: "sysadmin"}, Now: t3 + 60*60*1000,
	}); !errors.Is(err, api.ErrAlreadyDecided) {
		t.Fatalf("Remind on approved request = %v, want ErrAlreadyDecided", err)
	}
}

func TestApprovalsAdminListFilteringHydrationAndDiff(t *testing.T) {
	db := memstore.New("approvals-admin-list")
	vw := &stubApprovalVersionWriter{}
	blobs := &richStubBlobs{contents: map[string]string{
		"old-blob-1": "line1\nline2\n",
	}}
	meta := &richStubMeta{
		spaces: map[string]string{
			"sp1": "Engineering Docs",
			"sp2": "Legal Vault",
		},
		nodes: map[string]NodeDetail{
			"sp1:n1": {Exists: true, SpaceID: "sp1", NodeID: "n1", Name: "Architecture RFC.md", BlobHash: "old-blob-1", CurrentVersionNo: 1},
			"sp2:n2": {Exists: true, SpaceID: "sp2", NodeID: "n2", Name: "Vendor MSA.md", CurrentVersionNo: 1},
		},
	}
	acl := stubManagersACL{
		caps: map[string][]string{
			"author1": {capBrowse, capEdit, capCreate},
			"author2": {capBrowse, capEdit, capCreate},
			"rev1":    {capBrowse},
			"rev2":    {capBrowse},
			"mgr1":    {capBrowse, capManageACL},
		},
		managers: map[string][]string{
			"sp1": {"mgr1"},
		},
	}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      meta,
		Blobs:         blobs,
		VersionWriter: vw,
	})

	now := int64(1_700_000_000_000)
	draft1 := "line1\nline2-updated\nline3\n"
	draft2 := "msa draft"
	draft3 := "new guide"

	// 1) sp1: escalated & overdue pending (SLA=2h)
	r1, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp1", NodeID: "n1", InlineText: &draft1, Title: "RFC v2",
		Stages: []api.StageSpec{{Name: "Tech Review", ReviewerAccountIDs: []string{"rev1"}, RequiredApprovals: 1, SLAHours: 2}},
		Actor:  api.Actor{AccountID: "author1"}, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Escalate r1 at +3h.
	if res, err := st.RunEscalationSweep(t.Context(), now+3*3600*1000); err != nil || res.EscalatedCount != 1 {
		t.Fatalf("RunEscalationSweep = %+v, err=%v", res, err)
	}

	// 2) sp1: fresh pending (not overdue, not escalated), new file without NodeID (TargetName fallback)
	r2, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp1", TargetName: "New Guide.md", InlineText: &draft3, Title: "Onboarding Guide",
		Stages: []api.StageSpec{{Name: "Doc Review", ReviewerAccountIDs: []string{"rev2"}, RequiredApprovals: 1, SLAHours: 24}},
		Actor:  api.Actor{AccountID: "author1"}, Now: now + 3*3600*1000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3) sp2: overdue pending (SLA=1h) but NOT escalated
	r3, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp2", NodeID: "n2", InlineText: &draft2, Title: "MSA Amendment",
		Stages: []api.StageSpec{{Name: "Legal", ReviewerAccountIDs: []string{"rev2"}, RequiredApprovals: 1, SLAHours: 1}},
		Actor:  api.Actor{AccountID: "author2"}, Now: now + 1*3600*1000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4) sp2: approved request
	r4, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp2", NodeID: "n2", InlineText: &draft2, Title: "Signed NDA",
		Stages: []api.StageSpec{{Name: "Legal", ReviewerAccountIDs: []string{"rev1"}, RequiredApprovals: 1, SLAHours: 1}},
		Actor:  api.Actor{AccountID: "author2"}, Now: now + 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp2", RequestID: r4.RequestID, Actor: api.Actor{AccountID: "rev1"}, Now: now + 1000,
	}); err != nil {
		t.Fatal(err)
	}

	checkNow := now + 4*3600*1000

	// All requests with hydration & batch reader verification.
	all, total, err := st.AdminList(t.Context(), api.AdminListFilter{Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || total != 4 || len(all) != 4 {
		t.Fatalf("AdminList all = len=%d total=%d err=%v", len(all), total, err)
	}
	if meta.batchCalls == 0 {
		t.Fatal("expected BatchNodeDetails to be used for bounded hydration")
	}
	byID := map[string]api.Request{}
	for _, it := range all {
		byID[it.RequestID] = it
	}
	if byID[r1.RequestID].SpaceName != "Engineering Docs" || byID[r1.RequestID].NodeName != "Architecture RFC.md" {
		t.Fatalf("r1 hydration mismatch: spaceName=%q nodeName=%q", byID[r1.RequestID].SpaceName, byID[r1.RequestID].NodeName)
	}
	if byID[r2.RequestID].SpaceName != "Engineering Docs" || byID[r2.RequestID].NodeName != "New Guide.md" {
		t.Fatalf("r2 hydration fallback mismatch: spaceName=%q nodeName=%q", byID[r2.RequestID].SpaceName, byID[r2.RequestID].NodeName)
	}
	if byID[r3.RequestID].SpaceName != "Legal Vault" || byID[r3.RequestID].NodeName != "Vendor MSA.md" {
		t.Fatalf("r3 hydration mismatch: spaceName=%q nodeName=%q", byID[r3.RequestID].SpaceName, byID[r3.RequestID].NodeName)
	}

	// Filter: overdueOnly=true -> r1 and r3 only (excludes fresh r2 and approved r4).
	overdue, overTotal, err := st.AdminList(t.Context(), api.AdminListFilter{OverdueOnly: true, Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || overTotal != 2 || len(overdue) != 2 {
		t.Fatalf("AdminList overdueOnly = len=%d total=%d err=%v", len(overdue), overTotal, err)
	}
	if overdue[0].RequestID != r3.RequestID || overdue[1].RequestID != r1.RequestID {
		t.Fatalf("unexpected overdue items: %s, %s", overdue[0].RequestID, overdue[1].RequestID)
	}

	// Filter: escalatedOnly=true -> r1 only.
	esc, escTotal, err := st.AdminList(t.Context(), api.AdminListFilter{EscalatedOnly: true, Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || escTotal != 1 || len(esc) != 1 || esc[0].RequestID != r1.RequestID {
		t.Fatalf("AdminList escalatedOnly = %+v total=%d err=%v", esc, escTotal, err)
	}

	// Filter: spaceId=sp2 + status=approved -> r4 only.
	sp2App, sp2Total, err := st.AdminList(t.Context(), api.AdminListFilter{SpaceID: "sp2", Status: api.StatusApproved, Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || sp2Total != 1 || len(sp2App) != 1 || sp2App[0].RequestID != r4.RequestID {
		t.Fatalf("AdminList sp2+approved = %+v total=%d err=%v", sp2App, sp2Total, err)
	}

	// Filter: reviewerAccountId=mgr1 (escalated reviewer!) -> r1.
	byRev, revTotal, err := st.AdminList(t.Context(), api.AdminListFilter{ReviewerAccountID: "mgr1", Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || revTotal != 1 || len(byRev) != 1 || byRev[0].RequestID != r1.RequestID {
		t.Fatalf("AdminList reviewer=mgr1 = %+v total=%d err=%v", byRev, revTotal, err)
	}

	// Filter: submitterAccountId=author2 -> r3 and r4.
	bySub, subTotal, err := st.AdminList(t.Context(), api.AdminListFilter{SubmitterAccountID: "author2", Page: 1, PageSize: 20, Now: checkNow})
	if err != nil || subTotal != 2 || len(bySub) != 2 {
		t.Fatalf("AdminList submitter=author2 = len=%d total=%d err=%v", len(bySub), subTotal, err)
	}

	// AdminDiff by requestId alone (no spaceId, no space ACL check).
	diff, err := st.AdminDiff(t.Context(), r1.RequestID)
	if err != nil || diff.RequestID != r1.RequestID || len(diff.Lines) == 0 {
		t.Fatalf("AdminDiff = %+v, err=%v", diff, err)
	}
	if _, err := st.AdminDiff(t.Context(), "missing-req"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("AdminDiff missing = %v, want ErrNotFound", err)
	}
}
