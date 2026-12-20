package transport

import "net/http"

// CookieTransport identifies local HTTP requests that can carry an anonymous visitor cookie.
type CookieTransport interface {
	LocalPlainHTTP(*http.Request) bool
}

// PlainHTTPCookiePolicy extends CookieTransport when explicit plain-HTTP cookie mode
// (AUTH_SESSION_COOKIE_SECURE=false under SERVER_TLS_MODE=proxy) is configured.
type PlainHTTPCookiePolicy interface {
	AllowPlainHTTPCookie(*http.Request) bool
}

// VisitorCookie isolates plain-HTTP visitors from secure-site visitors.
func VisitorCookie(policy CookieTransport, r *http.Request, name string) http.Cookie {
	c := http.Cookie{Name: name, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if policy != nil {
		allowPlain := policy.LocalPlainHTTP(r)
		if !allowPlain {
			if extended, ok := policy.(PlainHTTPCookiePolicy); ok {
				allowPlain = extended.AllowPlainHTTPCookie(r)
			}
		}
		if allowPlain {
			c.Name += "_local"
			c.Secure = false
		}
	}
	return c
}
