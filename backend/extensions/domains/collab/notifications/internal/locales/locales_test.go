package locales

import (
	"encoding/json"
	"io/fs"
	"testing"
)

func TestFiveLocaleParityAndRendering(t *testing.T) {
	keys, err := Catalog().Validate()
	if err != nil {
		t.Fatalf("catalog validation failed: %v", err)
	}
	if len(keys) < 20 {
		t.Fatalf("expected rich notification locale catalog, got %d keys", len(keys))
	}

	required := []string{"en", "zh-Hans", "zh-Hant", "ja", "ko"}
	for _, lang := range required {
		raw, err := fs.ReadFile(files, lang+".json")
		if err != nil {
			t.Fatalf("missing locale %s.json: %v", lang, err)
		}
		var flat map[string]string
		if err := json.Unmarshal(raw, &flat); err != nil {
			t.Fatalf("%s.json must unmarshal into flat map[string]string: %v", lang, err)
		}
		if len(flat) != len(keys) {
			t.Fatalf("%s.json has %d keys, want %d", lang, len(flat), len(keys))
		}
		gotLang, subj := Catalog().Render([]string{lang}, "notifications.email_digest_subject", map[string]any{
			"siteName": "Kanri",
			"count":    3,
		})
		if gotLang != lang {
			t.Fatalf("Render(%s) resolved locale %q, want %q", lang, gotLang, lang)
		}
		if subj == "" || subj == "notifications.email_digest_subject" {
			t.Fatalf("Render(%s) failed to localize subject: %q", lang, subj)
		}
	}
}
