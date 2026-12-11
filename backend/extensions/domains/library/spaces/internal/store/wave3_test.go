package store

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

type memBlobs struct {
	mu    sync.Mutex
	items map[string][]byte
	mimes map[string]string
}

func newMemBlobs() *memBlobs {
	return &memBlobs{
		items: make(map[string][]byte),
		mimes: make(map[string]string),
	}
}

func (b *memBlobs) StatBlobs(_ context.Context, hashes []string) (map[string]BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]BlobInfo, len(hashes))
	for _, h := range hashes {
		if raw, ok := b.items[h]; ok {
			out[h] = BlobInfo{SHA256: h, SizeBytes: int64(len(raw)), MIMEType: b.mimes[h]}
		}
	}
	return out, nil
}

func (b *memBlobs) GetBlob(_ context.Context, hash string) (BlobInfo, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, ok := b.items[hash]
	if !ok {
		return BlobInfo{}, false, nil
	}
	return BlobInfo{SHA256: hash, SizeBytes: int64(len(raw)), MIMEType: b.mimes[hash]}, true, nil
}

func (b *memBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := append([]byte(nil), data...)
	b.items[hash] = cp
	if mimeType == "" {
		mimeType = "text/markdown"
	}
	b.mimes[hash] = mimeType
	return BlobInfo{SHA256: hash, SizeBytes: int64(len(cp)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b *memBlobs) ReadBounded(_ context.Context, hash string, maxBytes int64) ([]byte, BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, ok := b.items[hash]
	if !ok {
		return nil, BlobInfo{}, api.ErrBlobMissing
	}
	if maxBytes > 0 && int64(len(raw)) > maxBytes {
		return nil, BlobInfo{}, api.ErrContentTooLarge
	}
	return append([]byte(nil), raw...), BlobInfo{SHA256: hash, SizeBytes: int64(len(raw)), MIMEType: b.mimes[hash]}, nil
}

func (b *memBlobs) OpenBlob(_ context.Context, hash string) (io.ReadCloser, BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, ok := b.items[hash]
	if !ok {
		return nil, BlobInfo{}, api.ErrBlobMissing
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), raw...))),
		BlobInfo{SHA256: hash, SizeBytes: int64(len(raw)), MIMEType: b.mimes[hash]}, nil
}

type stubACL struct {
	mu       sync.Mutex
	spaceIDs []string
	nodeCaps map[string][]string
}

func newStubACL() *stubACL {
	return &stubACL{nodeCaps: make(map[string][]string)}
}

func (a *stubACL) defaultCaps() []string {
	return []string{capBrowse, capPreview, capDownload, capCreate, capEdit, capRenameMove, capDelete, capHistoryView, capHistoryRestore, capSyncPush, capShare, capManageACL}
}

func (a *stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.SuperAdmin {
		return ACLDecision{Capabilities: a.defaultCaps()}, nil
	}
	if caps, ok := a.nodeCaps[in.AccountID+"|"+in.NodeID]; ok {
		return ACLDecision{Capabilities: caps}, nil
	}
	if caps, ok := a.nodeCaps[in.AccountID+"|*"]; ok {
		return ACLDecision{Capabilities: caps}, nil
	}
	return ACLDecision{Capabilities: a.defaultCaps()}, nil
}

func (a *stubACL) EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, nodes []ACLNodeTarget) (map[string]ACLDecision, error) {
	out := make(map[string]ACLDecision, len(nodes))
	for _, n := range nodes {
		dec, err := a.Evaluate(ctx, ACLEvaluateInput{SpaceID: spaceID, NodeID: n.NodeID, AncestorIDs: n.AncestorIDs, AccountID: accountID, SuperAdmin: superAdmin})
		if err != nil {
			return nil, err
		}
		out[n.NodeID] = dec
	}
	return out, nil
}

func (a *stubACL) AccessibleSpaceIDs(_ context.Context, _ string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.spaceIDs...), nil
}

func (a *stubACL) SpaceACLEpoch(_ context.Context, _ string) (int64, error) { return 1, nil }

type stubACLLifecycle struct{ acl *stubACL }

