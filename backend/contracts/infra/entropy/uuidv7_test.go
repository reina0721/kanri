package entropy

import (
	"regexp"
	"testing"
	"time"
)

var uuidv7Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestUUIDv7FormatAndOrder(t *testing.T) {
	t1 := time.Date(2026, 4, 12, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Millisecond)

	a, err := UUIDv7At(nil, t1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := UUIDv7At(nil, t2)
	if err != nil {
		t.Fatal(err)
	}
	if !uuidv7Pattern.MatchString(a) || !uuidv7Pattern.MatchString(b) {
		t.Fatalf("unexpected uuidv7 format: %q %q", a, b)
	}
	if !(a < b) {
		t.Fatalf("expected time-ordered uuidv7: %q < %q", a, b)
	}
	c, err := UUIDv7(nil)
	if err != nil || !uuidv7Pattern.MatchString(c) {
		t.Fatalf("UUIDv7 failed: %q err=%v", c, err)
	}
}
