package httpapi

import (
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
)

func TestCrossPlatformNFCAndIgnoredPatterns(t *testing.T) {
	// macOS NFD decomposed "Cafe\u0301" -> NFC "Caf\u00e9"
	nfdPath := "docs/Cafe\u0301/README.md"
	got := normalizeSyncPath(nfdPath)
	want := "docs/Caf\u00e9/README.md"
	if got != want {
		t.Fatalf("expected NFC %q, got %q", want, got)
	}

	ops := []api.SyncPushOp{
		{Op: "upsert_file", Path: "docs/.DS_Store"},
		{Op: "upsert_file", Path: "docs/._hidden.md"},
		{Op: "upsert_file", Path: nfdPath},
	}
	filtered := filterAndNormalizeOps(ops, cfgpkg.Defaults().IgnoredFilenamePatterns)
	if len(filtered) != 1 || filtered[0].Path != want {
		t.Fatalf("expected 1 normalized non-ignored op, got %+v", filtered)
	}
}

func TestSelectiveSubtreeManifestFilter(t *testing.T) {
	items := []api.SyncManifestItem{
		{NodeID: "n1", Path: "engineering", Kind: "folder"},
		{NodeID: "n2", Path: "engineering/spec.md", Kind: "file"},
		{NodeID: "n3", Path: "hr/handbook.md", Kind: "file"},
	}
	sub := filterManifestSubtree(items, "n1", "")
	if len(sub) != 2 {
		t.Fatalf("expected 2 items in engineering subtree, got %+v", sub)
	}
}
