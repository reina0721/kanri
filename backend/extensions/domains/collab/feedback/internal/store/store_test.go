package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/api"
)

type stubClock struct{ now time.Time }

func (c *stubClock) Now() time.Time { return c.now }

type stubRuntimeCfg struct {
	values map[string]any
}

func (r stubRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != "collab.feedback" || len(r.values) == 0 {
		return nil, 0, false, nil
	}
	b, err := json.Marshal(r.values)
	return b, 1, true, err
}

type stubBlobs struct {
	blobs       map[string]BlobInfo
	quarantined map[string]bool
}

func (b stubBlobs) GetBlob(_ context.Context, sha256 string) (BlobInfo, bool, error) {
	if b.quarantined[sha256] {
		return BlobInfo{}, false, errors.New("blob upload was quarantined pending administrator review")
	}
	info, ok := b.blobs[sha256]
	return info, ok, nil
}

type stubGrants struct{}

func (stubGrants) IssuePreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/api/v1/storage/preview/" + in.SHA256[:8], Method: "GET", ExpiresAt: 9999999}, nil
}

func (stubGrants) IssueDownloadGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/api/v1/storage/download/" + in.SHA256[:8], Method: "GET", ExpiresAt: 9999999}, nil
}

type captureNotifs struct {
	items []NotifyInput
}

func (c *captureNotifs) Dispatch(_ context.Context, in NotifyInput) error {
	c.items = append(c.items, in)
	return nil
}

type stubPermHolders struct {
	ids []string
}

func (p stubPermHolders) AccountIDsWithPermission(_ context.Context, _ string, _ int) ([]string, error) {
	return p.ids, nil
}

