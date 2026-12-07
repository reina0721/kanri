package mailcopy

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// expiryQuantity uses the largest exact whole unit up to minutes. Milliseconds
// retain nanosecond precision for Go callers with a sub-millisecond duration.
func expiryQuantity(locale string, ttl time.Duration) (count, unit, plural string) {
	scale := time.Millisecond
	unit = "millisecond"
	switch {
	case ttl%time.Minute == 0:
		scale, unit = time.Minute, "minute"
	case ttl%time.Second == 0:
		scale, unit = time.Second, "second"
	}
	whole, remainder := ttl/scale, ttl%scale
	count = strconv.FormatInt(int64(whole), 10)
	if remainder != 0 {
		decimal := "."
		switch locale {
		case "fr", "vi", "id":
			decimal = ","
		}
		digits := fmt.Sprintf("%06d", int64(remainder))
		count += decimal + strings.TrimRight(digits, "0")
	}
	// French cardinal forms use the singular for an integer part of 0 or 1.
	if (locale == "fr" && whole >= 2) || (locale == "en" && (whole != 1 || remainder != 0)) {
		plural = "plural"
	}
	return count, unit, plural
}
