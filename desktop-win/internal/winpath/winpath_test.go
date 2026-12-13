package winpath

import (
	"strings"
	"testing"
)

func TestValidateRelPath(t *testing.T) {
	valid := []string{
		"README.md",
		"docs/design/architecture-v2.pdf",
		"中文目录/日本語ファイル.docx",
	}
	for _, p := range valid {
		if issue := ValidateRelPath(p); issue != nil {
			t.Fatalf("expected valid path %q, got %+v", p, issue)
		}
	}

	invalid := []struct {
		path   string
		reason ValidationReason
	}{
		{"a/b:c.txt", ReasonIllegalChar},
		{"a/trailing ", ReasonTrailingDotSp},
		{"a/trailing.", ReasonTrailingDotSp},
		{"docs/CON.txt", ReasonReservedDevice},
		{"docs/nul", ReasonReservedDevice},
		{"docs/LPT1.md", ReasonReservedDevice},
		{"a/../b", ReasonDotSegment},
		{strings.Repeat("a/", 33) + "leaf.txt", ReasonPathTooDeep},
	}
	for _, tc := range invalid {
		issue := ValidateRelPath(tc.path)
		if issue == nil {
			t.Fatalf("expected error for %q, got nil", tc.path)
		}
		if issue.Reason != tc.reason {
			t.Fatalf("path %q: want reason %s, got %s", tc.path, tc.reason, issue.Reason)
		}
	}
}

func TestNormalizeNFCAndLongPath(t *testing.T) {
	// NFD "e" + combining acute accent -> NFC "é"
	nfd := "cafe\u0301/re\u0301sume\u0301.md"
	got := NormalizeRelPath(nfd)
	want := "caf\u00e9/r\u00e9sum\u00e9.md"
	if got != want {
		t.Fatalf("NFC normalize mismatch: want %q, got %q", want, got)
	}

	longDrive := `C:\Users\Alice\Kanri\` + strings.Repeat("subfolder\\", 30) + "report.docx"
	prefixed := longPathForOS(longDrive, "windows")
	if !strings.HasPrefix(prefixed, `\\?\C:\`) {
		t.Fatalf("expected \\\\?\\ prefix for long drive path, got %q", prefixed)
	}
	if StripLongPrefix(prefixed) != longDrive {
		t.Fatalf("StripLongPrefix roundtrip mismatch")
	}

	longUNC := `\\fileserver\share\` + strings.Repeat("deep\\", 50) + "file.txt"
	prefixedUNC := longPathForOS(longUNC, "windows")
	if !strings.HasPrefix(prefixedUNC, `\\?\UNC\fileserver\share\`) {
		t.Fatalf("expected \\\\?\\UNC\\ prefix, got %q", prefixedUNC)
	}
	if StripLongPrefix(prefixedUNC) != longUNC {
		t.Fatalf("StripLongPrefix UNC roundtrip mismatch: %q", StripLongPrefix(prefixedUNC))
	}
}