func (l *stubACLLifecycle) InitSpaceOwner(_ context.Context, spaceID, _ string, _ int64) error {
	l.acl.mu.Lock()
	defer l.acl.mu.Unlock()
	if !slices.Contains(l.acl.spaceIDs, spaceID) {
		l.acl.spaceIDs = append(l.acl.spaceIDs, spaceID)
	}
	return nil
}
func (l *stubACLLifecycle) SyncNodeAncestors(_ context.Context, _ string, _ map[string][]string, _ int64) error {
	return nil
}
func (l *stubACLLifecycle) PurgeNodeRules(_ context.Context, _ string, _ []string, _ int64) error {
	return nil
}
func (l *stubACLLifecycle) PurgeSpaceRules(_ context.Context, _ string) error { return nil }

type stubRetention struct {
	blockedNodes map[string]string
	pinned       []string
}

func (r *stubRetention) CheckAllowed(_ context.Context, in RetentionCheckInput) (RetentionCheckResult, error) {
	if kind, blocked := r.blockedNodes[in.NodeID]; blocked {
		return RetentionCheckResult{Allowed: false, BlockedBy: kind, HoldID: "hold-1", PolicyID: "pol-1"}, nil
	}
	return RetentionCheckResult{Allowed: true}, nil
}

func (r *stubRetention) PinBlob(_ context.Context, blobHash, _, _, _, _ string, _ int64) error {
	r.pinned = append(r.pinned, blobHash)
	return nil
}

type stubNotify struct {
	mu    sync.Mutex
	items []NotifyInput
}

func (n *stubNotify) Dispatch(_ context.Context, in NotifyInput) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, in)
	return nil
}

func newWave3Fixture(t *testing.T) (*Store, datastore.Router, *memBlobs, *stubACL, *stubRetention, *stubNotify, *fakeClock) {
	t.Helper()
	ms := memstore.New("wave3-test")
	for _, sc := range Schemas() {
		if err := ms.EnsureSchema(t.Context(), sc); err != nil {
			t.Fatalf("EnsureSchema(%s): %v", sc.Collection, err)
		}
	}
	router := memstore.NewRouter(ms, nil)
	blobs := newMemBlobs()
	acl := newStubACL()
	lifecycle := &stubACLLifecycle{acl: acl}
	clk := &fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)}
	ret := &stubRetention{blockedNodes: make(map[string]string)}
	notify := &stubNotify{}

	st := New(router, blobs, nil, acl, lifecycle, nil, clk)
	st.SetExtensions(Extensions{
		Retention:     ret,
		Notifications: notify,
	})
	return st, router, blobs, acl, ret, notify, clk
}

func testActor(id string, superAdmin bool) api.Actor {
	return api.Actor{AccountID: id, DisplayName: "User " + id, SuperAdmin: superAdmin}
}

