package spaces

import (
	"strings"
	"testing"
	"time"
)

func TestRenderWatermarkTemplate(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC)
	got := RenderWatermarkTemplate("{userName} | UID:{uid} | {email} | {spaceName}/{fileName} | {date}", WatermarkVars{
		UserName:  "Alice",
		UID:       42,
		Email:     "alice@kanri.test",
		SpaceName: "Engineering",
		FileName:  "spec.pdf",
		Now:       now,
	})
	want := "Alice | UID:42 | alice@kanri.test | Engineering/spec.pdf | 2026-12-08"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	fallback := RenderWatermarkTemplate("", WatermarkVars{UID: 7, Now: now})
	if fallback != "uid:7" {
		t.Fatalf("unexpected default watermark: %q", fallback)
	}
}

func TestLegacyAndCanonicalWatermarkVariables(t *testing.T) {
	vars := WatermarkVars{UserName: "Alice {date}", UID: 7, Email: "alice@example.test", SpaceName: "Docs", FileName: "a.pdf", ClientIP: "::ffff:192.0.2.6", Now: time.Date(2026, 12, 9, 0, 30, 0, 0, time.FixedZone("UTC+1", 3600))}
	tokens := strings.Join(WatermarkPlaceholders(), "|")
	want := "Alice {date}|7|alice@example.test|2026-12-08|2026-12-08T23:30:00Z|Docs|a.pdf|192.0.2.6"
	legacy := "{{user}}|{{uid}}|{{email}}|{{date}}|{{timestamp}}|{{spaceName}}|{{fileName}}|{{ip}}"
	if got := NormalizeWatermarkTemplate(legacy); got != tokens {
		t.Errorf("normalized = %q; want %q", got, tokens)
	}
	for _, template := range []string{tokens, legacy} {
		if got := RenderWatermarkTemplate(template, vars); got != want {
			t.Errorf("%s => %q; want %q", template, got, want)
		}
	}
	if got := RenderWatermarkTemplate("{{unknown}} {uid} {{uid}}", vars); got != "{{unknown}} 7 7" {
		t.Error(got)
	}
	for _, unusable := range []string{"", "invalid", "fe80::1%eth0"} {
		vars.ClientIP = unusable
		if got := RenderWatermarkTemplate("{ip}", vars); got != vars.UserName {
			t.Errorf("unavailable address %q => %q", unusable, got)
		}
	}
}
