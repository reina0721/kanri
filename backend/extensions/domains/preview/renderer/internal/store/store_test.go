package store

import (
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
)

func TestFormatWatermarkInterpolation(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 30, 0, 0, time.UTC)
	got := formatWatermark(
		"{userName} | UID:{uid} | {email} | {spaceName}/{fileName} | {date}",
		api.WatermarkActor{
			AccountID: "acc_1",
			UID:       10086,
			Email:     "alice@example.com",
			UserName:  "Alice",
		},
		"Engineering",
		"spec.pdf",
		now,
	)
	want := "Alice | UID:10086 | alice@example.com | Engineering/spec.pdf | 2026-12-08"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
