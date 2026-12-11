package store

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type countingSyncACL struct {
	batchCalls atomic.Int32
	capsByNode map[string][]string
}

func (a *countingSyncACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if c, ok := a.capsByNode[in.NodeID]; ok {
		return ACLDecision{Capabilities: c}, nil
	}
	return ACLDecision{Capabilities: []string{capBrowse, capDownload}}, nil
}
func (a *countingSyncACL) EvaluateBatch(_ context.Context, _, _ string, _ bool, targets []ACLNodeTarget) (map[string]ACLDecision, error) {
	a.batchCalls.Add(1)
	out := make(map[string]ACLDecision, len(targets))
	for _, t := range targets {
		if c, ok := a.capsByNode[t.NodeID]; ok {
			out[t.NodeID] = ACLDecision{Capabilities: c}
		} else {
			out[t.NodeID] = ACLDecision{Capabilities: []string{capBrowse, capDownload}}
		}
	}
	return out, nil
}
func (a *countingSyncACL) AccessibleSpaceIDs(context.Context, string) ([]string, error) {
	return []string{"sp1"}, nil
}
func (a *countingSyncACL) SpaceACLEpoch(context.Context, string) (int64, error) { return 7, nil }

func TestSyncManifestSubtreePushdownAcrossPagesAndBatchedChanges(t *testing.T) {
	db := memstore.New("sync-pushdown")
	acl := &countingSyncACL{
		capsByNode: map[string][]string{
			"f-preview-only": {capBrowse, capPreview}, // lacks capDownload
		},
	}
	st := New(memstore.NewRouter(db, nil), nil, nil, acl, nil, nil, nil)
	ctx := t.Context()

	if err := db.Collection(colSpaces).Insert(ctx, spaceDoc{
		SpaceID: "sp1", Slug: "sp1", Name: "Docs", HeadRevision: 3, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	seedNodes := []nodeDoc{
		{SpaceID: "sp1", NodeID: "01-root", Name: "Subtree", Kind: api.NodeKindFolder, AncestorIDs: []string{}},
		{SpaceID: "sp1", NodeID: "02-other", Name: "Outside", Kind: api.NodeKindFolder, AncestorIDs: []string{}},
		{SpaceID: "sp1", NodeID: "03-child-a", Name: "a.md", Kind: api.NodeKindFile, ParentID: "01-root", AncestorIDs: []string{"01-root"}},
		{SpaceID: "sp1", NodeID: "04-out-1", Name: "outside1.md", Kind: api.NodeKindFile, ParentID: "02-other", AncestorIDs: []string{"02-other"}},
		{SpaceID: "sp1", NodeID: "05-child-b", Name: "b.md", Kind: api.NodeKindFile, ParentID: "01-root", AncestorIDs: []string{"01-root"}},
		{SpaceID: "sp1", NodeID: "06-out-2", Name: "outside2.md", Kind: api.NodeKindFile, ParentID: "02-other", AncestorIDs: []string{"02-other"}},
		{SpaceID: "sp1", NodeID: "07-child-c", Name: "c.md", Kind: api.NodeKindFile, ParentID: "01-root", AncestorIDs: []string{"01-root"}},
		{SpaceID: "sp1", NodeID: "f-preview-only", Name: "secret.pdf", Kind: api.NodeKindFile, ParentID: "01-root", AncestorIDs: []string{"01-root"}},
	}
	for _, n := range seedNodes {
		if err := db.Collection(colNodes).Insert(ctx, n); err != nil {
			t.Fatal(err)
		}
	}

	// Paginate subtree with limit=2 across multiple pages; outside nodes and preview-only files must never leak.
	var collected []api.SyncManifestItem
	cursor := ""
	pages := 0
	for {
		p, err := st.GetSyncManifestSubtree(ctx, "sp1", "u1", false, cursor, 2, "01-root")
		if err != nil {
			t.Fatal(err)
		}
		pages++
		collected = append(collected, p.Items...)
		if !p.HasMore {
			break
		}
		cursor = p.NextCursor
	}
	if pages < 2 || len(collected) != 4 {
		t.Fatalf("subtree pagination pages=%d len=%d items=%+v; want >=2 pages and 4 items (root + 3 downloadable children)", pages, len(collected), collected)
	}
	wantPaths := map[string]bool{"Subtree": true, "Subtree/a.md": true, "Subtree/b.md": true, "Subtree/c.md": true}
	for _, it := range collected {
		if !wantPaths[it.Path] {
			t.Fatalf("unexpected item outside subtree or non-downloadable: %+v", it)
		}
	}

	// Seed multiple revisions and verify GetSyncChanges filters via ONE batched ACL call.
	for i, ch := range []revisionChangeDoc{
		{Op: "upsert", NodeID: "03-child-a", Kind: api.NodeKindFile, Path: "Subtree/a.md"},
		{Op: "upsert", NodeID: "f-preview-only", Kind: api.NodeKindFile, Path: "Subtree/secret.pdf"},
		{Op: "upsert", NodeID: "05-child-b", Kind: api.NodeKindFile, Path: "Subtree/b.md"},
	} {
		if err := db.Collection(colRevisions).Insert(ctx, revisionDoc{
			SpaceID: "sp1", RevisionNo: int64(i + 1), Changes: []revisionChangeDoc{ch}, CreatedAt: int64(1000 + i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	acl.batchCalls.Store(0)
	changes, err := st.GetSyncChanges(ctx, "sp1", "u1", false, 0, 7, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes.Changes) != 2 {
		t.Fatalf("expected 2 downloadable changes (preview-only excluded), got %+v", changes.Changes)
	}
	if acl.batchCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 batched EvaluateBatch call in GetSyncChanges, got %d", acl.batchCalls.Load())
	}
}