func TestWave3BatchOpsRetentionAndStreamingZip(t *testing.T) {
	st, _, blobs, acl, ret, _, clk := newWave3Fixture(t)
	ctx := t.Context()
	alice := testActor("alice", true)
	now := clk.Now().UnixMilli()

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Engineering", Slug: "eng", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	folder, err := st.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "Docs", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	b1, _ := blobs.PutBytes(ctx, []byte("# Secret Spec\n"), "text/markdown", "alice", now)
	b2, _ := blobs.PutBytes(ctx, []byte("# Public Guide\n"), "text/markdown", "alice", now)
	n1, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "spec.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateFile n1: %v", err)
	}
	n2, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "guide.md", BlobHash: b2.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateFile n2: %v", err)
	}

	// Batch tags + move into folder.
	tagRes, err := st.BatchUpdateTags(ctx, api.BatchTagsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{n1.NodeID, n2.NodeID}, AddTags: []string{"q3", "arch"}, Actor: alice, Now: now + 1,
	})
	if err != nil || tagRes.Processed != 2 {
		t.Fatalf("BatchUpdateTags = %+v, err=%v", tagRes, err)
	}
	moveRes, err := st.BatchMoveNodes(ctx, api.BatchMoveInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{n1.NodeID, n2.NodeID}, TargetParentID: folder.NodeID, Actor: alice, Now: now + 2,
	})
	if err != nil || moveRes.Processed != 2 {
		t.Fatalf("BatchMoveNodes = %+v, err=%v", moveRes, err)
	}

	// Streaming ZIP: bob has browse+download on guide.md, browse-only (NO download) on spec.md.
	bob := testActor("bob", false)
	acl.nodeCaps["bob|"+n1.NodeID] = []string{capBrowse, capPreview}
	acl.nodeCaps["bob|"+n2.NodeID] = []string{capBrowse, capPreview, capDownload}

	sess, err := st.CreateZipArchiveSession(ctx, api.CreateZipSessionInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{folder.NodeID}, ArchiveName: "docs-bundle.zip", Actor: bob, Now: now + 3,
	})
	if err != nil {
		t.Fatalf("CreateZipArchiveSession: %v", err)
	}
	if sess.EstimatedFiles != 1 || sess.SkippedCount != 1 {
		t.Fatalf("expected 1 downloadable and 1 skipped file, got %+v", sess)
	}
	idx := strings.LastIndex(sess.DownloadURL, "/")
	if idx < 0 {
		t.Fatalf("unexpected DownloadURL: %q", sess.DownloadURL)
	}
	zipToken := sess.DownloadURL[idx+1:]
	var zipBuf bytes.Buffer
	var gotFilename string
	var gotSkipped int
	if err := st.StreamZipArchive(ctx, sp.SpaceID, zipToken, "", &zipBuf, func(filename string, skipped int) {
		gotFilename = filename
		gotSkipped = skipped
	}); err != nil {
		t.Fatalf("StreamZipArchive: %v", err)
	}
	if !strings.HasSuffix(gotFilename, ".zip") || gotSkipped != 1 {
		t.Fatalf("unexpected ZIP headers: filename=%q skipped=%d", gotFilename, gotSkipped)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	entryNames := make([]string, 0, len(zr.File))
	var manifestBody string
	for _, f := range zr.File {
		entryNames = append(entryNames, f.Name)
		if f.Name == "_MANIFEST.txt" {
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close() // Test reader cleanup.
			manifestBody = string(raw)
		}
	}
	if !slices.Contains(entryNames, "Docs/guide.md") || slices.Contains(entryNames, "Docs/spec.md") || !slices.Contains(entryNames, "_MANIFEST.txt") {
		t.Fatalf("unexpected ZIP entries: %v", entryNames)
	}
	if !strings.Contains(manifestBody, "spec.md") {
		t.Fatalf("expected _MANIFEST.txt to mention skipped spec.md, got %q", manifestBody)
	}

	// Legal Hold blocks atomic batch delete.
	ret.blockedNodes[n1.NodeID] = "legal_hold"
	if _, err := st.BatchDeleteNodes(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{n1.NodeID, n2.NodeID}, Actor: alice, Now: now + 5,
	}); !errors.Is(err, api.ErrLegalHoldActive) {
		t.Fatalf("expected ErrLegalHoldActive on batch delete, got %v", err)
	}
	// Release hold -> batch delete + batch restore succeeds.
	delete(ret.blockedNodes, n1.NodeID)
	delRes, err := st.BatchDeleteNodes(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{n1.NodeID, n2.NodeID}, Actor: alice, Now: now + 6,
	})
	if err != nil || delRes.Processed != 2 {
		t.Fatalf("BatchDeleteNodes = %+v, err=%v", delRes, err)
	}
	restRes, err := st.BatchRestoreTrash(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{n1.NodeID, n2.NodeID}, Actor: alice, Now: now + 7,
	})
	if err != nil || restRes.Processed != 2 {
		t.Fatalf("BatchRestoreTrash = %+v, err=%v", restRes, err)
	}
}

