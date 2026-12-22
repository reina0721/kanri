package spaces

import (
	"strings"
	"testing"
)

func TestValidateNodeNameWindowsCompatibility(t *testing.T) {
	valid := []string{"README.md", "2026年财务制度.pdf", "design_v2.fig", "hello world.txt"}
	for _, name := range valid {
		disp, norm, ok := ValidateNodeName(name)
		if !ok || disp == "" || norm == "" {
			t.Fatalf("expected valid name %q", name)
		}
	}
	invalid := []string{"", ".", "..", "a/b", `a\b`, "bad:name.txt", "file*", "trail.", "trail ", "  ", "CON", "CON .doc", "aux .txt", "nul.txt", "COM1.docx", "a\x00b"}
	for _, name := range invalid {
		if _, _, ok := ValidateNodeName(name); ok {
			t.Fatalf("expected invalid Windows-unsafe name %q", name)
		}
	}
}

func TestComputeLineDiff(t *testing.T) {
	lines := ComputeLineDiff("line1\nold\nline3\n", "line1\nnew\nline3\n")
	var ins, del, eq int
	for _, l := range lines {
		switch l.Op {
		case "insert":
			ins++
		case "delete":
			del++
		case "equal":
			eq++
		}
	}
	if ins != 1 || del != 1 || eq != 2 {
		t.Fatalf("unexpected diff counts: ins=%d del=%d eq=%d lines=%+v", ins, del, eq, lines)
	}
}

func TestUploadIgnoreValidationAndClassification(t *testing.T) {
	if got := ClassifyPreviewKind(".kanriignore", ""); got != "text" {
		t.Fatalf("expected .kanriignore to classify as text, got %q", got)
	}
	if got := DefaultMIMEForName(".kanriignore"); got != "text/plain; charset=utf-8" {
		t.Fatalf("unexpected MIME for .kanriignore: %q", got)
	}
	norm, ok := ValidateUploadIgnorePatterns("*.log\r\nnode_modules/\r\n!.env.example")
	if !ok || strings.Contains(norm, "\r") {
		t.Fatalf("expected CRLF normalized valid patterns, got ok=%v norm=%q", ok, norm)
	}
	if _, ok := ValidateUploadIgnorePatterns(strings.Repeat("a", 70000)); ok {
		t.Fatalf("expected oversized patterns to be rejected")
	}
	if _, ok := ValidateUploadIgnorePatterns(strings.Repeat("x\n", 1005)); ok {
		t.Fatalf("expected >1000 lines to be rejected")
	}
	presets, ok := SanitizeUploadIgnorePresets([]string{"secrets", "os_junk", "secrets"})
	if !ok || len(presets) != 2 {
		t.Fatalf("expected deduped valid presets, got ok=%v presets=%v", ok, presets)
	}
	if _, ok := SanitizeUploadIgnorePresets([]string{"unknown_preset"}); ok {
		t.Fatalf("expected unknown preset to be rejected")
	}
}
