package templates

import (
	"strings"
	"testing"
	"time"

	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
)

func TestBuildDeepLinks(t *testing.T) {
	got := BuildDeepLink("https://docs.kanri.example/", "sp-1", "node-42", "comment.mention", "cmt-9")
	want := "https://docs.kanri.example/s/sp-1/node/node-42?commentId=cmt-9"
	if got != want {
		t.Fatalf("comment deep link = %q, want %q", got, want)
	}

	got = BuildDeepLink("https://docs.kanri.example", "sp-1", "node-42", "approval.submitted", "apr-7")
	want = "https://docs.kanri.example/s/sp-1/node/node-42?approvalId=apr-7"
	if got != want {
		t.Fatalf("approval deep link = %q, want %q", got, want)
	}

	got = BuildDeepLink("https://docs.kanri.example", "sp-1", "node-42", "lock.force_unlocked", "lk-1")
	want = "https://docs.kanri.example/s/sp-1/node/node-42"
	if got != want {
		t.Fatalf("lock deep link = %q, want %q", got, want)
	}

	if bad := BuildDeepLink("javascript:alert(1)", "sp-1", "node-1", "comment.reply", "c1"); bad != "" {
		t.Fatalf("expected unsafe scheme to be rejected, got %q", bad)
	}

	if empty := BuildDeepLink("", "sp-1", "node-1", "comment.reply", "c1"); empty != "" {
		t.Fatalf("expected empty publicBaseURL to return empty absolute link, got %q", empty)
	}

	rel := BuildPushURL("", "sp-1", "node-1", "comment.reply", "c1")
	if rel != "/s/sp-1/node/node-1?commentId=c1" {
		t.Fatalf("BuildPushURL relative fallback = %q", rel)
	}
}

func TestRenderNotificationFiveLocalesAndAllKinds(t *testing.T) {
	branding := cfgpkg.BrandingSettings{
		SiteName:      "Kanri Docs",
		LogoURL:       "https://docs.kanri.example/logo.png",
		PublicBaseURL: "https://docs.kanri.example",
		SupportEmail:  "help@kanri.example",
		DefaultLocale: "en",
	}
	ts := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)

	kinds := []string{
		"comment.mention",
		"comment.reply",
		"approval.submitted",
		"approval.stage_advanced",
		"approval.approved",
		"approval.rejected",
		"approval.expired",
		"approval.delegated",
		"approval.escalated",
		"approval.reminded",
		"document.review_due",
		"lock.force_unlocked",
		"custom.other",
	}
	locales := []string{"en", "zh-Hans", "zh-Hant", "ja", "ko"}

	for _, lang := range locales {
		for _, kind := range kinds {
			rendered, err := RenderNotification(lang, "UTC", branding, NotificationData{
				Kind:       kind,
				Title:      "Architecture Spec",
				Body:       "Please review section 3.",
				SpaceID:    "sp-eng",
				NodeID:     "n-100",
				ResourceID: "res-1",
				CreatedAt:  ts,
			})
			if err != nil {
				t.Fatalf("RenderNotification(%s, %s): %v", lang, kind, err)
			}
			if rendered.Locale != lang {
				t.Fatalf("locale = %q, want %q", rendered.Locale, lang)
			}
			if !strings.Contains(rendered.Subject, "Kanri Docs") || !strings.Contains(rendered.Subject, "Architecture Spec") {
				t.Fatalf("subject missing brand/title (%s/%s): %q", lang, kind, rendered.Subject)
			}
			if strings.Contains(rendered.HTML, "ZgotmplZ") {
				t.Fatalf("HTML contains ZgotmplZ (%s/%s): %s", lang, kind, rendered.HTML)
			}
			if !strings.Contains(rendered.HTML, "https://docs.kanri.example/s/sp-eng/node/n-100") {
				t.Fatalf("HTML missing deep link (%s/%s)", lang, kind)
			}
			if !strings.Contains(rendered.Text, "https://docs.kanri.example/s/sp-eng/node/n-100") {
				t.Fatalf("Text missing deep link (%s/%s)", lang, kind)
			}
			if !strings.Contains(rendered.HTML, "help@kanri.example") {
				t.Fatalf("HTML missing support email (%s/%s)", lang, kind)
			}
		}
	}
}

