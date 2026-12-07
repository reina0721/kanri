package cookie

import (
	"net/http"
	"time"
)

const cookieAge = 30 * 24 * time.Hour

// CookieValue returns the first matching request cookie, or an empty string.
func CookieValue(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}