func TestWave3BidirectionalLinksACLAndAutoRewrite(t *testing.T) {
	st, _, blobs, acl, _, _, clk := newWave3Fixture(t)
	ctx := t.Context()
	alice := testActor("alice", true)
	now := clk.Now().UnixMilli()

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Wiki", Slug: "wiki", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	targetBlob, _ := blobs.PutBytes(ctx, []byte("# Target Architecture\n"), "text/markdown", "alice", now)
	target, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "Architecture.md", BlobHash: targetBlob.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateFile target: %v", err)
	}

	sourceMD := "See [[Architecture]] and [stable](kanri-node://" + sp.SpaceID + "/" + target.NodeID + ") plus [[Missing Page]].\n"
	srcBlob, _ := blobs.PutBytes(ctx, []byte(sourceMD), "text/markdown", "alice", now+1)
	src, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "Overview.md", BlobHash: srcBlob.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now + 1,
	})
	if err != nil {
		t.Fatalf("CreateFile src: %v", err)
	}

	// Outbound links include resolved wikilink, stable kanri-node://, and unresolved wikilink.
	outLinks, err := st.ListOutgoingLinks(ctx, sp.SpaceID, src.NodeID, alice)
	if err != nil || len(outLinks) != 3 {
		t.Fatalf("ListOutgoingLinks = %+v, err=%v", outLinks, err)
	}
	// Backlinks visible to alice.
	backlinks, err := st.ListBacklinks(ctx, sp.SpaceID, target.NodeID, alice)
	if err != nil || len(backlinks) == 0 {
		t.Fatalf("ListBacklinks(alice) = %+v, err=%v", backlinks, err)
	}
	// ACL isolation: bob can read target but NOT source -> sees 0 backlinks.
	bob := testActor("bob", false)
	acl.nodeCaps["bob|"+src.NodeID] = []string{}
	acl.nodeCaps["bob|"+target.NodeID] = []string{capBrowse, capPreview}
	bobBacklinks, err := st.ListBacklinks(ctx, sp.SpaceID, target.NodeID, bob)
	if err != nil || len(bobBacklinks) != 0 {
		t.Fatalf("ListBacklinks(bob) leaked unauthorized source: %+v, err=%v", bobBacklinks, err)
	}

	// Rename Architecture.md -> SystemDesign.md and verify [[Architecture]] was rewritten to [[SystemDesign]].
	newName := "SystemDesign.md"
	if _, err := st.UpdateNode(ctx, api.UpdateNodeInput{
		SpaceID: sp.SpaceID, NodeID: target.NodeID, Name: &newName, Actor: alice, Now: now + 2,
	}); err != nil {
		t.Fatalf("UpdateNode rename: %v", err)
	}
	updatedSrc, err := st.ReadTextContent(ctx, sp.SpaceID, src.NodeID, nil, alice)
	if err != nil {
		t.Fatalf("ReadTextContent src: %v", err)
	}
	if !strings.Contains(updatedSrc.Content, "[[SystemDesign]]") {
		t.Fatalf("expected [[Architecture]] auto-rewritten to [[SystemDesign]], got %q", updatedSrc.Content)
	}
}