func TestRenderNotificationXSSSafety(t *testing.T) {
	branding := cfgpkg.BrandingSettings{
		SiteName:      `<b>Evil</b>`,
		LogoURL:       "javascript:alert(1)",
		PublicBaseURL: "https://docs.kanri.example",
		SupportEmail:  "support@kanri.example",
		DefaultLocale: "en",
	}
	rendered, err := RenderNotification("en", "UTC", branding, NotificationData{
		Kind:       "comment.mention",
		Title:      `<script>alert("title")</script>`,
		Body:       `<img src=x onerror=alert(1)>`,
		SpaceID:    "sp-1",
		NodeID:     "n-1",
		ResourceID: "c-1",
	})
	if err != nil {
		t.Fatalf("RenderNotification: %v", err)
	}
	if strings.Contains(rendered.HTML, "<script>") || strings.Contains(rendered.HTML, "<img src=x") || strings.Contains(rendered.HTML, "<b>Evil</b>") || strings.Contains(rendered.HTML, "javascript:alert") {
		t.Fatalf("XSS payload leaked unescaped into HTML: %s", rendered.HTML)
	}
	if !strings.Contains(rendered.HTML, "&lt;script&gt;") || !strings.Contains(rendered.HTML, "&lt;img src=x onerror=alert(1)&gt;") {
		t.Fatalf("expected escaped script/img tags in HTML: %s", rendered.HTML)
	}
	if strings.Contains(rendered.HTML, "ZgotmplZ") {
		t.Fatalf("unexpected ZgotmplZ in HTML")
	}
}

func TestRenderDigestFiveLocales(t *testing.T) {
	branding := cfgpkg.BrandingSettings{
		SiteName:      "Kanri",
		PublicBaseURL: "https://docs.kanri.example",
		SupportEmail:  "ops@kanri.example",
		DefaultLocale: "en",
	}
	items := []DigestItemData{
		{
			Kind:       "comment.mention",
			Title:      "API Guide",
			Body:       "@alice check this",
			SpaceID:    "sp-1",
			NodeID:     "n-1",
			ResourceID: "cmt-1",
			CreatedAt:  time.Date(2026, 6, 15, 1, 0, 0, 0, time.UTC),
		},
		{
			Kind:       "approval.submitted",
			Title:      "Release Checklist",
			Body:       "Ready for approval",
			SpaceID:    "sp-1",
			NodeID:     "n-2",
			ResourceID: "apr-2",
			CreatedAt:  time.Date(2026, 6, 15, 2, 0, 0, 0, time.UTC),
		},
	}
	for _, lang := range []string{"en", "zh-Hans", "zh-Hant", "ja", "ko"} {
		res, err := RenderDigest(lang, "UTC", branding, items)
		if err != nil {
			t.Fatalf("RenderDigest(%s): %v", lang, err)
		}
		if res.Locale != lang {
			t.Fatalf("digest locale = %q, want %q", res.Locale, lang)
		}
		if strings.Contains(res.HTML, "ZgotmplZ") {
			t.Fatalf("digest HTML (%s) contains ZgotmplZ", lang)
		}
		if !strings.Contains(res.HTML, "?commentId=cmt-1") || !strings.Contains(res.HTML, "?approvalId=apr-2") {
			t.Fatalf("digest HTML (%s) missing item deep links", lang)
		}
		if !strings.Contains(res.Text, "API Guide") || !strings.Contains(res.Text, "Release Checklist") {
			t.Fatalf("digest text (%s) missing item titles", lang)
		}
	}
}
