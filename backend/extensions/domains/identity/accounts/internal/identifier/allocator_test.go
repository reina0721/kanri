package identifier

import (
	"strings"
	"testing"
)

func TestNewAccountIDIsLowercaseUUIDv7(t *testing.T) {
	id, err := NewAccountID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 36 || id != strings.ToLower(id) || id[14] != '7' {
		t.Fatalf("expected lowercase UUIDv7, got %q", id)
	}
}

func TestJumpTableO1SkipAndNoHardcodedDefaults(t *testing.T) {
	// Default JumpTable skips nothing (no hardcoded 9/42/233/404/2233/114514!).
	empty := NewJumpTable()
	for _, id := range []int64{1, 9, 42, 233, 404, 2233, 114514} {
		if got := empty.NextEligible(id); got != id {
			t.Fatalf("empty JumpTable skipped %d -> %d", id, got)
		}
	}

	// Custom overlapping/adjacent intervals merge and jump in O(log K).
	jt := NewJumpTable(
		Interval{Start: 100, End: 105},
		Interval{Start: 106, End: 110},
		Interval{Start: 404, End: 404},
	)
	cases := [][2]int64{
		{99, 99},
		{100, 111},
		{105, 111},
		{110, 111},
		{111, 111},
		{403, 403},
		{404, 405},
		{405, 405},
	}
	for _, tc := range cases {
		if got := jt.NextEligible(tc[0]); got != tc[1] {
			t.Errorf("NextEligible(%d) = %d, want %d", tc[0], got, tc[1])
		}
	}
}
