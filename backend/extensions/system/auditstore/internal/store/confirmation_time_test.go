package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"testing"
	"time"
)

func TestRetentionUsesConfirmationInUTCIndependentOfEventTime(t *testing.T) {
	loc := time.FixedZone("fixture", 2*3600)
	occurred := time.Date(2025, 3, 30, 0, 0, 0, 123456789, loc)
	confirmed := time.Date(2025, 4, 1, 1, 59, 59, 987654321, loc)
	d := entry(audit.Fact{OccurredAt: occurred}, 30, confirmed)
	expected := time.Date(2025, 3, 31, 23, 59, 59, 987000000, time.UTC)
	if !d.Confirmed.Equal(expected) || !d.Expires.Equal(expected.AddDate(0, 0, 30)) || !d.Occurred.Equal(occurred.Truncate(time.Millisecond)) {
		t.Fatal("stored event, confirmation or retention time changed")
	}
}
