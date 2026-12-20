package transport

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type localCookieTransport bool

func (p localCookieTransport) LocalPlainHTTP(*http.Request) bool { return bool(p) }

type plainHTTPCookieTransport struct {
	local bool
	plain bool
}

func (p plainHTTPCookieTransport) LocalPlainHTTP(*http.Request) bool     { return p.local }
func (p plainHTTPCookieTransport) AllowPlainHTTPCookie(*http.Request) bool { return p.plain }

func TestVisitorCookieSeparatesCleartextAndSecureIdentities(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, tc := range []struct {
		policy CookieTransport
		name   string
		secure bool
	}{
		{nil, "visitor", true},
		{localCookieTransport(false), "visitor", true},
		{localCookieTransport(true), "visitor_local", false},
		{plainHTTPCookieTransport{local: false, plain: false}, "visitor", true},
		{plainHTTPCookieTransport{local: false, plain: true}, "visitor_local", false},
	} {
		c := VisitorCookie(tc.policy, r, "visitor")
		if c.Name != tc.name || c.Secure != tc.secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
			t.Fatalf("unexpected visitor cookie policy for %s", tc.name)
		}
	}
}