func TestWave3TemplatesBlueprintsMetadataAndAnalytics(t *testing.T) {
	st, router, blobs, _, _, notify, clk := newWave3Fixture(t)
	ctx := t.Context()
	alice := testActor("alice", true)
	now := clk.Now().UnixMilli()

	// 1. Space Blueprint scaffolding + Property Schema.
	bp, err := st.CreateBlueprint(ctx, api.CreateBlueprintInput{
		Name:                      "Product Spec Space",
		DefaultTrashRetentionDays: 30,
		Folders:                   []string{"PRD", "Design/Specs"},
		SeedDocs: []api.BlueprintSeedDoc{
			{Path: "PRD/README.md", Content: "# {{space}} PRD\n"},
		},
		PropertyFields: []api.PropertyFieldDef{
			{Key: "department", Label: "Department", Type: "select", Options: []string{"eng", "product"}},
			{Key: "confidential", Label: "Confidential", Type: "boolean"},
		},
		Actor: alice,
		Now:   now,
	})
	if err != nil {
		t.Fatalf("CreateBlueprint: %v", err)
	}
	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Name: "Kanri Cloud", Slug: "kanri-cloud", BlueprintID: bp.BlueprintID, Actor: alice, Now: now + 1,
	})
	if err != nil {
		t.Fatalf("CreateSpace with blueprint: %v", err)
	}
	schema, err := st.GetPropertySchema(ctx, sp.SpaceID, alice)
	if err != nil || len(schema.Fields) != 2 {
		t.Fatalf("GetPropertySchema = %+v, err=%v", schema, err)
	}

	// 2. Document Template variable substitution.
	tpl, err := st.CreateTemplate(ctx, api.CreateTemplateInput{
		Scope:                  api.TemplateScopeSpace,
		SpaceID:                sp.SpaceID,
		Name:                   "RFC",
		DefaultFilename:        "rfc.md",
		Content:                "# {{title}}\nAuthor: {{author}} on {{date}}\n",
		DefaultTags:            []string{"rfc"},
		DefaultLifecycleStatus: api.LifecycleDraft,
		Actor:                  alice,
		Now:                    now + 2,
	})
	if err != nil {
		t.Fatalf("CreateTemplate: %v", err)
	}
	created, err := st.CreateNodeFromTemplate(ctx, api.CreateFromTemplateInput{
		SpaceID:    sp.SpaceID,
		TemplateID: tpl.TemplateID,
		Filename:   "RFC-001.md",
		Title:      "Zero-Downtime Sync",
		Actor:      alice,
		Now:        now + 3,
	})
	if err != nil {
		t.Fatalf("CreateNodeFromTemplate: %v", err)
	}
	body, err := st.ReadTextContent(ctx, sp.SpaceID, created.NodeID, nil, alice)
	if err != nil || !strings.Contains(body.Content, "# Zero-Downtime Sync") || !strings.Contains(body.Content, "2026-06-15") {
		t.Fatalf("rendered template body = %q, err=%v", body.Content, err)
	}

	// 3. Structured metadata, lifecycle, review cycle & due review reminders.
	status := api.LifecyclePublished
	owner := alice.AccountID
	cycleDays := 5
	props := map[string]any{"department": "eng", "confidential": true}
	updated, err := st.UpdateNode(ctx, api.UpdateNodeInput{
		SpaceID:             sp.SpaceID,
		NodeID:              created.NodeID,
		LifecycleStatus:     &status,
		OwnerAccountID:      &owner,
		ReviewCycleDays:     &cycleDays,
		CustomProperties:    props,
		HasCustomProperties: true,
		Actor:               alice,
		Now:                 now + 4,
	})
	if err != nil {
		t.Fatalf("UpdateNode metadata: %v", err)
	}
	if updated.LifecycleStatus != api.LifecyclePublished || updated.CustomProperties["department"] != "eng" || updated.NextReviewAt == nil {
		t.Fatalf("unexpected updated metadata: %+v", updated)
	}
	dueSoon := *updated.NextReviewAt
	dueList, err := st.ListDueReviews(ctx, alice, 7)
	if err != nil || len(dueList) != 1 || dueList[0].NodeID != created.NodeID {
		t.Fatalf("ListDueReviews = %+v, err=%v", dueList, err)
	}
	reminded, err := SendReviewReminders(ctx, router.For(OwnerID), nil, notify, now+5)
	if err != nil || reminded != 1 || len(notify.items) != 1 {
		t.Fatalf("SendReviewReminders reminded=%d notify=%d err=%v", reminded, len(notify.items), err)
	}
	// Deduplicated within 24h.
	remindedAgain, err := SendReviewReminders(ctx, router.For(OwnerID), nil, notify, now+60_000)
	if err != nil || remindedAgain != 0 {
		t.Fatalf("expected deduplicated 0 reminders, got %d err=%v", remindedAgain, err)
	}
	reviewed, err := st.MarkNodeReviewed(ctx, sp.SpaceID, created.NodeID, alice, now+100_000)
	if err != nil || reviewed.NextReviewAt == nil || *reviewed.NextReviewAt <= dueSoon {
		t.Fatalf("MarkNodeReviewed did not advance nextReviewAt: %+v, err=%v", reviewed, err)
	}

	// 4. Capacity snapshots & hot analytics.
	ops := NewMaintenanceOpsFull(router, nil, nil, nil, nil, notify, blobs)
	type snapOps interface {
		RecordCapacitySnapshot(ctx context.Context, now int64) (api.StorageCapacitySnapshot, error)
	}
	snap, err := ops.(snapOps).RecordCapacitySnapshot(ctx, now+200_000)
	if err != nil || snap.Date != "2026-06-15" || snap.TotalSpaces < 1 {
		t.Fatalf("RecordCapacitySnapshot = %+v, err=%v", snap, err)
	}
	history, err := st.ListCapacityHistory(ctx, 30)
	if err != nil || len(history) != 1 {
		t.Fatalf("ListCapacityHistory = %+v, err=%v", history, err)
	}
	st.trackNodeMetric(sp.SpaceID, created.NodeID, 5, 2, 1)
	st.flushNodeMetrics(ctx)
	top, err := st.GetTopAnalytics(ctx, 30, 10)
	// Includes 1 edit on blueprint README.md + 1 edit & 1 view on RFC-001.md + manual (5 views, 2 downloads, 1 edit) = 11 total hits.
	if err != nil || len(top.Spaces) != 1 || top.Spaces[0].TotalHits != 11 || len(top.Nodes) != 2 || top.Nodes[0].NodeID != created.NodeID || top.Nodes[0].TotalHits != 10 {
		t.Fatalf("GetTopAnalytics = %+v, err=%v", top, err)
	}
}
