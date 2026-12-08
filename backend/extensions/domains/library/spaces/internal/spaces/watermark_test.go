package spaces

import (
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
	if fallback != "uid:7 (UID:7) 2026-12-08" {
		t.Fatalf("unexpected default watermark: %q", fallback)
	}
}
