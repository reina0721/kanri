package spaces

import "testing"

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
