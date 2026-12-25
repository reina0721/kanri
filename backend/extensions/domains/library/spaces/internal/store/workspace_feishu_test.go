package store

import (
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func TestFeishuPersonalSpaceShortcutsTransferAndNestedWiki(t *testing.T) {
	st, _, blobs, acl, _, _, clk := newWave3Fixture(t)
	ctx := t.Context()
	now := clk.Now().UnixMilli()
	alice := testActor("alice", false)
	alice.DisplayName = "Alice"
	admin := testActor("admin", true)

	// 1. Personal Space lazy idempotent creation & isolation from team spaces
	p1, err := st.GetOrCreatePersonalSpace(ctx, alice, now)
	if err != nil {
		t.Fatalf("get/create personal space: %v", err)
	}
	if p1.SpaceKind != api.SpaceKindPersonal || p1.OwnerAccountID != "alice" {
		t.Fatalf("unexpected personal space: %+v", p1)
	}
	p2, err := st.GetOrCreatePersonalSpace(ctx, alice, now+1000)
	if err != nil || p2.SpaceID != p1.SpaceID {
		t.Fatalf("personal space must be idempotent: p1=%s p2=%s err=%v", p1.SpaceID, p2.SpaceID, err)
	}

	// Create a Team Space
	teamSp, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:  "eng-wiki",
		Name:  "Engineering Wiki",
		Actor: admin,
		Now:   now,
	})
	if err != nil {
		t.Fatalf("create team space: %v", err)
	}

	teamList, _, err := st.ListSpacesByKind(ctx, alice, api.SpaceKindTeam, false, 1, 50)
	if err != nil || len(teamList) != 1 || teamList[0].SpaceID != teamSp.SpaceID {
		t.Fatalf("team kind filter failed: %+v err=%v", teamList, err)
	}
	personalList, _, err := st.ListSpacesByKind(ctx, alice, api.SpaceKindPersonal, false, 1, 50)
	if err != nil || len(personalList) != 1 || personalList[0].SpaceID != p1.SpaceID {
		t.Fatalf("personal kind filter failed: %+v err=%v", personalList, err)
	}

	// 2. Create draft doc in Personal Space & transfer/publish to Team Space
	mdBlob, err := blobs.PutBytes(ctx, []byte("# Design Spec\n\nDetails."), "text/markdown", "alice", now)
	if err != nil {
		t.Fatalf("put blob: %v", err)
	}
	draftDoc, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  p1.SpaceID,
		Name:     "Design Spec.md",
		BlobHash: mdBlob.SHA256,
		MIMEType: "text/markdown",
		Tags:     []string{"rfc"},
		Actor:    alice,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("create personal draft: %v", err)
	}
	published, err := st.TransferNodeToSpace(ctx, api.TransferNodeInput{
		SourceSpaceID: p1.SpaceID,
		SourceNodeID:  draftDoc.NodeID,
		TargetSpaceID: teamSp.SpaceID,
		Actor:         alice,
		Now:           now + 100,
	})
	if err != nil {
		t.Fatalf("transfer to team space: %v", err)
	}
	if published.SpaceID != teamSp.SpaceID || published.BlobHash != mdBlob.SHA256 || len(published.Tags) != 1 {
		t.Fatalf("unexpected transferred node: %+v", published)
	}

	// 3. Nested Wiki Page under Markdown doc + negative control for binary file
	childDoc, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  teamSp.SpaceID,
		ParentID: published.NodeID,
		Name:     "Sub Architecture.md",
		BlobHash: mdBlob.SHA256,
		MIMEType: "text/markdown",
		Actor:    alice,
		Now:      now + 200,
	})
	if err != nil {
		t.Fatalf("create nested child page under markdown doc: %v", err)
	}
	if childDoc.ParentID != published.NodeID {
		t.Fatalf("expected parentId=%s, got %s", published.NodeID, childDoc.ParentID)
	}
	parentAfter, err := st.GetNode(ctx, teamSp.SpaceID, published.NodeID, alice)
	if err != nil || !parentAfter.HasChildren {
		t.Fatalf("expected parent HasChildren=true, got %+v err=%v", parentAfter, err)
	}
	nestedChildren, _, err := st.ListTree(ctx, teamSp.SpaceID, published.NodeID, "", alice, 1, 50)
	if err != nil || len(nestedChildren) != 1 || nestedChildren[0].NodeID != childDoc.NodeID {
		t.Fatalf("list nested wiki children failed: %+v err=%v", nestedChildren, err)
	}

	// Negative control: binary PNG cannot host child nodes
	pngBlob, _ := blobs.PutBytes(ctx, []byte{137, 80, 78, 71}, "image/png", "alice", now)
	imgNode, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  teamSp.SpaceID,
		Name:     "diagram.png",
		BlobHash: pngBlob.SHA256,
		MIMEType: "image/png",
		Actor:    alice,
		Now:      now + 250,
	})
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	if _, err := st.CreateFolder(ctx, api.CreateFolderInput{
		SpaceID:  teamSp.SpaceID,
		ParentID: imgNode.NodeID,
		Name:     "InvalidChild",
		Actor:    alice,
		Now:      now + 260,
	}); !errors.Is(err, api.ErrNotAFolder) {
		t.Fatalf("expected ErrNotAFolder under binary PNG, got %v", err)
	}

	// 4. Cross-space shortcut + negative controls (no chains, no ACL bypass after revocation)
	shortcut, err := st.CreateShortcut(ctx, api.CreateShortcutInput{
		SpaceID:       p1.SpaceID,
		Name:          "Team Spec Link",
		TargetSpaceID: teamSp.SpaceID,
		TargetNodeID:  published.NodeID,
		Actor:         alice,
		Now:           now + 300,
	})
	if err != nil || shortcut.Kind != api.NodeKindShortcut || shortcut.TargetMissing {
		t.Fatalf("create shortcut failed: %+v err=%v", shortcut, err)
	}
	// Negative control: shortcut-to-shortcut rejected
	if _, err := st.CreateShortcut(ctx, api.CreateShortcutInput{
		SpaceID:       teamSp.SpaceID,
		Name:          "Chained Link",
		TargetSpaceID: p1.SpaceID,
		TargetNodeID:  shortcut.NodeID,
		Actor:         alice,
		Now:           now + 310,
	}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for shortcut chain, got %v", err)
	}
	// Negative control: revoking alice's access to published hides shortcut target (TargetMissing=true)
	acl.nodeCaps["alice|"+published.NodeID] = []string{}
	refreshedShortcut, err := st.GetNode(ctx, p1.SpaceID, shortcut.NodeID, alice)
	if err != nil {
		t.Fatalf("get shortcut after target revoke: %v", err)
	}
	if !refreshedShortcut.TargetMissing || refreshedShortcut.TargetName != "" {
		t.Fatalf("expected TargetMissing=true and empty TargetName after ACL revoke, got %+v", refreshedShortcut)
	}

	// 5. Reorder & Pin ordering
	delete(acl.nodeCaps, "alice|"+published.NodeID)
	if _, err := st.ReorderNode(ctx, api.ReorderNodeInput{
		SpaceID:  teamSp.SpaceID,
		NodeID:   imgNode.NodeID,
		SortRank: "0001",
		Actor:    alice,
		Now:      now + 400,
	}); err != nil {
		t.Fatalf("reorder imgNode: %v", err)
	}
	if _, err := st.ReorderNode(ctx, api.ReorderNodeInput{
		SpaceID:  teamSp.SpaceID,
		NodeID:   published.NodeID,
		SortRank: "0002",
		Actor:    alice,
		Now:      now + 405,
	}); err != nil {
		t.Fatalf("reorder published: %v", err)
	}
	if _, err := st.SetNodePinned(ctx, teamSp.SpaceID, published.NodeID, true, alice, now+410); err != nil {
		t.Fatalf("pin published: %v", err)
	}
	rootNodes, _, err := st.ListTree(ctx, teamSp.SpaceID, "", "", alice, 1, 50)
	if err != nil || len(rootNodes) < 2 {
		t.Fatalf("list root nodes: %+v err=%v", rootNodes, err)
	}
	if rootNodes[0].NodeID != published.NodeID {
		t.Fatalf("expected pinned node first, got %s", rootNodes[0].NodeID)
	}
	if _, err := st.SetNodePinned(ctx, teamSp.SpaceID, published.NodeID, false, alice, now+420); err != nil {
		t.Fatalf("unpin published: %v", err)
	}
	rootNodesAfter, _, err := st.ListTree(ctx, teamSp.SpaceID, "", "", alice, 1, 50)
	if err != nil || rootNodesAfter[0].NodeID != imgNode.NodeID {
		t.Fatalf("expected sortRank 0001 (imgNode) first after unpin, got %+v", rootNodesAfter)
	}
}
