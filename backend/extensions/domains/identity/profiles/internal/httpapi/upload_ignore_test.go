package httpapi

import (
	"strings"
	"testing"
)

func TestSanitizeUploadIgnoreDTO(t *testing.T) {
	yes := true
	out, ok := sanitizeUploadIgnoreDTO(&uploadIgnoreDTO{
		EnabledPresets:        []string{"secrets", "vcs_build", "secrets"},
		GlobalPatterns:        "*.tmp\r\n.env.*",
		SpacePatterns:         map[string]string{"sp-1": "dist/\r\n", "sp-empty": "   "},
		RespectLocalGitignore: &yes,
		PreflightMode:         "smart",
	})
	if !ok {
		t.Fatalf("expected valid uploadIgnoreDTO to pass sanitization")
	}
	presets, _ := out["enabledPresets"].([]string)
	if len(presets) != 2 {
		t.Fatalf("expected deduped presets, got %v", presets)
	}
	if gp, _ := out["globalPatterns"].(string); strings.Contains(gp, "\r") {
		t.Fatalf("expected CRLF normalized in globalPatterns: %q", gp)
	}
	sp, _ := out["spacePatterns"].(map[string]string)
	if len(sp) != 1 || sp["sp-1"] != "dist/\n" {
		t.Fatalf("unexpected spacePatterns: %+v", sp)
	}

	if _, ok := sanitizeUploadIgnoreDTO(&uploadIgnoreDTO{EnabledPresets: []string{"evil"}}); ok {
		t.Fatalf("expected invalid preset to be rejected")
	}
	if _, ok := sanitizeUploadIgnoreDTO(&uploadIgnoreDTO{PreflightMode: "unknown"}); ok {
		t.Fatalf("expected invalid preflightMode to be rejected")
	}
	if _, ok := sanitizeUploadIgnoreDTO(&uploadIgnoreDTO{GlobalPatterns: strings.Repeat("x", 70000)}); ok {
		t.Fatalf("expected oversized globalPatterns to be rejected")
	}
}
