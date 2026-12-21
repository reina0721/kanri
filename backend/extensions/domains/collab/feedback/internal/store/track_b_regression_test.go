package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/api"
)

type captureFeedbackEvents struct {
	mu     sync.Mutex
	events []domainevents.Event
}

func (c *captureFeedbackEvents) Publish(_ context.Context, evt domainevents.Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, evt)
	return nil
}

func (c *captureFeedbackEvents) count(typ string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, e := range c.events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func TestFeedbackUnassignedBulkReopenEventsAndRetention(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	clk := &stubClock{now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	notifs := &captureNotifs{}
	evts := &captureFeedbackEvents{}
	cfg := &stubRuntimeCfg{values: map[string]any{
		"adminBulkMaxItems":        10,
		"notifyUserOnStatusChange": true,
		"retentionDays":            30,
	}}
	repo := New(Deps{
		Handle:        router.For(OwnerID),
		Notifications: notifs,
		Events:        evts,
		RuntimeCfg:    cfg,
		Clock:         clk,
	})

	item1, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1", Category: "bug", Title: "Bug 1", Description: "First bug",
	})
	if err != nil {
		t.Fatal(err)
	}
	item2, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-2", Category: "feature", Title: "Feature 2", Description: "Second item",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Both unassigned initially.
	sum, err := repo.AdminSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 2 || sum.Unassigned != 2 {
		t.Fatalf("AdminSummary initial = %+v, want total=2 unassigned=2", sum)
	}

	// Assign item1, resolve, then close.
	assignee := "admin-1"
	stResolved := api.StatusResolved
	if _, err := repo.AdminUpdate(ctx, api.AdminUpdateInput{
		FeedbackID: item1.FeedbackID, ActorAccountID: "admin-1", AssigneeAccountID: &assignee, Status: &stResolved,
	}); err != nil {
		t.Fatal(err)
	}
	stClosed := api.StatusClosed
	if _, err := repo.AdminUpdate(ctx, api.AdminUpdateInput{
		FeedbackID: item1.FeedbackID, ActorAccountID: "admin-1", Status: &stClosed,
	}); err != nil {
		t.Fatal(err)
	}

	sum, err = repo.AdminSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Unassigned != 1 || sum.Closed != 1 {
		t.Fatalf("AdminSummary after assign+close = %+v, want unassigned=1 closed=1", sum)
	}

	// Bulk reopen item1 back to open must unset BOTH closedAt AND resolvedAt, emit event & notify.
	notifsBefore := len(notifs.items)
	stOpen := api.StatusOpen
	bulkRes, err := repo.AdminBulk(ctx, api.BulkFeedbackInput{
		ActorAccountID: "admin-1",
		FeedbackIDs:    []string{item1.FeedbackID},
		Action:         "update",
		Status:         &stOpen,
	})
	if err != nil || bulkRes.Affected != 1 {
		t.Fatalf("AdminBulk reopen = (%+v, %v)", bulkRes, err)
	}
	det, err := repo.AdminGet(ctx, item1.FeedbackID)
	if err != nil {
		t.Fatal(err)
	}
	if det.Item.ClosedAt != nil || det.Item.ResolvedAt != nil {
		t.Fatalf("expected closedAt and resolvedAt unset after bulk reopen, got closedAt=%v resolvedAt=%v", det.Item.ClosedAt, det.Item.ResolvedAt)
	}
	if len(notifs.items) <= notifsBefore {
		t.Fatalf("expected reporter notification on bulk status change")
	}

	// Enforce adminBulkMaxItems = 10.
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = item1.FeedbackID
	}
	if _, err := repo.AdminBulk(ctx, api.BulkFeedbackInput{
		ActorAccountID: "admin-1", FeedbackIDs: tooMany, Action: "update", Status: &stOpen,
	}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput exceeding adminBulkMaxItems, got %v", err)
	}

	// AdminDelete emits feedback.deleted.
	if err := repo.AdminDelete(ctx, item2.FeedbackID); err != nil {
		t.Fatal(err)
	}
	if evts.count("feedback.deleted") != 1 {
		t.Fatalf("expected 1 feedback.deleted event, got %d", evts.count("feedback.deleted"))
	}
}
