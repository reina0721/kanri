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

func TestInferModalityAndPrimaryField(t *testing.T) {
	cases := []struct {
		name      string
		file      string
		preview   string
		mime      string
		requested string
		wantMod   string
		wantField string
	}{
		{"markdown_default_page", "Spec.md", "markdown", "text/markdown", "", api.ModalityPage, FieldBlocks},
		{"kdoc_default_page", "Notes.kdoc", "", "", "", api.ModalityPage, FieldBlocks},
		{"kboard_default_canvas", "Arch.kboard", "", "", "", api.ModalityCanvas, FieldCanvas},
		{"ksheet_default_sheet", "Budget.ksheet", "", "", "", api.ModalitySheet, FieldSheets},
		{"code_default_codemirror", "main.go", "code", "text/x-go", "", api.ModalityCode, FieldCodeMirror},
		{"explicit_code_overrides_md", "Spec.md", "markdown", "text/markdown", api.ModalityCode, api.ModalityCode, FieldCodeMirror},
		{"explicit_codemirror_alias_overrides_md", "Spec.md", "markdown", "text/markdown", FieldCodeMirror, api.ModalityCode, FieldCodeMirror},
		{"explicit_page_overrides_txt", "Draft.txt", "text", "text/plain", api.ModalityPage, api.ModalityPage, FieldBlocks},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMod := InferModality(tc.file, tc.preview, tc.mime, tc.requested)
			if gotMod != tc.wantMod {
				t.Fatalf("InferModality = %q, want %q", gotMod, tc.wantMod)
			}
			gotField := PrimaryFieldForModality(gotMod)
			if gotField != tc.wantField {
				t.Fatalf("PrimaryFieldForModality(%q) = %q, want %q", gotMod, gotField, tc.wantField)
			}
		})
	}
}

func TestCodeAndPageModalityIsolation(t *testing.T) {
	// Page modality populates blocks + pageMeta and leaves Y.Text("codemirror") empty.
	pageDoc := crdt.New()
	SeedDocFromBytes(pageDoc, api.ModalityPage, []byte("---\ntitle: Doc\n---\n# Title\n\nBody.\n"))
	if pageDoc.GetXmlFragment(FieldBlocks).Len() == 0 {
		t.Fatal("expected blocks fragment populated for ModalityPage")
	}
	if _, ok := pageDoc.GetMap(FieldPageMeta).Get("frontmatter"); !ok {
		t.Fatal("expected pageMeta frontmatter populated for ModalityPage")
	}
	if got := pageDoc.GetText(FieldCodeMirror).ToString(); got != "" {
		t.Fatalf("expected codemirror text empty for ModalityPage, got %q", got)
	}

	// Code modality populates Y.Text("codemirror") and leaves blocks empty.
	codeDoc := crdt.New()
	SeedDocFromBytes(codeDoc, api.ModalityCode, []byte("package main\nfunc main() {}\n"))
	if codeDoc.GetXmlFragment(FieldBlocks).Len() != 0 {
		t.Fatal("expected blocks fragment empty for ModalityCode")
	}
	outBytes, mime := MaterializeBytes(codeDoc, api.ModalityCode)
	if mime != "text/plain; charset=utf-8" || string(outBytes) != "package main\nfunc main() {}\n" {
		t.Fatalf("unexpected code materialization: mime=%q body=%q", mime, string(outBytes))
	}

	ReconcileExternalBytes(codeDoc, api.ModalityCode, []byte("package main\n// updated\n"))
	outBytes, _ = MaterializeBytes(codeDoc, api.ModalityCode)
	if string(outBytes) != "package main\n// updated\n" {
		t.Fatalf("unexpected reconciled code body: %q", string(outBytes))
	}
}

func TestHydrateModalityFromLegacyAndMarkdownFallback(t *testing.T) {
	// 1. Legacy Y.Text("codemirror") fallback still works in MaterializeMarkdown when blocks is empty.
	doc := crdt.New()
	txt := doc.GetText(FieldCodeMirror)
	doc.Transact(func(txn *crdt.Transaction) {
		txt.Insert(txn, 0, "---\ntitle: Legacy\n---\n# Old Heading\n\nLegacy paragraph.\n", nil)
	})
	if got := MaterializeMarkdown(doc); !strings.Contains(got, "# Old Heading") {
		t.Fatalf("expected MaterializeMarkdown legacy codemirror fallback, got:\n%s", got)
	}

	// 2. HydrateModalityFromLegacy migrates legacy codemirror text into blocks + pageMeta.
	if !HydrateModalityFromLegacy(doc, api.ModalityPage) {
		t.Fatal("expected HydrateModalityFromLegacy to hydrate blocks from legacy codemirror text")
	}
	if doc.GetXmlFragment(FieldBlocks).Len() == 0 {
		t.Fatal("expected Y.XmlFragment(\"blocks\") populated after hydration")
	}
	if fm, ok := doc.GetMap(FieldPageMeta).Get("frontmatter"); !ok || !strings.Contains(fm.(string), "title: Legacy") {
		t.Fatalf("expected Y.Map(\"pageMeta\") frontmatter hydrated, got %v (ok=%v)", fm, ok)
	}
	// Idempotent once blocks is populated.
	if HydrateModalityFromLegacy(doc, api.ModalityPage) {
		t.Fatal("expected second HydrateModalityFromLegacy call to be a no-op")
	}
}
