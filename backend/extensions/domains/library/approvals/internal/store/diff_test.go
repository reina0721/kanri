package store

import "testing"

func TestComputeLineDiff(t *testing.T) {
	lines := computeLineDiff("alpha\nbeta\ngamma\n", "alpha\nbeta-v2\ngamma\ndelta\n")
	if len(lines) == 0 {
		t.Fatal("expected non-empty diff")
	}
	var inserts, deletes int
	for _, l := range lines {
		switch l.Op {
		case "insert":
			inserts++
		case "delete":
			deletes++
		}
	}
	if inserts != 2 || deletes != 1 {
		t.Fatalf("expected 2 inserts and 1 delete, got inserts=%d deletes=%d lines=%+v", inserts, deletes, lines)
	}
}
