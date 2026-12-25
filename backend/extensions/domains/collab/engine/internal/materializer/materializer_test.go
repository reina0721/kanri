package materializer

import (
	"strings"
	"testing"

	"github.com/reearth/ygo/crdt"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
)

func TestSeedAndMaterializeMarkdownRoundTrip(t *testing.T) {
	src := `---
title: Q4 Architecture
owner: xiaolin
---
# Release Plan

Welcome to **Kanri** with *italic* and [docs](https://kanri.local).

- [ ] Finish collab engine
- [x] Verify ygo sync

| Service | Status |
| --- | --- |
| Collab | Ready |
`
	doc := crdt.New()
	SeedDocFromBytes(doc, api.ModalityPage, []byte(src))

	outBytes, mime := MaterializeBytes(doc, api.ModalityPage)
	if mime != "text/markdown; charset=utf-8" {
		t.Fatalf("unexpected mime: %s", mime)
	}
	out := string(outBytes)
	for _, want := range []string{
		"title: Q4 Architecture",
		"# Release Plan",
		"**Kanri**",
		"*italic*",
		"[docs](https://kanri.local)",
		"- [ ] Finish collab engine",
		"- [x] Verify ygo sync",
		"| Service | Status |",
		"| Collab | Ready |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected materialized markdown to contain %q, got:\n%s", want, out)
		}
	}
}

func TestUpdateTaskCheckboxInDoc(t *testing.T) {
	doc := crdt.New()
	SeedDocFromBytes(doc, api.ModalityPage, []byte("- [ ] Ship Phase 1\n- [ ] Verify live\n"))

	if !UpdateTaskCheckboxInDoc(doc, "task:1", true) {
		t.Fatal("expected first task item to update")
	}
	out := MaterializeMarkdown(doc)
	if !strings.Contains(out, "- [x] Ship Phase 1") {
		t.Fatalf("expected updated checkbox, got:\n%s", out)
	}
	if !strings.Contains(out, "- [ ] Verify live") {
		t.Fatalf("expected second checkbox untouched, got:\n%s", out)
	}
}

func TestExtractBlobHashes(t *testing.T) {
	hash1 := strings.Repeat("a", 64)
	hash2 := strings.Repeat("b", 64)
	payload := `![img](kanri-blob://` + hash1 + `) {"blobHash":"` + strings.ToUpper(hash2) + `"} /storage/preview/` + hash1
	got := ExtractBlobHashes([]byte(payload))
	if len(got) != 2 || got[0] != hash1 || got[1] != hash2 {
		t.Fatalf("unexpected extracted hashes: %#v", got)
	}
}
