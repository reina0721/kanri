package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/desktop-win/internal/ignore"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

func TestScanAndDiffDetectsRenameCreateModifyDelete(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()

	// Seed initial synced files on disk
	f1 := filepath.Join(root, "doc.md")
	f2 := filepath.Join(root, "keep.txt")
	f3 := filepath.Join(root, "gone.txt")
	if err := os.WriteFile(f1, []byte("hello kanri"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("unchanged"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f3, []byte("delete me"), 0o644); err != nil {
		t.Fatal(err)
	}

	buildBaseline := func(rel, nodeID string) state.SyncedNode {
		p := filepath.Join(root, filepath.FromSlash(rel))
		st, _ := os.Stat(p)
		h, sz, _ := HashFile(ctx, p)
		id := winint.GetFileIdentity(p)
		return state.SyncedNode{
			SpaceID:      "sp-1",
			NodeID:       nodeID,
			RelPath:      rel,
			Kind:         "file",
			VersionNo:    1,
			BlobHash:     h,
			SizeBytes:    sz,
			LocalMtimeNs: st.ModTime().UnixNano(),
			VolumeSerial: id.VolumeSerial,
			FileIndexHi:  id.FileIndexHi,
			FileIndexLo:  id.FileIndexLo,
		}
	}

	baseline := []state.SyncedNode{
		buildBaseline("doc.md", "node-doc"),
		buildBaseline("keep.txt", "node-keep"),
		buildBaseline("gone.txt", "node-gone"),
	}

	// Mutate workspace:
	// 1) Rename doc.md -> renamed.md (preserving NTFS FileIndex / SHA-256!)
	if err := os.Rename(f1, filepath.Join(root, "renamed.md")); err != nil {
		t.Fatal(err)
	}
	// 2) Delete gone.txt
	if err := os.Remove(f3); err != nil {
		t.Fatal(err)
	}
	// 3) Create new.md
	if err := os.WriteFile(filepath.Join(root, "new.md"), []byte("brand new"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 4) Create Office temp lock file (must be ignored!)
	if err := os.WriteFile(filepath.Join(root, "~$doc.docx"), []byte("lock"), 0o644); err != nil {
		t.Fatal(err)
	}

	diff, err := ScanAndDiff(ctx, root, baseline, ignore.NewMatcher(nil, nil))
	if err != nil {
		t.Fatalf("ScanAndDiff: %v", err)
	}

	if diff.MovedCount != 1 {
		t.Fatalf("expected 1 move op, got %d (ops=%+v)", diff.MovedCount, diff.Ops)
	}
	if diff.AddedCount != 1 {
		t.Fatalf("expected 1 added op, got %d (ops=%+v)", diff.AddedCount, diff.Ops)
	}
	if diff.DeletedCount != 1 {
		t.Fatalf("expected 1 deleted op, got %d (ops=%+v)", diff.DeletedCount, diff.Ops)
	}

	var sawMove bool
	for _, op := range diff.Ops {
		if op.Op == "move" && op.OldPath == "doc.md" && op.Path == "renamed.md" && op.NodeID == "node-doc" {
			sawMove = true
		}
		if op.Path == "~$doc.docx" {
			t.Fatalf("ignored Office temp file leaked into diff")
		}
	}
	if !sawMove {
		t.Fatalf("expected move op doc.md -> renamed.md with NodeID node-doc, ops=%+v", diff.Ops)
	}
}
