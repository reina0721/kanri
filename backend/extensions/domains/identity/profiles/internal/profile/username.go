package profile

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func NormalizeUsername(name string) string {
	return norm.NFC.String(strings.TrimFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' }))
}

// ValidUsername checks normalized username length by Unicode code points (1..20)
// and disallows leading/trailing/consecutive separators.
func ValidUsername(s string) bool {
	n := utf8.RuneCountInString(s)
	if n == 0 || n > 20 {
		return false
	}
	lastSeparator := true
	for _, r := range s {
		separator := r == '-' || r == '_' || unicode.IsSpace(r) || r == '\uFEFF'
		if separator && lastSeparator {
			return false
		}
		if !separator && !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0xAC00 && r <= 0xD7AF || r >= 0x3040 && r <= 0x30FF || r >= 0x4E00 && r <= 0x9FAF || r >= 0x00C0 && r <= 0x1EF9) {
			return false
		}
		lastSeparator = separator
	}
	return !lastSeparator
}
