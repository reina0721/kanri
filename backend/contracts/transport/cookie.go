package transport

import "net/http"

// CookieTransport identifies local HTTP requests that can carry an anonymous visitor cookie.
type CookieTransport interface {
	LocalPlainHTTP(*http.Request) bool
}

// VisitorCookie isolates local HTTP visitors from secure-site visitors.
func VisitorCookie(policy CookieTransport, r *http.Request, name string) http.Cookie {
	c := http.Cookie{Name: name, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if policy != nil && policy.LocalPlainHTTP(r) {
		c.Name += "_local"
		c.Secure = false
	}
	return c
}
