package store

import "testing"

func TestMatchesEventPatterns(t *testing.T) {
	if !matchesEvent([]string{"node.*"}, "node.created") {
		t.Fatalf("expected prefix wildcard match")
	}
	if matchesEvent([]string{"node.*"}, "acl.changed") {
		t.Fatalf("unexpected match for non-matching prefix")
	}
	if !matchesEvent([]string{"*"}, "approval.approved") {
		t.Fatalf("expected star wildcard match")
	}
}
