package doceditor

import "testing"

func TestSupportsEditableFormatAndDocumentType(t *testing.T) {
	if !SupportsEditableFormat("Proposal.DOCX", nil) {
		t.Fatalf("expected .docx to be editable by default")
	}
	if !SupportsEditableFormat("Budget.xlsx", nil) {
		t.Fatalf("expected .xlsx to be editable by default")
	}
	if !SupportsEditableFormat("Deck.pptx", nil) {
		t.Fatalf("expected .pptx to be editable by default")
	}
	if SupportsEditableFormat("README.md", nil) {
		t.Fatalf("expected .md not to be editable as office format")
	}
	if SupportsEditableFormat("Legacy.doc", nil) {
		t.Fatalf("expected .doc not to be editable under default OOXML-only list")
	}
	if !SupportsEditableFormat("Legacy.odt", []string{"docx", ".odt"}) {
		t.Fatalf("expected .odt to be editable when explicitly configured")
	}

	if got := DocumentTypeForExt("xlsx"); got != "cell" {
		t.Fatalf("expected cell for xlsx, got %q", got)
	}
	if got := DocumentTypeForExt("pptx"); got != "slide" {
		t.Fatalf("expected slide for pptx, got %q", got)
	}
	if got := DocumentTypeForExt("docx"); got != "word" {
		t.Fatalf("expected word for docx, got %q", got)
	}

	norm := NormalizeEditableFormats([]string{".DOCX", "docx", "md", "xlsx"})
	if len(norm) != 2 || norm[0] != "docx" || norm[1] != "xlsx" {
		t.Fatalf("unexpected normalized formats: %#v", norm)
	}
}
