package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/api"
)

type stubClock struct{ now time.Time }

func (c *stubClock) Now() time.Time { return c.now }

type stubNodeLookup struct {
	spaces map[string]SpaceMeta
	nodes  map[string]NodeMeta
}

func (l stubNodeLookup) LookupSpace(_ context.Context, spaceID string) (bool, error) {
	m, ok := l.spaces[spaceID]
	return ok && m.Exists, nil
}

func (l stubNodeLookup) LookupNode(_ context.Context, spaceID, nodeID string) (NodeMeta, error) {
	m, ok := l.nodes[spaceID+":"+nodeID]
	if !ok {
		return NodeMeta{}, nil
	}
	return m, nil
}

func (l stubNodeLookup) LookupSpaceMeta(_ context.Context, spaceID string) (SpaceMeta, error) {
	m, ok := l.spaces[spaceID]
	if !ok {
		return SpaceMeta{}, nil
	}
	return m, nil
}

type stubMetadata struct {
	nodes map[string]NodeDetail
}

func (m stubMetadata) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return m.nodes[spaceID+":"+nodeID], nil
}

func (m stubMetadata) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Product Wiki"}, nil
}

type stubACL struct {
	caps map[string][]string // key: accountID:spaceID
}

func (a stubACL) Evaluate(_ context.Context, in EvaluateInput) (Decision, error) {
	if in.SuperAdmin {
		return Decision{Capabilities: []string{"browse", "preview", "download", "edit", "manage_acl"}}, nil
	}
	return Decision{Capabilities: a.caps[in.AccountID+":"+in.SpaceID]}, nil
}

type stubGranter struct {
	managers map[string][]string
	grants   []GrantUserAccessInput
}

func (g *stubGranter) GrantUserAccess(_ context.Context, in GrantUserAccessInput) (string, error) {
	g.grants = append(g.grants, in)
	return "rule_granted_1", nil
}

func (g *stubGranter) ListSpaceManagers(_ context.Context, spaceID string) ([]string, error) {
	return g.managers[spaceID], nil
}

type captureNotifs struct {
	items []NotifyInput
}

func (c *captureNotifs) Dispatch(_ context.Context, in NotifyInput) error {
	c.items = append(c.items, in)
	return nil
}

type captureRealtime struct {
	events []string
	users  []string
}

func (r *captureRealtime) PublishRoom(_ context.Context, _, _ string, _ []byte) error { return nil }

func (r *captureRealtime) PublishUser(_ context.Context, accountID, event string, _ []byte) error {
	r.users = append(r.users, accountID)
	r.events = append(r.events, event)
	return nil
}

func newTestStore(t *testing.T) (*Store, *stubClock, *stubGranter, *captureNotifs, *captureRealtime) {
	t.Helper()
	ms := memstore.New("data")
	router := memstore.NewRouter(ms, nil)
	handle := router.For(OwnerID)
	clk := &stubClock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	granter := &stubGranter{
		managers: map[string][]string{"sp1": {"mgr1"}},
	}
	notifs := &captureNotifs{}
	rt := &captureRealtime{}
	st := New(Deps{
		Handle: handle,
		NodeLookup: stubNodeLookup{
			spaces: map[string]SpaceMeta{
				"sp1": {Exists: true, SpaceID: "sp1", Slug: "product", Name: "Product Wiki", OwnerAccountID: "owner1"},
			},
			nodes: map[string]NodeMeta{
				"sp1:n1": {Exists: true, SpaceID: "sp1", NodeID: "n1", Kind: "file", AncestorIDs: []string{"dir1"}},
			},
		},
		Metadata: stubMetadata{
			nodes: map[string]NodeDetail{
				"sp1:n1": {Exists: true, SpaceID: "sp1", NodeID: "n1", Name: "Q4 Roadmap.md", Kind: "file", AncestorIDs: []string{"dir1"}},
			},
		},
		ACL: stubACL{
			caps: map[string][]string{
				"mgr1:sp1":   {"browse", "preview", "manage_acl"},
				"owner1:sp1": {"browse", "preview", "manage_acl"},
				"reader:sp1": {"browse", "preview"},
				"guest:sp1":  {},
			},
		},
		RuleGranter:   granter,
		Notifications: notifs,
		Realtime:      rt,
		Clock:         clk,
	})
	return st, clk, granter, notifs, rt
}

