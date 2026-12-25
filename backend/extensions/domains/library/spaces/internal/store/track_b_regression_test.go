package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type stubLocksGuard struct {
	mu     sync.Mutex
	locked map[string]bool
}

func (g *stubLocksGuard) CheckWriteAllowed(_ context.Context, _, nodeID, _ string) (LockCheckResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.locked[nodeID] {
		return LockCheckResult{Allowed: false, LockedBy: "other-user"}, nil
	}
	return LockCheckResult{Allowed: true}, nil
}

type captureEvents struct {
	mu     sync.Mutex
	events []domainevents.Event
}

func (c *captureEvents) Publish(_ context.Context, evt domainevents.Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, evt)
	return nil
}

func (c *captureEvents) deletedNodeIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for _, e := range c.events {
		if e.Type == "node.deleted" {
			ids = append(ids, e.NodeID)
		}
	}
	return ids
}

func TestFolderAndBatchDeleteSubtreeGuardsAndNestedDedup(t *testing.T) {
	st, _, blobs, acl, ret, _, clk := newWave3Fixture(t)
	locks := &stubLocksGuard{locked: map[string]bool{}}
	evts := &captureEvents{}
	st.locks = locks
	st.events = evts

	ctx := t.Context()
	now := clk.Now().UnixMilli()
	alice := testActor("alice", true)
	bob := testActor("bob", false)

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Compliance", Slug: "compliance", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	folder, err := st.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "Protected", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	sub, err := st.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, ParentID: folder.NodeID, Name: "Sub", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateFolder sub: %v", err)
	}
	payload := []byte("ten-bytes!")
	bInfo, err := blobs.PutBytes(ctx, payload, "text/plain", "alice", now)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	child, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, ParentID: sub.NodeID, Name: "secret.txt", BlobHash: bInfo.SHA256, MIMEType: "text/plain", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}

	// 1. Descendant Legal Hold blocks folder DeleteNode and BatchDeleteNodes.
	ret.blockedNodes[child.NodeID] = "legal_hold"
	if err := st.DeleteNode(ctx, sp.SpaceID, folder.NodeID, alice, now+1); !errors.Is(err, api.ErrLegalHoldActive) {
		t.Fatalf("DeleteNode expected ErrLegalHoldActive, got %v", err)
	}
	res, err := st.BatchDeleteNodes(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{folder.NodeID}, Actor: alice, Now: now + 1,
	})
	if !errors.Is(err, api.ErrLegalHoldActive) || len(res.Failures) != 1 || res.Failures[0].Code != "spaces.legal_hold_active" {
		t.Fatalf("BatchDeleteNodes legal hold = (%+v, %v)", res, err)
	}
	delete(ret.blockedNodes, child.NodeID)

	// 2. Descendant active lock blocks folder DeleteNode and BatchDeleteNodes.
	locks.locked[child.NodeID] = true
	if err := st.DeleteNode(ctx, sp.SpaceID, folder.NodeID, alice, now+2); !errors.Is(err, api.ErrNodeLocked) {
		t.Fatalf("DeleteNode expected ErrNodeLocked, got %v", err)
	}
	res, err = st.BatchDeleteNodes(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{folder.NodeID}, Actor: alice, Now: now + 2,
	})
	if !errors.Is(err, api.ErrNodeLocked) || len(res.Failures) != 1 || res.Failures[0].Code != "spaces.node_locked" {
		t.Fatalf("BatchDeleteNodes locked = (%+v, %v)", res, err)
	}
	delete(locks.locked, child.NodeID)

	// 3. Descendant missing delete ACL blocks non-admin folder DeleteNode.
	acl.nodeCaps["bob|"+folder.NodeID] = []string{capBrowse, capDelete}
	acl.nodeCaps["bob|"+sub.NodeID] = []string{capBrowse, capDelete}
	acl.nodeCaps["bob|"+child.NodeID] = []string{capBrowse} // no capDelete
	if err := st.DeleteNode(ctx, sp.SpaceID, folder.NodeID, bob, now+3); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("DeleteNode descendant ACL expected ErrForbidden, got %v", err)
	}

	// 4. Nested batch delete [folder, sub, child] deduplicates usage accounting & sets originalParentId + emits events.
	delRes, err := st.BatchDeleteNodes(ctx, api.BatchNodeIDsInput{
		SpaceID: sp.SpaceID, NodeIDs: []string{folder.NodeID, sub.NodeID, child.NodeID}, Actor: alice, Now: now + 4,
	})
	if err != nil {
		t.Fatalf("BatchDeleteNodes nested: %v", err)
	}
	if delRes.Processed != 1 {
		t.Fatalf("expected 1 deduplicated root deleted, got %+v", delRes)
	}
	spAfter, err := st.GetSpace(ctx, sp.SpaceID, alice)
	if err != nil {
		t.Fatalf("GetSpace: %v", err)
	}
	if spAfter.LogicalUsedBytes != 0 || spAfter.TrashUsedBytes != int64(len(payload)) {
		t.Fatalf("usage double-counted: logical=%d trash=%d want 0/%d", spAfter.LogicalUsedBytes, spAfter.TrashUsedBytes, len(payload))
	}
	// Verify descendant has originalParentId recorded and node.deleted events emitted for all nodes.
	dsStore, err := st.store()
	if err != nil {
		t.Fatalf("st.store: %v", err)
	}
	var childDoc nodeDoc
	found, err := dsStore.Collection(colNodes).FindOne(ctx, datastore.Eq("nodeId", child.NodeID), &childDoc)
	if err != nil || !found || childDoc.OriginalParentID != sub.NodeID {
		t.Fatalf("child originalParentId = %q (found=%v err=%v), want %q", childDoc.OriginalParentID, found, err, sub.NodeID)
	}
	delEvents := evts.deletedNodeIDs()
	for _, wantID := range []string{folder.NodeID, sub.NodeID, child.NodeID} {
		if !slices.Contains(delEvents, wantID) {
			t.Fatalf("expected node.deleted event for %s, got %v", wantID, delEvents)
		}
	}

	// 5. PurgeTrashNode requires files:delete scope and checks descendant retention/lock/ACL.
	scopedNoDelete := api.Actor{
		AccountID:  "alice",
		SuperAdmin: true,
		HasScope:   func(scope string) bool { return scope == "files:read" },
	}
	if err := st.PurgeTrashNode(ctx, sp.SpaceID, folder.NodeID, scopedNoDelete, now+5); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("PurgeTrashNode without files:delete scope expected ErrForbidden, got %v", err)
	}
	ret.blockedNodes[child.NodeID] = "legal_hold"
	if err := st.PurgeTrashNode(ctx, sp.SpaceID, folder.NodeID, alice, now+6); !errors.Is(err, api.ErrLegalHoldActive) {
		t.Fatalf("PurgeTrashNode descendant legal hold expected ErrLegalHoldActive, got %v", err)
	}
	delete(ret.blockedNodes, child.NodeID)
	locks.locked[child.NodeID] = true
	if err := st.PurgeTrashNode(ctx, sp.SpaceID, folder.NodeID, alice, now+7); !errors.Is(err, api.ErrNodeLocked) {
		t.Fatalf("PurgeTrashNode descendant lock expected ErrNodeLocked, got %v", err)
	}
	delete(locks.locked, child.NodeID)
	if err := st.PurgeTrashNode(ctx, sp.SpaceID, folder.NodeID, alice, now+8); err != nil {
		t.Fatalf("PurgeTrashNode after clearing blocks: %v", err)
	}
}

