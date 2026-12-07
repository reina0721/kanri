package compat_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestDecentralizedLeafLocaleCatalogsRenderAndFallbackToEnglish(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := filepath.Glob(filepath.Join(root, "extensions", "domains", "*", "*", "internal", "locales"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) < 16 {
		t.Fatalf("expected at least 16 decentralized domain locale catalogs, found %d", len(dirs))
	}

	for _, dir := range dirs {
		leafName := filepath.Base(filepath.Dir(filepath.Dir(dir)))
		t.Run(leafName, func(t *testing.T) {
			fsys := os.DirFS(dir)
			cat := expression.LazyCatalog(leafName, fsys)
			keys, err := cat.Validate()
			if err != nil {
				t.Fatalf("catalog %s failed validation: %v", leafName, err)
			}
			for _, key := range keys {
				// 1. Default / omitted Accept-Language and unsupported locale MUST fall back to "en" (Decision D2).
				locDefault, msgDefault := cat.Render([]string{transport.DefaultLocale}, key, nil)
				locUnsupported, msgUnsupported := cat.Render([]string{"fr-FR", "de-DE"}, key, nil)
				if locDefault != "en" || msgDefault == "" || locUnsupported != "en" || msgUnsupported != msgDefault {
					t.Fatalf("%s/%s: invalid en fallback: default=(%q,%q) unsupported=(%q,%q)", leafName, key, locDefault, msgDefault, locUnsupported, msgUnsupported)
				}
				// 2. zh-Hans MUST resolve to localized non-empty string.
				locZH, msgZH := cat.Render([]string{"zh-Hans", "en"}, key, nil)
				if locZH != "zh-Hans" || strings.TrimSpace(msgZH) == "" {
					t.Fatalf("%s/%s: invalid zh-Hans render: (%q,%q)", leafName, key, locZH, msgZH)
				}
			}
		})
	}

	// Verify BCP-47 locale normalization contract.
	for _, tc := range []struct{ raw, want string }{
		{"zh-CN", "zh-Hans"},
		{"zh_cn", "zh-Hans"},
		{"zh-SG", "zh-Hans"},
		{"zh-TW", "zh-Hant"},
		{"en-US", "en-US"},
		{"en", "en"},
	} {
		if got := expression.NormalizeLocale(tc.raw); got != tc.want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