func TestAccessRequestLifecycleAndNegativeControls(t *testing.T) {
	ctx := context.Background()
	st, clk, granter, notifs, rt := newTestStore(t)

	// Negative control: empty actor rejected (anonymous cannot probe or enumerate)
	if _, err := st.ProbeTarget(ctx, "", false, "sp1", "n1"); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for anonymous probe, got %v", err)
	}

	// Negative control: nonexistent target returns ErrNotFound
	if _, err := st.ProbeTarget(ctx, "guest", false, "sp-missing", ""); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing space, got %v", err)
	}

	// Probe existing node by authenticated user without access (anti-enumeration: private names & exact approver count redacted)
	probe, err := st.ProbeTarget(ctx, "guest", false, "sp1", "n1")
	if err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if probe.HasPreviewAccess || !probe.CanRequest || probe.ApproverCount != 1 || probe.TargetName != "" || probe.SpaceName != "" {
		t.Fatalf("expected redacted probe for unauthorized caller, got %+v", probe)
	}

	// Negative control: reader already has viewer access
	if _, err := st.CreateRequest(ctx, api.CreateRequestInput{
		RequesterAccountID: "reader",
		SpaceID:            "sp1",
		NodeID:             "n1",
		RequestedTier:      api.TierViewer,
	}); !errors.Is(err, api.ErrAlreadyHasAccess) {
		t.Fatalf("expected ErrAlreadyHasAccess, got %v", err)
	}

	// Create editor request for guest
	created, err := st.CreateRequest(ctx, api.CreateRequestInput{
		RequesterAccountID: "guest",
		SpaceID:            "sp1",
		NodeID:             "n1",
		RequestedTier:      api.TierEditor,
		Reason:             "Need to update Q4 milestones",
	})
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	if created.Status != api.StatusPending || len(created.ApproverAccountIDs) != 2 {
		t.Fatalf("unexpected created request: %+v", created)
	}
	if len(notifs.items) != 2 {
		t.Fatalf("expected 2 approver notifications, got %d", len(notifs.items))
	}

	// Negative control: duplicate pending request rejected
	if _, err := st.CreateRequest(ctx, api.CreateRequestInput{
		RequesterAccountID: "guest",
		SpaceID:            "sp1",
		NodeID:             "n1",
		RequestedTier:      api.TierViewer,
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate pending request, got %v", err)
	}

	// Remind works once, then enforces 1h cooldown
	reminded, err := st.RemindRequest(ctx, "guest", created.RequestID)
	if err != nil || reminded.RemindCount != 1 {
		t.Fatalf("first remind failed: %+v err=%v", reminded, err)
	}
	if _, err := st.RemindRequest(ctx, "guest", created.RequestID); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on immediate second remind, got %v", err)
	}
	clk.now = clk.now.Add(61 * time.Minute)
	if _, err := st.RemindRequest(ctx, "guest", created.RequestID); err != nil {
		t.Fatalf("remind after cooldown failed: %v", err)
	}

	// Negative control: unauthorized user cannot approve
	if _, err := st.ApproveRequest(ctx, api.ApproveRequestInput{
		RequestID:         created.RequestID,
		ReviewerAccountID: "reader",
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-manager approve, got %v", err)
	}

	// Negative control: requester cannot self-approve
	if _, err := st.ApproveRequest(ctx, api.ApproveRequestInput{
		RequestID:         created.RequestID,
		ReviewerAccountID: "guest",
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for self-approve, got %v", err)
	}

	// Manager sees request in review inbox
	inbox, err := st.ListInbox(ctx, "mgr1", false, api.ListInboxFilter{Scope: api.ScopeReview, Status: api.StatusPending})
	if err != nil || inbox.Total != 1 {
		t.Fatalf("expected 1 review item for mgr1, got total=%d err=%v", inbox.Total, err)
	}

	// Manager approves with downgraded tier (download) and 7-day expiry
	exp := clk.now.Add(7 * 24 * time.Hour).UnixMilli()
	approved, err := st.ApproveRequest(ctx, api.ApproveRequestInput{
		RequestID:         created.RequestID,
		ReviewerAccountID: "mgr1",
		GrantedTier:       api.TierDownload,
		ExpiresAt:         &exp,
		ReviewNote:        "Granted temporary download access",
	})
	if err != nil {
		t.Fatalf("approve request: %v", err)
	}
	if approved.Status != api.StatusApproved || approved.GrantedTier != api.TierDownload || approved.GrantedRuleID != "rule_granted_1" {
		t.Fatalf("unexpected approved state: %+v", approved)
	}
	if len(granter.grants) != 1 || granter.grants[0].UserAccountID != "guest" || len(granter.grants[0].Capabilities) != 3 {
		t.Fatalf("unexpected ACL grant call: %+v", granter.grants)
	}
	// Realtime approval event pushed to requester for auto-unlock
	foundApprovedPush := false
	for i, ev := range rt.events {
		if ev == "access_request.approved" && rt.users[i] == "guest" {
			foundApprovedPush = true
		}
	}
	if !foundApprovedPush {
		t.Fatalf("expected access_request.approved realtime event for guest, got %v / %v", rt.events, rt.users)
	}

	// Negative control: cannot approve or reject again once resolved
	if _, err := st.RejectRequest(ctx, api.RejectRequestInput{
		RequestID:         created.RequestID,
		ReviewerAccountID: "mgr1",
	}); !errors.Is(err, api.ErrAlreadyResolved) {
		t.Fatalf("expected ErrAlreadyResolved, got %v", err)
	}
}