type rawGrantStub struct {
	stubBlobGrants
}

func (g *rawGrantStub) IssueRawPreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/raw/" + in.SHA256, Method: "GET", ExpiresAt: 9999}, nil
}

func (g *rawGrantStub) IssueTieredPreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/tiered/" + in.SHA256, Method: "GET", ExpiresAt: 9999}, nil
}

func TestOfficeClientViewerModePreviewSession(t *testing.T) {
	st, _, blobs, acl, _, _, clk := newWave3Fixture(t)
	cfg := &stubRuntimeCfg{}
	st.blobGrants = &rawGrantStub{}
	st.runtimeCfg = cfg

	ctx := t.Context()
	now := clk.Now().UnixMilli()
	alice := testActor("alice", true)
	viewer := testActor("viewer", false)

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Office", Slug: "office", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	bInfo, err := blobs.PutBytes(ctx, []byte("PK\x03\x04dummy-docx"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "alice", now)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	docNode, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "report.docx", BlobHash: bInfo.SHA256,
		MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	acl.nodeCaps["viewer|"+docNode.NodeID] = []string{capBrowse, capPreview} // no download

	// Default always_with_overlay: both downloadable alice and preview-only viewer get rawStreamUrl (when forceRaster is false).
	sess, err := st.CreatePreviewSessionWithPurpose(ctx, sp.SpaceID, docNode.NodeID, nil, "view", alice)
	if err != nil || sess.RawStreamURL == "" {
		t.Fatalf("default mode alice expected rawStreamUrl, got (%+v, %v)", sess, err)
	}
	sess, err = st.CreatePreviewSessionWithPurpose(ctx, sp.SpaceID, docNode.NodeID, nil, "view", viewer)
	if err != nil || sess.RawStreamURL == "" {
		t.Fatalf("default always_with_overlay viewer expected rawStreamUrl, got (%+v, %v)", sess, err)
	}

	// download_allowed_only: alice gets rawStreamUrl, viewer (no download) does not.
	cfg.set("preview.renderer", map[string]any{"officeClientViewerMode": docpreview.ClientViewerDownloadAllowedOnly})
	sess, err = st.CreatePreviewSessionWithPurpose(ctx, sp.SpaceID, docNode.NodeID, nil, "view", alice)
	if err != nil || sess.RawStreamURL == "" {
		t.Fatalf("download_allowed_only alice expected rawStreamUrl, got (%+v, %v)", sess, err)
	}
	sess, err = st.CreatePreviewSessionWithPurpose(ctx, sp.SpaceID, docNode.NodeID, nil, "view", viewer)
	if err != nil || sess.RawStreamURL != "" {
		t.Fatalf("download_allowed_only viewer expected empty rawStreamUrl, got (%+v, %v)", sess, err)
	}

	// disabled: nobody gets rawStreamUrl.
	cfg.set("preview.renderer", map[string]any{"officeClientViewerMode": docpreview.ClientViewerDisabled})
	sess, err = st.CreatePreviewSessionWithPurpose(ctx, sp.SpaceID, docNode.NodeID, nil, "view", alice)
	if err != nil || sess.RawStreamURL != "" {
		t.Fatalf("disabled mode alice expected empty rawStreamUrl, got (%+v, %v)", sess, err)
	}
}
