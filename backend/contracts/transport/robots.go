package transport

import (
	"net/http"
	"strings"
)

// ApplyIndexingHeaders emits standard X-Robots-Tag directives honoring author privacy choices.
func ApplyIndexingHeaders(h http.Header, disallowSearch, disallowAI bool) {
	if h == nil || (!disallowSearch && !disallowAI) {
		return
	}
	var directives []string
	if disallowSearch {
		directives = append(directives, "noindex", "nofollow")
	}
	if disallowAI {
		directives = append(directives, "noai", "noimageai")
	}
	h.Set("X-Robots-Tag", strings.Join(directives, ", "))
}