func TestFeedbackLifecycleSecurityAndGC(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	clk := &stubClock{now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}

	goodPNG := strings.Repeat("a", 64)
	internalPNG := strings.Repeat("b", 64)
	hugePNG := strings.Repeat("c", 64)
	badEXE := strings.Repeat("d", 64)
	quarantinedHash := strings.Repeat("e", 64)

	blobs := stubBlobs{
		blobs: map[string]BlobInfo{
			goodPNG:     {SHA256: goodPNG, SizeBytes: 1024, MIMEType: "image/png"},
			internalPNG: {SHA256: internalPNG, SizeBytes: 2048, MIMEType: "image/png"},
			hugePNG:     {SHA256: hugePNG, SizeBytes: 25 * 1024 * 1024, MIMEType: "image/png"},
			badEXE:      {SHA256: badEXE, SizeBytes: 128, MIMEType: "application/x-msdownload"},
		},
		quarantined: map[string]bool{quarantinedHash: true},
	}
	notifs := &captureNotifs{}
	cfg := &stubRuntimeCfg{values: map[string]any{
		"maxSubmissionsPerHour": 2,
		"maxAttachmentSizeMb":   10,
		"retentionDays":         30,
	}}
	repo := New(Deps{
		Handle:        router.For(OwnerID),
		Blobs:         blobs,
		BlobGrants:    stubGrants{},
		Notifications: notifs,
		PermHolders:   stubPermHolders{ids: []string{"admin-1", "admin-2"}},
		RuntimeCfg:    cfg,
		Clock:         clk,
	})

	// 1. Attachment security rejections (oversized, disallowed MIME, quarantined).
	if _, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "bug",
		Title:             "Too big",
		Description:       "Should fail size check",
		Attachments:       []api.AttachmentInput{{BlobHash: hugePNG, Filename: "huge.png"}},
	}); !errors.Is(err, api.ErrAttachmentInvalid) {
		t.Fatalf("expected ErrAttachmentInvalid for oversized blob, got %v", err)
	}
	if _, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "bug",
		Title:             "Bad mime",
		Description:       "Should fail MIME check",
		Attachments:       []api.AttachmentInput{{BlobHash: badEXE, Filename: "evil.exe"}},
	}); !errors.Is(err, api.ErrAttachmentInvalid) {
		t.Fatalf("expected ErrAttachmentInvalid for exe blob, got %v", err)
	}
	if _, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "bug",
		Title:             "Quarantined",
		Description:       "Should fail quarantine check",
		Attachments:       []api.AttachmentInput{{BlobHash: quarantinedHash, Filename: "virus.png"}},
	}); !errors.Is(err, api.ErrAttachmentQuarantined) {
		t.Fatalf("expected ErrAttachmentQuarantined, got %v", err)
	}

	// 2. Valid submission strips query string from pageUrl and notifies admins.
	item1, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "bug",
		Priority:          "high",
		Title:             "Editor drop upload issue",
		Description:       "Drag and drop did not trigger overlay",
		Attachments:       []api.AttachmentInput{{BlobHash: goodPNG, Filename: "../secret/shot.png"}},
		ClientContext: &api.ClientContext{
			App:     "web",
			PageURL: "/s/space-1/node/n1?token=supersecret#top",
		},
	})
	if err != nil {
		t.Fatalf("CreateFeedback failed: %v", err)
	}
	if item1.TicketCode != "FB-0001" {
		t.Fatalf("expected FB-0001, got %q", item1.TicketCode)
	}
	if item1.ClientContext == nil || item1.ClientContext.PageURL != "/s/space-1/node/n1" {
		t.Fatalf("expected scrubbed pageUrl, got %+v", item1.ClientContext)
	}
	if len(item1.Attachments) != 1 || item1.Attachments[0].Filename != "shot.png" {
		t.Fatalf("expected sanitized filename shot.png, got %+v", item1.Attachments)
	}
	if len(notifs.items) != 2 {
		t.Fatalf("expected 2 admin notifications, got %d", len(notifs.items))
	}

	// 3. Hourly rate limit triggers on 3rd submission (limit=2).
	if _, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "feature",
		Title:             "Second ticket",
		Description:       "Still within hourly limit",
	}); err != nil {
		t.Fatalf("2nd CreateFeedback failed: %v", err)
	}
	if _, err := repo.CreateFeedback(ctx, api.CreateFeedbackInput{
		ReporterAccountID: "user-1",
		Category:          "feature",
		Title:             "Third ticket",
		Description:       "Exceeds hourly limit",
	}); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}

	// 4. Cross-user IDOR isolation returns ErrNotFound.
	if _, err := repo.GetMine(ctx, "user-2", item1.FeedbackID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user GetMine, got %v", err)
	}
	if _, err := repo.IssueUserAttachmentGrant(ctx, "user-2", item1.FeedbackID, goodPNG, "preview"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user attachment grant, got %v", err)
	}

	// 5. Internal note & attachment invisible to reporter, visible to admin; zero notification sent.
	beforeNotifs := len(notifs.items)
	if _, err := repo.AdminAddReply(ctx, api.AddReplyInput{
		FeedbackID:      item1.FeedbackID,
		AuthorAccountID: "admin-1",
		IsInternal:      true,
		Body:            "Internal triage note with debug dump",
		Attachments:     []api.AttachmentInput{{BlobHash: internalPNG, Filename: "internal.png"}},
	}); err != nil {
		t.Fatalf("AdminAddReply internal failed: %v", err)
	}
	if len(notifs.items) != beforeNotifs {
		t.Fatalf("internal note must not notify reporter")
	}
	mine, err := repo.GetMine(ctx, "user-1", item1.FeedbackID)
	if err != nil {
		t.Fatalf("GetMine failed: %v", err)
	}
	if len(mine.Replies) != 0 {
		t.Fatalf("reporter must not see internal notes, got %d", len(mine.Replies))
	}
	if _, err := repo.IssueUserAttachmentGrant(ctx, "user-1", item1.FeedbackID, internalPNG, "preview"); !errors.Is(err, api.ErrAttachmentNotFound) {
		t.Fatalf("reporter must not access internal attachment, got %v", err)
	}
	if grant, err := repo.IssueAdminAttachmentGrant(ctx, "admin-1", item1.FeedbackID, internalPNG, "preview"); err != nil || grant.URL == "" {
		t.Fatalf("admin should preview internal attachment, got %v %+v", err, grant)
	}

	// 6. Public admin reply notifies reporter; blobs.uses@1 tracks both hashes.
	if _, err := repo.AdminAddReply(ctx, api.AddReplyInput{
		FeedbackID:      item1.FeedbackID,
		AuthorAccountID: "admin-1",
		IsInternal:      false,
		Body:            "Fixed in next build",
	}); err != nil {
		t.Fatalf("AdminAddReply public failed: %v", err)
	}
	if len(notifs.items) != beforeNotifs+1 || notifs.items[len(notifs.items)-1].RecipientAccountID != "user-1" {
		t.Fatalf("expected public reply notification to user-1")
	}
	refs, err := repo.ReferencedBlobHashes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := refs[goodPNG]; !ok {
		t.Fatalf("expected goodPNG in ReferencedBlobHashes")
	}
	if _, ok := refs[internalPNG]; !ok {
		t.Fatalf("expected internalPNG in ReferencedBlobHashes")
	}

	// 7. Closed ticket blocks user follow-up replies; retention sweep removes expired closed tickets.
	closed := api.StatusClosed
	assignee := "admin-1"
	if _, err := repo.AdminUpdate(ctx, api.AdminUpdateInput{
		FeedbackID:        item1.FeedbackID,
		ActorAccountID:    "admin-1",
		Status:            &closed,
		AssigneeAccountID: &assignee,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddUserReply(ctx, "user-1", api.AddReplyInput{
		FeedbackID: item1.FeedbackID,
		Body:       "Cannot reply after close",
	}); !errors.Is(err, api.ErrClosed) {
		t.Fatalf("expected ErrClosed, got %v", err)
	}

	// 8. Account cleanup unassigns & scrubs clientContext.
	if err := repo.CleanupAccount(ctx, "user-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CleanupAccount(ctx, "admin-1"); err != nil {
		t.Fatal(err)
	}
	afterClean, err := repo.AdminGet(ctx, item1.FeedbackID)
	if err != nil {
		t.Fatal(err)
	}
	if afterClean.Item.AssigneeAccountID != "" || afterClean.Item.ClientContext != nil {
		t.Fatalf("expected assignee cleared and clientContext scrubbed, got %+v", afterClean.Item)
	}

	// 9. Retention sweep removes closed ticket older than 30 days.
	futureNow := clk.now.Add(35 * 24 * time.Hour).UnixMilli()
	sweep, err := repo.RunRetentionSweep(ctx, futureNow)
	if err != nil {
		t.Fatal(err)
	}
	if sweep.DeletedTickets != 1 || sweep.DeletedReplies != 2 {
		t.Fatalf("expected 1 deleted ticket and 2 replies, got %+v", sweep)
	}
}
