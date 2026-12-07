package mailcopy

import (
	"strings"
	"testing"
	"time"
)

func TestMagicLinkAndLoginAlertAcrossAllSupportedLocales(t *testing.T) {
	catalog := New()
	if err := catalog.Validate(); err != nil {
		t.Fatal(err)
	}
	const actionURL = "https://kanri.example/auth/magic-link?token=abc_123&next=%2F"
	for _, locale := range supportedLocales {
		magic, err := catalog.RenderMagicLink([]string{locale}, actionURL, 15*time.Minute)
		if err != nil {
			t.Fatalf("magic_login %s render error: %v", locale, err)
		}
		if !strings.HasPrefix(magic.Subject, "Kanri") || !strings.Contains(magic.Text, actionURL) || !strings.Contains(magic.HTML, "https://kanri.example/auth/magic-link?token=abc_123") {
			t.Fatalf("magic_login %s missing expected content: %+v", locale, magic)
		}

		alert, err := catalog.RenderLoginAlert([]string{locale}, "203.0.113.0/24", "Tokyo", "Mozilla/5.0 <script>", "2026-12-06T08:00:00Z")
		if err != nil {
			t.Fatalf("login_alert %s render error: %v", locale, err)
		}
		if !strings.HasPrefix(alert.Subject, "Kanri") ||
			!strings.Contains(alert.HTML, "203.0.113.0/24") ||
			!strings.Contains(alert.HTML, "Tokyo") ||
			strings.Contains(alert.HTML, "<script>") ||
			!strings.Contains(alert.HTML, "&lt;script&gt;") ||
			!strings.Contains(alert.Text, "2026-12-06T08:00:00Z") {
			t.Fatalf("login_alert %s missing content or HTML escaping: %+v", locale, alert)
		}
	}
}
