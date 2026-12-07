package transport

import (
	"net/http"
	"testing"
)

func TestApplyIndexingHeaders(t *testing.T) {
	h := make(http.Header)
	ApplyIndexingHeaders(h, false, false)
	if got := h.Get("X-Robots-Tag"); got != "" {
		t.Fatalf("unexpected header %q", got)
	}
	ApplyIndexingHeaders(h, true, true)
	if got := h.Get("X-Robots-Tag"); got != "noindex, nofollow, noai, noimageai" {
		t.Fatalf("got %q", got)
	}
	h2 := make(http.Header)
	ApplyIndexingHeaders(h2, false, true)
	if got := h2.Get("X-Robots-Tag"); got != "noai, noimageai" {
		t.Fatalf("got %q", got)
	}
}
