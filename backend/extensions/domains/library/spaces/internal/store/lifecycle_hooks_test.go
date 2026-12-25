package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func TestCloudNativeSixSuitesNodeCapabilities(t *testing.T) {
	cases := []struct {
		name        string
		previewKind string
		wantHost    bool
		wantPointer bool
	}{
		{"Spec.kdoc", "doc", true, true},
		{"Guide.md", "markdown", true, false},
		{"Survey.kform", "form", true, true},
		{"Roadmap.kbase", "bitable", true, true},
		{"Budget.ksheet", "sheet", true, true},
		{"Arch.kboard", "whiteboard", true, true},
		{"Outline.kmind", "mindnote", true, true},
		{"Archive.zip", "binary", false, false},
		{"Deck.pptx", "office", false, false},
	}
	for _, tc := range cases {
		doc := nodeDoc{Kind: api.NodeKindFile, Name: tc.name, PreviewKind: tc.previewKind}
		if got := canHostChildNodes(doc); got != tc.wantHost {
			t.Errorf("canHostChildNodes(%s/%s) = %v, want %v", tc.name, tc.previewKind, got, tc.wantHost)
		}
		if got := isCloudNativeSyncNode(api.NodeKindFile, tc.name); got != tc.wantPointer {
			t.Errorf("isCloudNativeSyncNode(%s) = %v, want %v", tc.name, got, tc.wantPointer)
		}
	}
}

func TestNodeLifecycleHooksRoutingAndSeal(t *testing.T) {
	reg := NewNodeLifecycleHooks()
	var cloned, purged, softDeleted, restored bool
	if err := reg.AddNodeLifecycleHook(content.NodeLifecycleHook{
		ID:           "bitable",
		PreviewKinds: []string{"bitable"},
		Extensions:   []string{".kbase"},
		CloneNodeData: func(_ context.Context, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, _ string, _ int64) error {
			cloned = srcSpaceID == "sp1" && srcNodeID == "n1" && dstSpaceID == "sp1" && dstNodeID == "n2"
			return nil
		},
		OnSoftDelete: func(_ context.Context, _ string, nodeIDs []string, _ int64) error {
			softDeleted = len(nodeIDs) == 1 && nodeIDs[0] == "n2"
			return nil
		},
		OnRestore: func(_ context.Context, _ string, nodeIDs []string, _ int64) error {
			restored = len(nodeIDs) == 1 && nodeIDs[0] == "n2"
			return nil
		},
		PurgeNodes: func(_ context.Context, _ string, nodeIDs []string) error {
			purged = len(nodeIDs) == 1 && nodeIDs[0] == "n2"
			return nil
		},
		ExportReadableFiles: func(_ context.Context, _, _, baseName string) ([]content.ExportedFile, error) {
			return []content.ExportedFile{{RelName: baseName + ".csv", Data: []byte("a,b\n1,2\n")}}, nil
		},
	}); err != nil {
		t.Fatalf("AddNodeLifecycleHook: %v", err)
	}
	reg.Seal()
	if err := reg.AddNodeLifecycleHook(content.NodeLifecycleHook{ID: "late"}); err == nil {
		t.Fatal("expected error adding hook after Seal")
	}

	ctx := context.Background()
	if err := reg.CloneNodeData(ctx, "bitable", "Board.kbase", "sp1", "n1", "sp1", "n2", "u1", 100); err != nil {
		t.Fatalf("CloneNodeData: %v", err)
	}
	if !cloned {
		t.Fatal("expected bitable clone hook to run")
	}
	reg.OnSoftDelete(ctx, "sp1", []string{"n2"}, 101)
	reg.OnRestore(ctx, "sp1", []string{"n2"}, 102)
	reg.PurgeNodes(ctx, "sp1", []string{"n2"})
	if !softDeleted || !restored || !purged {
		t.Fatalf("expected lifecycle hooks to fire: softDeleted=%v restored=%v purged=%v", softDeleted, restored, purged)
	}
	files, err := reg.ExportReadableFiles(ctx, "bitable", "Board.kbase", "sp1", "n1", "Board")
	if err != nil || len(files) != 1 || files[0].RelName != "Board.csv" {
		t.Fatalf("ExportReadableFiles = %v, %v", files, err)
	}
}
