package message

import (
	"bytes"
	"strings"
	"testing"
)

func TestMessageHeadersAndMultipartAlternative(t *testing.T) {
	for _, in := range [][5]string{
		{"x@example.test\r\nBcc: one", "", "s", "t", "x"},
		{"a@example.test", "bad address", "s", "t", "x"},
		{"a@example.test", "b@example.test", strings.Repeat("猫", 1001), "t", "x"},
		{"a@example.test", "b@example.test", "subject", "", ""},
	} {
		if _, err := Render(in[0], in[1], in[2], in[3], in[4]); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	msg, err := Render("noreply@example.test", "user@example.test", "Kanri · Code", "Your code: 123456", "<p>Your code: 123456</p>")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := msg.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	raw := buf.String()
	if !strings.Contains(raw, "multipart/alternative") || !strings.Contains(raw, "text/plain") || !strings.Contains(raw, "text/html") {
		t.Fatalf("expected multipart/alternative with text/plain and text/html, got:\n%s", raw)
	}
}
