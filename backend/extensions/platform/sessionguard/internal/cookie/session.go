package cookie

import (
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

// SessionCookieName is the single opaque HttpOnly session cookie (Decision D3).
const SessionCookieName = "kanri_session"

// SetSession issues the single opaque session cookie with Secure, HttpOnly, SameSite=Lax.
func (p CookiePolicy) SetSession(w http.ResponseWriter, rawToken string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = cookieAge
	}
	expires := clock.Now(p.clock).UTC().Add(ttl)
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Domain:   p.domain,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl / time.Second),
		Expires:  expires,
	})
}

// ClearSession expires the single opaque session cookie immediately.
func (p CookiePolicy) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Domain:   p.domain,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
	})
}

// ReadSession extracts the raw opaque session token from kanri_session.
func ReadSession(r *http.Request) string {
	return strings.TrimSpace(CookieValue(r, SessionCookieName))
}

// ReadSession extracts the raw opaque session token from kanri_session.
func (p CookiePolicy) ReadSession(r *http.Request) string {
	return ReadSession(r)
}

// ReadBearer extracts a Bearer token from the Authorization header.
func ReadBearer(r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(raw, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}
