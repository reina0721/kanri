package challenge

import (
	"testing"
	"time"
)

func TestLocalMidnightUsesServiceTimeZone(t *testing.T) {
	z := time.FixedZone("fixture", 9*3600)
	now := time.Date(2026, 1, 3, 0, 1, 12, 0, z)
	want := time.Date(2026, 1, 3, 0, 0, 0, 0, z).UnixMilli()
	if localDayStart(now) != want {
		t.Fatal("window moved across local midnight")
	}
}
